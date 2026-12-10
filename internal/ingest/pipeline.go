package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors"
	"github.com/brian-nunez/private-ledger/internal/schema"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

// BatchStore persists staged artifacts, batch state transitions, atomic
// commits, and rollbacks using only domain types so storage adapters remain
// decoupled from ingestion.
type BatchStore interface {
	StageBatch(ctx context.Context, artifact domain.RawArtifact, batch domain.ImportBatch) error
	UpdateBatchState(
		ctx context.Context,
		batchID string,
		state domain.BatchStateName,
		summaryJSON string,
	) error
	GetBatchWithArtifact(
		ctx context.Context,
		batchID string,
	) (domain.ImportBatch, domain.RawArtifact, error)
	CommitStatement(
		ctx context.Context,
		batchID string,
		account domain.Account,
		stmt domain.Statement,
		txs []domain.Transaction,
	) (int, []domain.AuditEvent, error)
	CommitPayStubs(ctx context.Context, batchID string, stubs []domain.PayStub) (int, error)
	CommitAccountSnapshot(
		ctx context.Context,
		batchID string,
		accounts []domain.Account,
	) (int, error)
	RollbackBatch(
		ctx context.Context,
		batchID string,
		force bool,
	) (domain.AuditEvent, error)
}

// DryRunResult holds the decoded payload and verification report from DryRun.
type DryRunResult struct {
	Payload *schema.ImportPayload
	Report  *verify.Report
}

// StageResult holds the staged batch record, decoded payload, and verification
// report from StageAndVerify.
type StageResult struct {
	Batch   domain.ImportBatch
	Payload *schema.ImportPayload
	Report  *verify.Report
}

// CommitResult holds the committed batch record, count of newly applied
// records, and any audit events emitted during commit (such as auto-rules).
type CommitResult struct {
	Batch          domain.ImportBatch
	RecordsApplied int
	AuditEvents    []domain.AuditEvent
}

// PipelineBuilder constructs a configured ingestion Pipeline.
type PipelineBuilder struct {
	decoders  map[string]adaptors.Decoder
	store     BatchStore
	reader    verify.ExistingDataReader
	observers []BatchObserver
}

// Pipeline coordinates decoding, verification, staging, committing, rejecting,
// and rolling back import batches.
type Pipeline struct {
	decoders  map[string]adaptors.Decoder
	store     BatchStore
	reader    verify.ExistingDataReader
	observers []BatchObserver
}

type batchSummary struct {
	Errors     int `json:"errors"`
	Warnings   int `json:"warnings"`
	ToAdd      int `json:"to_add"`
	Duplicates int `json:"duplicates"`
	Conflicts  int `json:"conflicts"`
}

var (
	// ErrInvalidPipelineConfig indicates a missing dependency on PipelineBuilder.
	ErrInvalidPipelineConfig = errors.New("invalid ingestion pipeline configuration")
	// ErrUnsupportedFormat indicates no Decoder is registered for the requested format.
	ErrUnsupportedFormat = errors.New("unsupported import format")
)

// NewPipelineBuilder returns an empty PipelineBuilder.
func NewPipelineBuilder() *PipelineBuilder {
	return &PipelineBuilder{
		decoders:  make(map[string]adaptors.Decoder),
		store:     nil,
		reader:    nil,
		observers: nil,
	}
}

// WithDecoder registers a format Decoder keyed by its Format() name.
func (b *PipelineBuilder) WithDecoder(decoder adaptors.Decoder) *PipelineBuilder {
	if decoder != nil {
		b.decoders[strings.TrimSpace(decoder.Format())] = decoder
	}

	return b
}

// WithStore sets the BatchStore used for staging, committing, and rollbacks.
func (b *PipelineBuilder) WithStore(store BatchStore) *PipelineBuilder {
	b.store = store

	return b
}

