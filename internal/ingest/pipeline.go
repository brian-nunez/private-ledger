package ingest

import (
	"context"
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
	RejectBatch(
		ctx context.Context,
		batchID string,
		reason string,
	) (domain.AuditEvent, error)
}

// BatchDetail pairs an ImportBatch with its immutable RawArtifact.
type BatchDetail struct {
	Batch    domain.ImportBatch
	Artifact domain.RawArtifact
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
	idGen     func() (string, error)
}

// Pipeline coordinates decoding, verification, staging, committing, rejecting,
// and rolling back import batches.
type Pipeline struct {
	decoders  map[string]adaptors.Decoder
	store     BatchStore
	reader    verify.ExistingDataReader
	observers []BatchObserver
	idGen     func() (string, error)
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
		idGen:     nil,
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

// WithIDGenerator overrides the batch ID generator used when staging batches.
func (b *PipelineBuilder) WithIDGenerator(idGen func() (string, error)) *PipelineBuilder {
	b.idGen = idGen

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

	idGen := b.idGen
	if idGen == nil {
		idGen = domain.NewID
	}

	return &Pipeline{
		decoders:  maps.Clone(b.decoders),
		store:     b.store,
		reader:    b.reader,
		observers: slices.Clone(b.observers),
		idGen:     idGen,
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

// Diff executes Decode -> Upcast -> Verify and computes read-only account
// balance deltas without writing to storage.
func (p *Pipeline) Diff(
	ctx context.Context,
	format string,
	raw []byte,
	filename string,
) (*verify.DiffSummary, error) {
	payload, err := p.decode(format, raw, filename)
	if err != nil {
		return nil, err
	}

	diff, err := verify.Diff(ctx, payload, p.reader)
	if err != nil {
		return nil, fmt.Errorf("diff payload: %w", err)
	}

	return diff, nil
}

// GetBatchDetail returns an import batch alongside its immutable raw artifact.
func (p *Pipeline) GetBatchDetail(ctx context.Context, batchID string) (BatchDetail, error) {
	batchRec, artifact, err := p.store.GetBatchWithArtifact(ctx, batchID)
	if err != nil {
		return BatchDetail{}, fmt.Errorf("get batch detail %q: %w", batchID, err)
	}

	return BatchDetail{
		Batch:    batchRec,
		Artifact: artifact,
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

	var profileJSON string

	if decoder, ok := p.decoders[strings.TrimSpace(format)].(adaptors.ProfiledDecoder); ok {
		profileJSON = decoder.ProfileJSON()
	}

	return p.stageDecoded(ctx, payload, raw, filename, profileJSON)
}

// StageArtifact replays an artifact using its original decoder configuration.
func (p *Pipeline) StageArtifact(
	ctx context.Context,
	input domain.RawArtifact,
) (*StageResult, error) {
	payload, err := p.decodeArtifact(input)
	if err != nil {
		return nil, err
	}

	return p.stageDecoded(ctx, payload, input.RawBytes, input.OriginalFilename, input.ProfileJSON)
}

func (p *Pipeline) stageDecoded(
	ctx context.Context, payload *schema.ImportPayload, raw []byte, filename, profileJSON string,
) (*StageResult, error) {
	artifact, batchRec, err := p.buildStagedRecords(payload, raw, filename)
	if err != nil {
		return nil, err
	}

	artifact.ProfileJSON = profileJSON

	if err = p.store.StageBatch(ctx, artifact, batchRec); err != nil {
		return nil, fmt.Errorf("stage batch: %w", err)
	}

	report, err := verify.Evaluate(ctx, payload, p.reader)
	if err != nil {
		return nil, fmt.Errorf("verify staged batch: %w", err)
	}

	return p.finalizeStagedBatch(ctx, batchRec, payload, report)
}

func (p *Pipeline) buildStagedRecords(
	payload *schema.ImportPayload,
	raw []byte,
	filename string,
) (domain.RawArtifact, domain.ImportBatch, error) {
	batchID, err := p.idGen()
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
		ProfileJSON:      "",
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
	batchRec domain.ImportBatch,
	payload *schema.ImportPayload,
	report *verify.Report,
) (*StageResult, error) {
	summaryJSON := formatReportSummary(report)

	targetState := domain.BatchStateVerified
	if report.HasErrors() {
		targetState = domain.BatchStateRejected
	}

	if err := p.store.UpdateBatchState(ctx, batchRec.ID, targetState, summaryJSON); err != nil {
		return nil, fmt.Errorf("persist verified batch state: %w", err)
	}

	batchRec.State = targetState
	batchRec.SummaryJSON = summaryJSON
	p.notifyTransition(batchRec.ID, domain.BatchStateStaged, targetState)

	return &StageResult{
		Batch:   batchRec,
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

	batch, err := NewBatch(batchRec)
	if err != nil {
		return nil, err
	}

	if err = batch.Commit(); err != nil {
		return nil, err
	}

	if artifact.SHA256 != batchRec.ArtifactSHA256 {
		return nil, fmt.Errorf(
			"batch %q artifact mismatch: %w",
			batchID,
			domain.ErrVerificationFailed,
		)
	}

	payload, err := p.decodeArtifact(artifact)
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

	p.notifyTransition(batchRec.ID, batchRec.State, batch.StateName())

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

	batch, err := NewBatch(batchRec)
	if err != nil {
		return domain.ImportBatch{}, err
	}

	if err = batch.Reject(); err != nil {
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

	p.notifyTransition(batchRec.ID, batchRec.State, batch.StateName())

	return batch.Record(), nil
}

// RejectBatch transitions a Staged or Verified batch to Rejected, records a
// manual audit event on import_batch, and preserves the linked raw artifact.
func (p *Pipeline) RejectBatch(
	ctx context.Context,
	batchID string,
	reason string,
) (domain.ImportBatch, domain.AuditEvent, error) {
	batchRec, _, err := p.store.GetBatchWithArtifact(ctx, batchID)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, fmt.Errorf(
			"load batch for reject: %w",
			err,
		)
	}

	batch, err := NewBatch(batchRec)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, err
	}

	if err = batch.Reject(); err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, err
	}

	auditEvent, err := p.store.RejectBatch(ctx, batchID, reason)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, fmt.Errorf(
			"reject batch %q: %w",
			batchID,
			err,
		)
	}

	p.notifyTransition(batchRec.ID, batchRec.State, batch.StateName())

	return batch.Record(), auditEvent, nil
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

	batch, err := NewBatch(batchRec)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, err
	}

	if err = batch.Rollback(); err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, err
	}

	auditEvent, err := p.store.RollbackBatch(ctx, batchID, force)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, fmt.Errorf(
			"rollback batch records: %w",
			err,
		)
	}

	p.notifyTransition(batchRec.ID, batchRec.State, batch.StateName())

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