// WithReader sets the read-only ExistingDataReader used by verify.Evaluate.
func (b *PipelineBuilder) WithReader(reader verify.ExistingDataReader) *PipelineBuilder {
	b.reader = reader

	return b
}

// WithObserver registers a BatchObserver notified on every batch transition.
func (b *PipelineBuilder) WithObserver(observer BatchObserver) *PipelineBuilder {
	if observer != nil {
		b.observers = append(b.observers, observer)
	}

	return b
}

// Build validates builder dependencies and returns a ready Pipeline.
func (b *PipelineBuilder) Build() (*Pipeline, error) {
	if len(b.decoders) == 0 {
		return nil, fmt.Errorf("at least one decoder is required: %w", ErrInvalidPipelineConfig)
	}

	if b.store == nil {
		return nil, fmt.Errorf("batch store is required: %w", ErrInvalidPipelineConfig)
	}

	if b.reader == nil {
		return nil, fmt.Errorf("existing data reader is required: %w", ErrInvalidPipelineConfig)
	}

	return &Pipeline{
		decoders:  maps.Clone(b.decoders),
		store:     b.store,
		reader:    b.reader,
		observers: slices.Clone(b.observers),
	}, nil
}

// DryRun executes Decode -> Upcast -> Verify without writing to storage.
func (p *Pipeline) DryRun(
	ctx context.Context,
	format string,
	raw []byte,
	filename string,
) (*DryRunResult, error) {
	payload, err := p.decode(format, raw, filename)
	if err != nil {
		return nil, err
	}

	report, err := verify.Evaluate(ctx, payload, p.reader)
	if err != nil {
		return nil, fmt.Errorf("verify payload: %w", err)
	}

	return &DryRunResult{
		Payload: payload,
		Report:  report,
	}, nil
}

// StageAndVerify decodes raw bytes, persists the raw artifact and a Staged
// batch, evaluates verification rules, and transitions the batch to Verified
// (0 blocking errors) or Rejected (>= 1 blocking error).
func (p *Pipeline) StageAndVerify(
	ctx context.Context,
	format string,
	raw []byte,
	filename string,
) (*StageResult, error) {
	payload, err := p.decode(format, raw, filename)
	if err != nil {
		return nil, err
	}

	artifact, batchRec, err := buildStagedRecords(payload, raw, filename)
	if err != nil {
		return nil, err
	}

	if err = p.store.StageBatch(ctx, artifact, batchRec); err != nil {
		return nil, fmt.Errorf("stage batch: %w", err)
	}

	batch, err := p.newObservedBatch(batchRec)
	if err != nil {
		return nil, err
	}

	report, err := verify.Evaluate(ctx, payload, p.reader)
	if err != nil {
		return nil, fmt.Errorf("verify staged batch: %w", err)
	}

	return p.finalizeStagedBatch(ctx, batch, payload, report)
}

func buildStagedRecords(
	payload *schema.ImportPayload,
	raw []byte,
	filename string,
) (domain.RawArtifact, domain.ImportBatch, error) {
	batchID, err := domain.NewID()
	if err != nil {
		return domain.RawArtifact{}, domain.ImportBatch{}, fmt.Errorf("generate batch id: %w", err)
	}

	origVersion := payload.OriginalVersion
	if origVersion == 0 {
		origVersion = payload.SchemaVersion
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	artifact := domain.RawArtifact{
		SHA256:           payload.ArtifactSHA256,
		SourceFormat:     payload.SourceFormat,
		SchemaVersion:    origVersion,
		OriginalFilename: filename,
		RawBytes:         slices.Clone(raw),
		CreatedAt:        now,
	}
	batchRec := domain.ImportBatch{
		ID:             batchID,
		State:          domain.BatchStateStaged,
		SourceFormat:   payload.SourceFormat,
		SchemaVersion:  payload.SchemaVersion,
		ArtifactSHA256: payload.ArtifactSHA256,
		SummaryJSON:    "{}",
		CreatedAt:      now,
		CommittedAt:    "",
		RolledBackAt:   "",
	}

	return artifact, batchRec, nil
}

func (p *Pipeline) finalizeStagedBatch(
	ctx context.Context,
	batch *Batch,
	payload *schema.ImportPayload,
	report *verify.Report,
) (*StageResult, error) {
	summaryJSON, err := marshalReportSummary(report)
	if err != nil {
		return nil, err
	}

	targetState := domain.BatchStateVerified
	if report.HasErrors() {
		targetState = domain.BatchStateRejected
	}

	if err = p.store.UpdateBatchState(ctx, batch.ID(), targetState, summaryJSON); err != nil {
		return nil, fmt.Errorf("persist verified batch state: %w", err)
	}

	if report.HasErrors() {
		if err = batch.Reject(); err != nil {
			return nil, err
		}
	} else {
		if err = batch.Verify(); err != nil {
			return nil, err
		}
	}

	updated := batch.Record()
	updated.SummaryJSON = summaryJSON

	return &StageResult{
		Batch:   updated,
		Payload: payload,
		Report:  report,
	}, nil
}

// Commit validates that batchID is in Verified state, re-verifies against
// current ledger state, atomically applies records, and transitions
// Verified -> Committed.
func (p *Pipeline) Commit(ctx context.Context, batchID string) (*CommitResult, error) {
	batchRec, artifact, err := p.store.GetBatchWithArtifact(ctx, batchID)
	if err != nil {
		return nil, fmt.Errorf("load batch for commit: %w", err)
	}

	if err = validateTransition(
		batchRec.State,
		func(b *Batch) error { return b.Commit() },
	); err != nil {
		return nil, err
	}

	payload, err := p.decode(artifact.SourceFormat, artifact.RawBytes, artifact.OriginalFilename)
	if err != nil {
		return nil, err
	}

	report, err := verify.Evaluate(ctx, payload, p.reader)
	if err != nil {
		return nil, fmt.Errorf("re-verify batch before commit: %w", err)
	}

	if report.HasErrors() {
		return nil, fmt.Errorf("commit blocked: %w", report.BlockingError())
	}

	applied, auditEvents, err := p.commitPayload(ctx, batchID, payload)
	if err != nil {
		return nil, err
	}

	batch, err := p.newObservedBatch(batchRec)
	if err != nil {
		return nil, err
	}

	if err = batch.Commit(); err != nil {
		return nil, err
	}

	return &CommitResult{
		Batch:          batch.Record(),
		RecordsApplied: applied,
		AuditEvents:    auditEvents,
	}, nil
}

// Reject transitions a Staged or Verified batch to Rejected.
func (p *Pipeline) Reject(ctx context.Context, batchID string) (domain.ImportBatch, error) {
	batchRec, _, err := p.store.GetBatchWithArtifact(ctx, batchID)
	if err != nil {
		return domain.ImportBatch{}, fmt.Errorf("load batch for reject: %w", err)
	}

	if err = validateTransition(
		batchRec.State,
		func(b *Batch) error { return b.Reject() },
	); err != nil {
		return domain.ImportBatch{}, err
	}

	if err = p.store.UpdateBatchState(
		ctx,
		batchID,
		domain.BatchStateRejected,
		batchRec.SummaryJSON,
	); err != nil {
		return domain.ImportBatch{}, fmt.Errorf("persist rejected batch state: %w", err)
	}

	batch, err := p.newObservedBatch(batchRec)
	if err != nil {
		return domain.ImportBatch{}, err
	}

	if err = batch.Reject(); err != nil {
		return domain.ImportBatch{}, err
	}

	return batch.Record(), nil
}

// Rollback transitions a Committed batch to RolledBack, removing its records
// atomically while enforcing manual-override protection when force is false.
func (p *Pipeline) Rollback(
	ctx context.Context,
	batchID string,
	force bool,
) (domain.ImportBatch, domain.AuditEvent, error) {
	batchRec, _, err := p.store.GetBatchWithArtifact(ctx, batchID)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, fmt.Errorf(
			"load batch for rollback: %w",
			err,
		)
	}

	if err = validateTransition(
		batchRec.State,
		func(b *Batch) error { return b.Rollback() },
	); err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, err
	}

	auditEvent, err := p.store.RollbackBatch(ctx, batchID, force)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, fmt.Errorf(
			"rollback batch records: %w",
			err,
		)
	}

	batch, err := p.newObservedBatch(batchRec)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, err
	}

	if err = batch.Rollback(); err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, err
	}

	return batch.Record(), auditEvent, nil
}