func (p *Pipeline) decodeArtifact(artifact domain.RawArtifact) (*schema.ImportPayload, error) {
	if domain.SHA256Hex(artifact.RawBytes) != artifact.SHA256 {
		return nil, fmt.Errorf(
			"artifact %q checksum mismatch: %w",
			artifact.SHA256,
			domain.ErrVerificationFailed,
		)
	}

	configured, ok := p.decoders[strings.TrimSpace(artifact.SourceFormat)].(adaptors.ProfiledDecoder)
	if !ok {
		return p.decode(artifact.SourceFormat, artifact.RawBytes, artifact.OriginalFilename)
	}

	decoder, err := configured.WithProfileJSON(artifact.ProfileJSON)
	if err != nil {
		return nil, fmt.Errorf("load stored profile for artifact %q: %w", artifact.SHA256, err)
	}

	payload, err := decoder.Decode(artifact.RawBytes, artifact.OriginalFilename)
	if err != nil {
		return nil, fmt.Errorf("decode stored artifact %q: %w", artifact.SHA256, err)
	}

	return payload, nil
}

func (p *Pipeline) commitPayload(
	ctx context.Context,
	batchID string,
	payload *schema.ImportPayload,
) (int, []domain.AuditEvent, error) {
	var (
		applied int
		events  []domain.AuditEvent
		err     error
	)

	switch payload.PayloadType {
	case domain.PayloadTypeStatement:
		acct, stmt, txs := convertStatement(payload.Statement)

		applied, events, err = p.store.CommitStatement(ctx, batchID, acct, stmt, txs)
		if err != nil {
			return 0, nil, fmt.Errorf("commit statement batch: %w", err)
		}
	case domain.PayloadTypePayStubs:
		stubs := convertPayStubs(payload.PayStubs)

		applied, err = p.store.CommitPayStubs(ctx, batchID, stubs)
		if err != nil {
			return 0, nil, fmt.Errorf("commit pay stubs batch: %w", err)
		}
	case domain.PayloadTypeAccountSnapshot:
		accounts := convertAccountSnapshot(payload.AccountSnapshot)

		applied, err = p.store.CommitAccountSnapshot(ctx, batchID, accounts)
		if err != nil {
			return 0, nil, fmt.Errorf("commit account snapshot batch: %w", err)
		}
	}

	return applied, events, nil
}

func (p *Pipeline) notifyTransition(batchID string, from, to domain.BatchStateName) {
	event := BatchEvent{
		BatchID:   batchID,
		FromState: from,
		ToState:   to,
		Timestamp: time.Now().UTC().Format(time.RFC3339Nano),
	}

	for _, observer := range p.observers {
		observer.OnBatchTransition(event)
	}
}

func formatReportSummary(report *verify.Report) string {
	return fmt.Sprintf(
		`{"errors":%d,"warnings":%d,"to_add":%d,"duplicates":%d,"conflicts":%d}`,
		len(report.Errors),
		len(report.Warnings),
		len(report.ToAdd),
		len(report.Duplicates),
		len(report.Conflicts),
	)
}