func (p *Pipeline) decode(
	format string,
	raw []byte,
	filename string,
) (*schema.ImportPayload, error) {
	decoder, ok := p.decoders[strings.TrimSpace(format)]
	if !ok {
		return nil, fmt.Errorf("format %q: %w", format, ErrUnsupportedFormat)
	}

	payload, err := decoder.Decode(raw, filename)
	if err != nil {
		return nil, fmt.Errorf("decode %s payload: %w", format, err)
	}

	return payload, nil
}

func (p *Pipeline) commitPayload(
	ctx context.Context,
	batchID string,
	payload *schema.ImportPayload,
) (int, []domain.AuditEvent, error) {
	switch payload.PayloadType {
	case domain.PayloadTypeStatement:
		acct, stmt, txs := convertStatement(payload.Statement)

		applied, events, err := p.store.CommitStatement(ctx, batchID, acct, stmt, txs)
		if err != nil {
			return 0, nil, fmt.Errorf("commit statement batch: %w", err)
		}

		return applied, events, nil
	case domain.PayloadTypePayStubs:
		stubs := convertPayStubs(payload.PayStubs)

		applied, err := p.store.CommitPayStubs(ctx, batchID, stubs)
		if err != nil {
			return 0, nil, fmt.Errorf("commit pay stubs batch: %w", err)
		}

		return applied, nil, nil
	case domain.PayloadTypeAccountSnapshot:
		accounts := convertAccountSnapshot(payload.AccountSnapshot)

		applied, err := p.store.CommitAccountSnapshot(ctx, batchID, accounts)
		if err != nil {
			return 0, nil, fmt.Errorf("commit account snapshot batch: %w", err)
		}

		return applied, nil, nil
	default:
		return 0, nil, fmt.Errorf(
			"payload_type %q: %w",
			payload.PayloadType,
			domain.ErrInvalidPayloadType,
		)
	}
}

func (p *Pipeline) newObservedBatch(record domain.ImportBatch) (*Batch, error) {
	batch, err := NewBatch(record)
	if err != nil {
		return nil, err
	}

	for _, observer := range p.observers {
		batch.Subscribe(observer)
	}

	return batch, nil
}

func validateTransition(
	state domain.BatchStateName,
	action func(batch *Batch) error,
) error {
	probe, err := NewBatch(domain.ImportBatch{
		ID:             "",
		State:          state,
		SourceFormat:   "",
		SchemaVersion:  0,
		ArtifactSHA256: "",
		SummaryJSON:    "",
		CreatedAt:      "",
		CommittedAt:    "",
		RolledBackAt:   "",
	})
	if err != nil {
		return err
	}

	return action(probe)
}

func marshalReportSummary(report *verify.Report) (string, error) {
	summary := batchSummary{
		Errors:     len(report.Errors),
		Warnings:   len(report.Warnings),
		ToAdd:      len(report.ToAdd),
		Duplicates: len(report.Duplicates),
		Conflicts:  len(report.Conflicts),
	}

	raw, err := json.Marshal(summary)
	if err != nil {
		return "", fmt.Errorf("marshal batch summary: %w", err)
	}

	return string(raw), nil
}
