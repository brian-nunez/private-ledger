// Package controller is the composition root that wires storage vaults,
// SQLite repositories, format decoders, ingestion pipelines, canonical ledger
// services, and observers for thin entry points.
package controller

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/export"
	"github.com/brian-nunez/private-ledger/internal/ingest"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors"
	csvadaptor "github.com/brian-nunez/private-ledger/internal/ingest/adaptors/csv"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

// Builder configures and wires a Controller using the Builder pattern.
type Builder struct {
	vaultPath      string
	backupDir      string
	strictJSON     bool
	extraDecoders  []adaptors.Decoder
	batchObservers []ingest.BatchObserver
	auditObservers []ledger.AuditObserver
}

type vaultHandle interface {
	io.Closer
	BackupTo(ctx context.Context, destPath string) (sqlitevault.BackupResult, error)
	BackupDir() string
}

// Controller coordinates ingestion and canonical ledger operations over a
// single opened SQLite vault.
type Controller struct {
	vault           vaultHandle
	pipeline        *ingest.Pipeline
	ledger          *ledger.Service
	overviewReader  ledger.OverviewReader
	capWriter       ledger.ContributionCapWriter
	snapshotDecoder adaptors.Decoder
	auditObservers  []ledger.AuditObserver
	extraDecoders   []adaptors.Decoder
	strictJSON      bool
}

// BackupResult aliases sqlitevault.BackupResult for thin entry points.
type BackupResult = sqlitevault.BackupResult

// RestoreResult aliases sqlitevault.RestoreResult for thin entry points.
type RestoreResult = sqlitevault.RestoreResult

// VerificationReport aliases verify.Report so thin entry points can inspect
// verification outcomes without importing internal/verify directly.
type VerificationReport = verify.Report

// VaultIntegrityReport aliases ledger.VaultIntegrityReport for thin entry points.
type VaultIntegrityReport = ledger.VaultIntegrityReport

// DiffSummary aliases verify.DiffSummary for thin entry points.
type DiffSummary = verify.DiffSummary

// AccountBalanceDiff aliases verify.AccountBalanceDiff for thin entry points.
type AccountBalanceDiff = verify.AccountBalanceDiff

// StageResult aliases ingest.StageResult for thin entry points.
type StageResult = ingest.StageResult

// CommitResult aliases ingest.CommitResult for thin entry points.
type CommitResult = ingest.CommitResult

// BatchDetail aliases ingest.BatchDetail for thin entry points.
type BatchDetail = ingest.BatchDetail

// ReplayReport aliases ingest.ReplayReport for thin entry points.
type ReplayReport = ingest.ReplayReport

// ReplayDrift aliases ingest.ReplayDrift for thin entry points.
type ReplayDrift = ingest.ReplayDrift

// ReplayBatchError aliases ingest.ReplayBatchError for thin entry points.
type ReplayBatchError = ingest.ReplayBatchError

// ExportOptions aliases export.Options for thin entry points.
type ExportOptions = export.Options

// SliceKind aliases export.SliceKind for thin entry points.
type SliceKind = export.SliceKind

// SliceFormat aliases export.SliceFormat for thin entry points.
type SliceFormat = export.SliceFormat

// SliceRequest aliases export.SliceRequest for thin entry points.
type SliceRequest = export.SliceRequest

// CSVProfile aliases csvadaptor.MappingProfile for thin entry points.
type CSVProfile = csvadaptor.MappingProfile

const (
	// FormatJSONV1 identifies the strict v1 JSON import format.
	FormatJSONV1 = jsonv1.FormatName
	// FormatCSV identifies the strict profile-mapped CSV import format.
	FormatCSV = csvadaptor.FormatName
)

// ErrBackupInvalid aliases sqlitevault.ErrCorruptVault for CLI exit-code mapping.
var ErrBackupInvalid = sqlitevault.ErrCorruptVault

// NewCSVDecoderFromJSON validates a CSV mapping profile and configures its decoder.
func NewCSVDecoderFromJSON(raw []byte) (adaptors.Decoder, error) {
	decoder, err := (&csvadaptor.Decoder{}).WithProfileJSON(string(raw))
	if err != nil {
		return nil, fmt.Errorf("configure csv decoder: %w", err)
	}

	return decoder, nil
}

// ParseCSVProfile parses and validates a strict CSV mapping profile JSON document.
func ParseCSVProfile(raw []byte) (CSVProfile, error) {
	prof, err := csvadaptor.ParseProfile(raw)
	if err != nil {
		return CSVProfile{}, fmt.Errorf("parse csv profile: %w", err)
	}

	return prof, nil
}

// NewCSVDecoder constructs a strict CSV Decoder from profile.
func NewCSVDecoder(profile CSVProfile) (adaptors.Decoder, error) {
	dec, err := csvadaptor.NewDecoderBuilder().WithProfile(profile).Build()
	if err != nil {
		return nil, fmt.Errorf("build csv decoder: %w", err)
	}

	return dec, nil
}

// ImportResult reports the outcome of staging, verifying, and committing an
// import payload.
type ImportResult struct {
	Batch          domain.ImportBatch
	Report         *VerificationReport
	RecordsApplied int
}

// NewBuilder returns a Builder with strict JSON decoding enabled by default.
func NewBuilder() *Builder {
	return &Builder{
		vaultPath:      "",
		backupDir:      "",
		strictJSON:     true,
		extraDecoders:  nil,
		batchObservers: nil,
		auditObservers: nil,
	}
}

// WithVaultPath sets the SQLite vault file path or ":memory:".
func (b *Builder) WithVaultPath(path string) *Builder {
	b.vaultPath = path

	return b
}

// WithBackupDir sets the directory for pre-migration vault backups.
func (b *Builder) WithBackupDir(dir string) *Builder {
	b.backupDir = dir

	return b
}

// WithStrictJSON controls whether unknown JSON fields are rejected during
// decoding.
func (b *Builder) WithStrictJSON(strict bool) *Builder {
	b.strictJSON = strict

	return b
}

// WithDecoder registers an additional ingestion format Decoder (for example,
// the strict CSV adapter) alongside the default json_v1 decoder.
func (b *Builder) WithDecoder(decoder adaptors.Decoder) *Builder {
	if decoder != nil {
		b.extraDecoders = append(b.extraDecoders, decoder)
	}

	return b
}

// WithBatchObserver registers an observer notified on batch state transitions.
func (b *Builder) WithBatchObserver(observer ingest.BatchObserver) *Builder {
	if observer != nil {
		b.batchObservers = append(b.batchObservers, observer)
	}

	return b
}

// WithAuditObserver registers an observer notified on canonical ledger audit
// events.
func (b *Builder) WithAuditObserver(observer ledger.AuditObserver) *Builder {
	if observer != nil {
		b.auditObservers = append(b.auditObservers, observer)
	}

	return b
}

// Build opens the SQLite vault and wires all adapters, pipelines, services,
// and observers into a ready Controller.
func (b *Builder) Build(ctx context.Context) (*Controller, error) {
	vault, err := b.openVault(ctx)
	if err != nil {
		return nil, err
	}

	repo, repoErr := sqlite.NewRepository(vault)
	decoder, decoderErr := jsonv1.NewDecoderBuilder().WithStrict(b.strictJSON).Build()

	return b.wireController(vault, repo, decoder, errors.Join(repoErr, decoderErr))
}

func (b *Builder) openVault(ctx context.Context) (*sqlitevault.Vault, error) {
	vaultPath := strings.TrimSpace(b.vaultPath)

	backupDir := strings.TrimSpace(b.backupDir)
	if backupDir == "" &&
		vaultPath != "" &&
		vaultPath != ":memory:" &&
		!strings.HasPrefix(vaultPath, "file::memory:") {
		backupDir = filepath.Join(filepath.Dir(vaultPath), ".backups")
	}

	vault, err := sqlitevault.NewVaultBuilder().
		WithPath(vaultPath).
		WithBackupDir(backupDir).
		Build()
	if err != nil {
		return nil, fmt.Errorf("build vault: %w", err)
	}

	if err = vault.Open(ctx); err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}

	return vault, nil
}

func (b *Builder) wireController(
	vault vaultHandle,
	repo *sqlite.Repository,
	decoder adaptors.Decoder,
	setupErr error,
) (*Controller, error) {
	pipelineBuilder := ingest.NewPipelineBuilder().
		WithDecoder(decoder).
		WithStore(repo).
		WithReader(repo)
	if decoder != nil {
		pipelineBuilder.WithDecoder(&csvadaptor.Decoder{})
	}

	for _, extra := range b.extraDecoders {
		pipelineBuilder = pipelineBuilder.WithDecoder(extra)
	}

	for _, observer := range slices.Clone(b.batchObservers) {
		pipelineBuilder = pipelineBuilder.WithObserver(observer)
	}

	pipeline, pipelineErr := pipelineBuilder.Build()

	auditObservers := slices.Clone(b.auditObservers)

	serviceBuilder := ledger.NewServiceBuilder().
		WithReader(repo).
		WithWriter(repo).
		WithAccounts(repo).
		WithPayStubs(repo).
		WithTaxonomy(repo).
		WithRules(repo).
		WithIncome(repo).
		WithReplayReader(repo).
		WithExportReader(repo)
	for _, observer := range auditObservers {
		serviceBuilder = serviceBuilder.WithObserver(observer)
	}

	svc, serviceErr := serviceBuilder.Build()
	if err := errors.Join(setupErr, pipelineErr, serviceErr); err != nil {
		return nil, fmt.Errorf("wire controller: %w", errors.Join(err, vault.Close()))
	}

	return &Controller{
		vault:           vault,
		pipeline:        pipeline,
		ledger:          svc,
		overviewReader:  repo,
		capWriter:       repo,
		snapshotDecoder: decoder,
		auditObservers:  auditObservers,
		extraDecoders:   slices.Clone(b.extraDecoders),
		strictJSON:      b.strictJSON,
	}, nil
}

// Close closes the underlying SQLite vault connection.
func (c *Controller) Close() error {
	if err := c.vault.Close(); err != nil {
		return fmt.Errorf("close controller vault: %w", err)
	}

	return nil
}

// BackupDir returns the configured backup directory for the open vault.
func (c *Controller) BackupDir() string {
	return c.vault.BackupDir()
}

// Backup creates a verified standalone SQLite backup of the open vault at
// destPath.
func (c *Controller) Backup(ctx context.Context, destPath string) (BackupResult, error) {
	res, err := c.vault.BackupTo(ctx, destPath)
	if err != nil {
		return BackupResult{}, fmt.Errorf("controller backup: %w", err)
	}

	return res, nil
}

// Restore verifies backupPath and atomically restores it to targetPath, saving
// a pre-restore copy of any existing target vault.
func Restore(
	ctx context.Context,
	backupPath, targetPath, preRestoreBackupDir string,
) (RestoreResult, error) {
	res, err := sqlitevault.Restore(ctx, backupPath, targetPath, preRestoreBackupDir)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("controller restore: %w", err)
	}

	return res, nil
}

// Verify runs Decode -> Upcast -> Verify in dry-run mode for json_v1 without
// mutating storage.
func (c *Controller) Verify(
	ctx context.Context,
	raw []byte,
	filename string,
) (*ingest.DryRunResult, error) {
	return c.VerifyFormat(ctx, jsonv1.FormatName, raw, filename)
}

// VerifyFormat runs Decode -> Upcast -> Verify in dry-run mode for the
// specified source format without mutating storage.
func (c *Controller) VerifyFormat(
	ctx context.Context,
	format string,
	raw []byte,
	filename string,
) (*ingest.DryRunResult, error) {
	res, err := c.pipeline.DryRun(ctx, format, raw, filename)
	if err != nil {
		return nil, fmt.Errorf("verify %s: %w", filename, err)
	}

	return res, nil
}

// Diff runs Decode -> Upcast -> Verify and computes pre-commit account balance
// deltas without writing any rows to storage.
func (c *Controller) Diff(
	ctx context.Context,
	format string,
	raw []byte,
	filename string,
) (*DiffSummary, error) {
	diff, err := c.pipeline.Diff(ctx, format, raw, filename)
	if err != nil {
		return nil, fmt.Errorf("diff %s: %w", filename, err)
	}

	return diff, nil
}

// Stage decodes, persists the raw artifact and import batch, and verifies it
// without applying canonical ledger records.
func (c *Controller) Stage(
	ctx context.Context,
	format string,
	raw []byte,
	filename string,
) (*StageResult, error) {
	res, err := c.pipeline.StageAndVerify(ctx, format, raw, filename)
	if err != nil {
		return nil, fmt.Errorf("stage %s: %w", filename, err)
	}

	return res, nil
}

// CommitBatch atomically applies a previously verified batch to canonical
// ledger tables and notifies AuditObservers.
func (c *Controller) CommitBatch(ctx context.Context, batchID string) (*CommitResult, error) {
	res, err := c.pipeline.Commit(ctx, batchID)
	if err != nil {
		return nil, fmt.Errorf("commit batch %s: %w", batchID, err)
	}

	c.notifyAuditEvents(res.AuditEvents...)

	return res, nil
}

// RejectBatch transitions a Staged or Verified batch to Rejected, records a
// manual audit event, preserves raw_artifacts, and notifies AuditObservers.
func (c *Controller) RejectBatch(
	ctx context.Context,
	batchID, reason string,
) (domain.ImportBatch, domain.AuditEvent, error) {
	batch, ev, err := c.pipeline.RejectBatch(ctx, batchID, reason)
	if err != nil {
		return domain.ImportBatch{}, domain.AuditEvent{}, fmt.Errorf(
			"reject batch %s: %w",
			batchID,
			err,
		)
	}

	c.notifyAuditEvents(ev)

	return batch, ev, nil
}

// GetBatch returns an import batch alongside its immutable raw artifact.
func (c *Controller) GetBatch(ctx context.Context, batchID string) (BatchDetail, error) {
	detail, err := c.pipeline.GetBatchDetail(ctx, batchID)
	if err != nil {
		return BatchDetail{}, fmt.Errorf("controller get batch %s: %w", batchID, err)
	}

	return detail, nil
}

// ReplayVerify replays all committed raw_artifacts chronologically into an
// ephemeral :memory: vault and compares the resulting canonical ledger against
// the live vault without mutating the live vault.
func (c *Controller) ReplayVerify(ctx context.Context) (ReplayReport, error) {
	return c.replayVerifyWith(ctx, c.openEphemeralVault, loadReplaySnapshot)
}

// ExportVaultBundle writes a lossless, versioned (export-v1) JSON bundle of
// every canonical table (and optionally Layer 1 raw_artifacts) to w.
func (c *Controller) ExportVaultBundle(
	ctx context.Context,
	opts ExportOptions,
	w io.Writer,
) error {
	snap, err := c.ledger.ReadVaultSnapshot(ctx, opts.IncludeRawArtifacts)
	if err != nil {
		return fmt.Errorf("controller export vault snapshot: %w", err)
	}

	if encErr := export.EncodeBundleV1(w, snap, opts); encErr != nil {
		return fmt.Errorf("controller encode export bundle: %w", encErr)
	}

	return nil
}

// ExportSlice validates req, queries the matching canonical slice, and encodes
// it to w in json, ndjson, or csv format. Writes 0 bytes on validation error.
func (c *Controller) ExportSlice(
	ctx context.Context,
	req SliceRequest,
	w io.Writer,
) error {
	if err := export.ValidateSliceRequest(req); err != nil {
		return fmt.Errorf("controller validate export slice: %w", err)
	}

	data, err := c.loadSliceData(ctx, req)
	if err != nil {
		return fmt.Errorf("controller load export slice: %w", err)
	}

	if encErr := export.EncodeSlice(w, req.Format, data); encErr != nil {
		return fmt.Errorf("controller encode export slice: %w", encErr)
	}

	return nil
}

func (c *Controller) loadSliceData(
	ctx context.Context,
	req SliceRequest,
) (export.SliceData, error) {
	data := export.SliceData{
		Kind:         req.Kind,
		Transactions: nil,
		Accounts:     nil,
		PayStubs:     nil,
		Statements:   nil,
		Batches:      nil,
		AuditEvents:  nil,
	}

	var err error

	switch req.Kind {
	case export.SliceKindTransactions:
		data.Transactions, err = c.ledger.ListTransactions(ctx, req.Transactions)
	case export.SliceKindAccounts:
		data.Accounts, err = c.ledger.ListAccounts(ctx)
	case export.SliceKindPayStubs:
		data.PayStubs, err = c.ledger.ListPayStubsFiltered(ctx, req.PayStubs)
	case export.SliceKindStatements:
		var snap ledger.VaultSnapshot

		snap, err = c.ledger.ReadVaultSnapshot(ctx, false)
		data.Statements = snap.Statements
	case export.SliceKindBatches:
		data.Batches, err = c.ledger.ListBatches(ctx)
	case export.SliceKindAuditEvents:
		data.AuditEvents, err = c.ledger.ListAuditEvents(ctx, req.EntityType, req.EntityID)
	}

	if err != nil {
		return export.SliceData{}, fmt.Errorf("load %s slice: %w", req.Kind, err)
	}

	return data, nil
}

func (c *Controller) openEphemeralVault(ctx context.Context) (*Controller, error) {
	builder := NewBuilder().
		WithVaultPath(":memory:").
		WithStrictJSON(c.strictJSON)
	for _, dec := range c.extraDecoders {
		builder = builder.WithDecoder(dec)
	}

	return builder.Build(ctx)
}

func (c *Controller) replayVerifyWith(
	ctx context.Context,
	openEphemeral func(ctx context.Context) (*Controller, error),
	loadSnap func(ctx context.Context, svc *ledger.Service) (ingest.ReplaySnapshot, error),
) (ReplayReport, error) {
	batches, err := c.ledger.ListCommittedBatchesWithArtifacts(ctx)
	if err != nil {
		return ReplayReport{}, fmt.Errorf("controller replay verify list batches: %w", err)
	}

	ephemeral, err := openEphemeral(ctx)
	if err != nil {
		return ReplayReport{}, fmt.Errorf("controller replay verify open ephemeral vault: %w", err)
	}

	defer func() { _ = ephemeral.Close() }()

	replayed, batchErrs := replayBatches(ctx, ephemeral, batches)

	liveSnap, err := loadSnap(ctx, c.ledger)
	if err != nil {
		return ReplayReport{}, fmt.Errorf("controller replay verify load live snapshot: %w", err)
	}

	repSnap, err := loadSnap(ctx, ephemeral.ledger)
	if err != nil {
		return ReplayReport{}, fmt.Errorf(
			"controller replay verify load replayed snapshot: %w",
			err,
		)
	}

	report := ingest.CompareReplaySnapshots(liveSnap, repSnap)
	report.BatchesReplayed = replayed
	report.BatchErrors = batchErrs
	report.Clean = len(report.BatchErrors) == 0 && len(report.Divergences) == 0

	return report, nil
}

func replayBatches(
	ctx context.Context,
	ephemeral *Controller,
	batches []ledger.CommittedBatchArtifact,
) (int, []ReplayBatchError) {
	var (
		replayed int
		errs     []ReplayBatchError
	)

	for _, item := range batches {
		if err := replaySingleBatch(ctx, ephemeral, item); err != nil {
			errs = append(errs, ReplayBatchError{
				BatchID:  item.Batch.ID,
				Filename: item.Artifact.OriginalFilename,
				Err:      err,
			})

			continue
		}

		replayed++
	}

	return replayed, errs
}

func replaySingleBatch(
	ctx context.Context,
	ephemeral *Controller,
	item ledger.CommittedBatchArtifact,
) error {
	stageRes, err := ephemeral.pipeline.StageArtifact(ctx, item.Artifact)
	if err != nil {
		return fmt.Errorf("stage replay batch %s: %w", item.Batch.ID, err)
	}

	if stageRes.Report.HasErrors() {
		return fmt.Errorf(
			"verify replay batch %s: %w",
			item.Batch.ID,
			stageRes.Report.BlockingError(),
		)
	}

	if _, comErr := ephemeral.pipeline.Commit(ctx, stageRes.Batch.ID); comErr != nil {
		return fmt.Errorf("commit replay batch %s: %w", item.Batch.ID, comErr)
	}

	return nil
}

func loadReplaySnapshot(
	ctx context.Context,
	svc *ledger.Service,
) (ingest.ReplaySnapshot, error) {
	txs, err := svc.ListTransactions(ctx, ledger.TransactionFilter{
		AccountID:       "",
		BatchID:         "",
		DateFrom:        domain.Date{},
		DateTo:          domain.Date{},
		BucketID:        "",
		FlowTypeID:      "",
		MerchantGroupID: "",
		OnlyOverridden:  false,
		Search:          "",
	})
	if err != nil {
		return ingest.ReplaySnapshot{}, fmt.Errorf("list transactions: %w", err)
	}

	stubs, err := svc.ListPayStubs(ctx)
	if err != nil {
		return ingest.ReplaySnapshot{}, fmt.Errorf("list pay stubs: %w", err)
	}

	accts, err := svc.ListAccounts(ctx)
	if err != nil {
		return ingest.ReplaySnapshot{}, fmt.Errorf("list accounts: %w", err)
	}

	flowTypes, err := svc.ListFlowTypes(ctx)
	if err != nil {
		return ingest.ReplaySnapshot{}, fmt.Errorf("list flow types: %w", err)
	}

	buckets, err := svc.ListBuckets(ctx)
	if err != nil {
		return ingest.ReplaySnapshot{}, fmt.Errorf("list buckets: %w", err)
	}

	groups, err := svc.ListMerchantGroups(ctx)
	if err != nil {
		return ingest.ReplaySnapshot{}, fmt.Errorf("list merchant groups: %w", err)
	}

	audits, err := svc.ListAuditEvents(ctx, "", "")
	if err != nil {
		return ingest.ReplaySnapshot{}, fmt.Errorf("list audit events: %w", err)
	}

	return ingest.ReplaySnapshot{
		Transactions:   txs,
		PayStubs:       stubs,
		Accounts:       accts,
		FlowTypes:      flowTypes,
		Buckets:        buckets,
		MerchantGroups: groups,
		AuditEvents:    audits,
	}, nil
}

// Import stages and verifies raw json_v1 bytes, committing atomically when zero
// blocking verification errors are present.
func (c *Controller) Import(
	ctx context.Context,
	raw []byte,
	filename string,
) (*ImportResult, error) {
	return c.ImportFormat(ctx, jsonv1.FormatName, raw, filename)
}

// ImportFormat stages and verifies raw bytes in the specified source format,
// committing atomically when zero blocking verification errors are present.
func (c *Controller) ImportFormat(
	ctx context.Context,
	format string,
	raw []byte,
	filename string,
) (*ImportResult, error) {
	stageRes, err := c.pipeline.StageAndVerify(ctx, format, raw, filename)
	if err != nil {
		return nil, fmt.Errorf("stage and verify %s: %w", filename, err)
	}

	if stageRes.Report.HasErrors() {
		return &ImportResult{
			Batch:          stageRes.Batch,
			Report:         stageRes.Report,
			RecordsApplied: 0,
		}, fmt.Errorf("import %s rejected: %w", filename, stageRes.Report.BlockingError())
	}

	commitRes, err := c.pipeline.Commit(ctx, stageRes.Batch.ID)
	if err != nil {
		return nil, fmt.Errorf("commit %s: %w", filename, err)
	}

	c.notifyAuditEvents(commitRes.AuditEvents...)

	return &ImportResult{
		Batch:          commitRes.Batch,
		Report:         stageRes.Report,
		RecordsApplied: commitRes.RecordsApplied,
	}, nil
}

// ListBatches returns all import batches ordered newest first.
func (c *Controller) ListBatches(ctx context.Context) ([]domain.ImportBatch, error) {
	batches, err := c.ledger.ListBatches(ctx)
	if err != nil {
		return nil, fmt.Errorf("controller list batches: %w", err)
	}

	return batches, nil
}

// ListTransactions returns all canonical ledger transactions.
func (c *Controller) ListTransactions(ctx context.Context) ([]domain.Transaction, error) {
	return c.ListTransactionsFiltered(ctx, ledger.TransactionFilter{
		AccountID:       "",
		BatchID:         "",
		DateFrom:        domain.Date{},
		DateTo:          domain.Date{},
		BucketID:        "",
		FlowTypeID:      "",
		MerchantGroupID: "",
		OnlyOverridden:  false,
		Search:          "",
	})
}

// ListTransactionsFiltered returns canonical ledger transactions matching filter.
func (c *Controller) ListTransactionsFiltered(
	ctx context.Context,
	filter ledger.TransactionFilter,
) ([]domain.Transaction, error) {
	txs, err := c.ledger.ListTransactions(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("controller list transactions: %w", err)
	}

	return txs, nil
}

// GetTransaction returns a single canonical transaction by ID.
func (c *Controller) GetTransaction(
	ctx context.Context,
	id string,
) (domain.Transaction, error) {
	tx, err := c.ledger.GetTransaction(ctx, id)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("controller get transaction: %w", err)
	}

	return tx, nil
}

// EditTransaction updates one editable transaction field, pins its override,
// and emits an audit event.
func (c *Controller) EditTransaction(
	ctx context.Context,
	txID, field, newValue, reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.EditTransactionField(ctx, txID, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller edit transaction: %w", err)
	}

	return event, nil
}

// ResetTransactionOverride clears a pinned manual override on a transaction
// field and emits an audit event.
func (c *Controller) ResetTransactionOverride(
	ctx context.Context,
	txID, field, reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.ResetTransactionOverride(ctx, txID, field, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller reset transaction override: %w", err)
	}

	return event, nil
}

// Rollback reverses a committed batch atomically, failing with
// domain.ErrManualOverrideConflict when manual edits exist unless force is true.
func (c *Controller) Rollback(
	ctx context.Context,
	batchID string,
	force bool,
) (domain.ImportBatch, error) {
	batch, auditEvent, err := c.pipeline.Rollback(ctx, batchID, force)
	if err != nil {
		return domain.ImportBatch{}, fmt.Errorf("controller rollback: %w", err)
	}

	c.notifyAuditEvents(auditEvent)

	return batch, nil
}

// ListAuditEvents returns audit events filtered by optional entityType and
// entityID.
func (c *Controller) ListAuditEvents(
	ctx context.Context,
	entityType, entityID string,
) ([]domain.AuditEvent, error) {
	events, err := c.ledger.ListAuditEvents(ctx, entityType, entityID)
	if err != nil {
		return nil, fmt.Errorf("controller list audit events: %w", err)
	}

	return events, nil
}

// VerifyVaultIntegrity runs read-only SQLite, foreign-key, migration, raw
// artifact checksum, override JSON, batch lifecycle, and statement drift checks.
func (c *Controller) VerifyVaultIntegrity(ctx context.Context) (VaultIntegrityReport, error) {
	report, err := c.ledger.CheckIntegrity(ctx)
	if err != nil {
		return VaultIntegrityReport{}, fmt.Errorf("controller verify vault integrity: %w", err)
	}

	return report, nil
}

// ListAccounts returns all accounts in the canonical ledger.
func (c *Controller) ListAccounts(ctx context.Context) ([]domain.Account, error) {
	accounts, err := c.ledger.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("controller list accounts: %w", err)
	}

	return accounts, nil
}

// GetAccount returns a single account by ID.
func (c *Controller) GetAccount(ctx context.Context, id string) (domain.Account, error) {
	acct, err := c.ledger.GetAccount(ctx, id)
	if err != nil {
		return domain.Account{}, fmt.Errorf("controller get account: %w", err)
	}

	return acct, nil
}

// CreateAccount validates and creates an account with audit logging.
func (c *Controller) CreateAccount(
	ctx context.Context,
	acct domain.Account,
	reason string,
) (domain.Account, domain.AuditEvent, error) {
	created, event, err := c.ledger.CreateAccount(ctx, acct, reason)
	if err != nil {
		return domain.Account{}, domain.AuditEvent{}, fmt.Errorf(
			"controller create account: %w",
			err,
		)
	}

	return created, event, nil
}

// EditAccountField updates one editable field on an account with audit logging.
func (c *Controller) EditAccountField(
	ctx context.Context,
	accountID, field, newValue, reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.EditAccountField(ctx, accountID, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller edit account: %w", err)
	}

	return event, nil
}

// SetAccountArchived updates an account's archived status with audit logging.
func (c *Controller) SetAccountArchived(
	ctx context.Context,
	accountID string,
	archived bool,
	reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.SetAccountArchived(ctx, accountID, archived, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller set account archived: %w", err)
	}

	return event, nil
}

// ListAccountRateSchedules returns monthly rate schedule overrides for accountID.
func (c *Controller) ListAccountRateSchedules(
	ctx context.Context,
	accountID string,
	year int,
) ([]domain.AccountRateSchedule, error) {
	schedules, err := c.ledger.ListAccountRateSchedules(ctx, accountID, year)
	if err != nil {
		return nil, fmt.Errorf("controller list account rate schedules: %w", err)
	}

	return schedules, nil
}

// UpsertAccountRateSchedule creates or updates one monthly rate override.
func (c *Controller) UpsertAccountRateSchedule(
	ctx context.Context,
	sched domain.AccountRateSchedule,
	reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.UpsertAccountRateSchedule(ctx, sched, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller upsert account rate schedule: %w", err)
	}

	return event, nil
}

// FillForwardAccountRate atomically populates months fromMonth..12 for an account.
func (c *Controller) FillForwardAccountRate(
	ctx context.Context,
	accountID string,
	year, fromMonth int,
	rate domain.MicroPct,
	monthlyContrib domain.Money,
	reason string,
) ([]domain.AuditEvent, error) {
	events, err := c.ledger.FillForwardAccountRate(
		ctx,
		accountID,
		year,
		fromMonth,
		rate,
		monthlyContrib,
		reason,
	)
	if err != nil {
		return nil, fmt.Errorf("controller fill forward account rate: %w", err)
	}

	return events, nil
}

// DeleteAccountRateSchedule removes a monthly rate override.
func (c *Controller) DeleteAccountRateSchedule(
	ctx context.Context,
	accountID string,
	year, month int,
	reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.DeleteAccountRateSchedule(ctx, accountID, year, month, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller delete account rate schedule: %w", err)
	}

	return event, nil
}

// GetPayStub returns a single pay stub by ID.
func (c *Controller) GetPayStub(ctx context.Context, id string) (domain.PayStub, error) {
	ps, err := c.ledger.GetPayStub(ctx, id)
	if err != nil {
		return domain.PayStub{}, fmt.Errorf("controller get pay stub: %w", err)
	}

	return ps, nil
}

// ListPayStubs returns pay stubs matching filter ordered newest first.
func (c *Controller) ListPayStubs(
	ctx context.Context,
	filter ledger.PayStubFilter,
) ([]domain.PayStub, error) {
	stubs, err := c.ledger.ListPayStubsFiltered(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("controller list pay stubs: %w", err)
	}

	return stubs, nil
}

// EditPayStubField updates one metadata field on a pay stub and pins its override.
func (c *Controller) EditPayStubField(
	ctx context.Context,
	id, field, newValue, reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.EditPayStubField(ctx, id, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller edit pay stub field: %w", err)
	}

	return event, nil
}

// EditPayStubAmounts atomically updates monetary fields on a pay stub after
// enforcing gross - withholdings == net, pinning changed fields.
func (c *Controller) EditPayStubAmounts(
	ctx context.Context,
	id string,
	amounts ledger.PayStubAmounts,
	reason string,
) ([]domain.AuditEvent, error) {
	events, err := c.ledger.EditPayStubAmounts(ctx, id, amounts, reason)
	if err != nil {
		return nil, fmt.Errorf("controller edit pay stub amounts: %w", err)
	}

	return events, nil
}

// ResetPayStubOverride clears a pinned manual override on a pay stub.
func (c *Controller) ResetPayStubOverride(
	ctx context.Context,
	id, field, reason string,
) (domain.AuditEvent, error) {
	event, err := c.ledger.ResetPayStubOverride(ctx, id, field, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller reset pay stub override: %w", err)
	}

	return event, nil
}

// ListFlowTypes returns all flow types.
func (c *Controller) ListFlowTypes(ctx context.Context) ([]domain.FlowType, error) {
	items, err := c.ledger.ListFlowTypes(ctx)
	if err != nil {
		return nil, fmt.Errorf("controller list flow types: %w", err)
	}

	return items, nil
}

// SaveFlowType persists a custom flow type with audit logging.
func (c *Controller) SaveFlowType(
	ctx context.Context,
	ft domain.FlowType,
	reason string,
) (domain.FlowType, domain.AuditEvent, error) {
	saved, ev, err := c.ledger.SaveFlowType(ctx, ft, reason)
	if err != nil {
		return domain.FlowType{}, domain.AuditEvent{}, fmt.Errorf(
			"controller save flow type: %w",
			err,
		)
	}

	return saved, ev, nil
}

// DeleteFlowType removes an unused custom flow type with audit logging.
func (c *Controller) DeleteFlowType(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.DeleteFlowType(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller delete flow type: %w", err)
	}

	return ev, nil
}

// ListBuckets returns all buckets.
func (c *Controller) ListBuckets(ctx context.Context) ([]domain.Bucket, error) {
	items, err := c.ledger.ListBuckets(ctx)
	if err != nil {
		return nil, fmt.Errorf("controller list buckets: %w", err)
	}

	return items, nil
}

// SaveBucket persists a custom bucket with audit logging.
func (c *Controller) SaveBucket(
	ctx context.Context,
	b domain.Bucket,
	reason string,
) (domain.Bucket, domain.AuditEvent, error) {
	saved, ev, err := c.ledger.SaveBucket(ctx, b, reason)
	if err != nil {
		return domain.Bucket{}, domain.AuditEvent{}, fmt.Errorf("controller save bucket: %w", err)
	}

	return saved, ev, nil
}

// DeleteBucket removes an unused custom bucket with audit logging.
func (c *Controller) DeleteBucket(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.DeleteBucket(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller delete bucket: %w", err)
	}

	return ev, nil
}

// ListMerchantGroups returns all merchant groups.
func (c *Controller) ListMerchantGroups(ctx context.Context) ([]domain.MerchantGroup, error) {
	items, err := c.ledger.ListMerchantGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("controller list merchant groups: %w", err)
	}

	return items, nil
}

// SaveMerchantGroup persists a merchant group.
func (c *Controller) SaveMerchantGroup(ctx context.Context, group domain.MerchantGroup) error {
	if err := c.ledger.SaveMerchantGroup(ctx, group); err != nil {
		return fmt.Errorf("controller save merchant group: %w", err)
	}

	return nil
}

// DeleteMerchantGroup removes an unused merchant group with audit logging.
func (c *Controller) DeleteMerchantGroup(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.DeleteMerchantGroup(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller delete merchant group: %w", err)
	}

	return ev, nil
}

// ListCategorizationRules returns all categorization rules ordered by priority.
func (c *Controller) ListCategorizationRules(
	ctx context.Context,
) ([]domain.CategorizationRule, error) {
	items, err := c.ledger.ListCategorizationRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("controller list categorization rules: %w", err)
	}

	return items, nil
}

// SaveCategorizationRule persists a categorization rule.
func (c *Controller) SaveCategorizationRule(
	ctx context.Context,
	rule domain.CategorizationRule,
) error {
	if err := c.ledger.SaveCategorizationRule(ctx, rule); err != nil {
		return fmt.Errorf("controller save categorization rule: %w", err)
	}

	return nil
}

// DeleteCategorizationRule deletes a categorization rule with audit logging.
func (c *Controller) DeleteCategorizationRule(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.DeleteCategorizationRule(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller delete categorization rule: %w", err)
	}

	return ev, nil
}

// CreateRuleFromTransaction creates a categorization rule from an existing transaction.
func (c *Controller) CreateRuleFromTransaction(
	ctx context.Context,
	txID, pattern string,
	mode domain.MatchMode,
	priority int,
	reason string,
) (domain.CategorizationRule, domain.AuditEvent, error) {
	rule, ev, err := c.ledger.CreateRuleFromTransaction(ctx, txID, pattern, mode, priority, reason)
	if err != nil {
		return domain.CategorizationRule{}, domain.AuditEvent{}, fmt.Errorf(
			"controller create rule from transaction: %w",
			err,
		)
	}

	return rule, ev, nil
}

// ApplyRules evaluates all enabled categorization rules against unpinned transaction fields.
func (c *Controller) ApplyRules(ctx context.Context) (ledger.RuleApplyResult, error) {
	res, err := c.ledger.ApplyRules(ctx)
	if err != nil {
		return ledger.RuleApplyResult{}, fmt.Errorf("controller apply rules: %w", err)
	}

	return res, nil
}

// GetIncomeBaseline returns the annual IncomeBaseline for year if present.
func (c *Controller) GetIncomeBaseline(
	ctx context.Context,
	year int,
) (domain.IncomeBaseline, bool, error) {
	baseline, found, err := c.ledger.GetIncomeBaseline(ctx, year)
	if err != nil {
		return domain.IncomeBaseline{}, false, fmt.Errorf("controller get income baseline: %w", err)
	}

	return baseline, found, nil
}

// UpsertIncomeBaseline persists an annual IncomeBaseline with audit logging.
func (c *Controller) UpsertIncomeBaseline(
	ctx context.Context,
	baseline domain.IncomeBaseline,
	reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.UpsertIncomeBaseline(ctx, baseline, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller upsert income baseline: %w", err)
	}

	return ev, nil
}

// ListMonthlyIncomePeriods returns all monthly income periods for year ordered by month ASC.
func (c *Controller) ListMonthlyIncomePeriods(
	ctx context.Context,
	year int,
) ([]domain.MonthlyIncomePeriod, error) {
	items, err := c.ledger.ListMonthlyIncomePeriods(ctx, year)
	if err != nil {
		return nil, fmt.Errorf("controller list monthly income periods: %w", err)
	}

	return items, nil
}

// SetMonthlyIncomeStatus transitions a monthly income period between Projected and Actual.
func (c *Controller) SetMonthlyIncomeStatus(
	ctx context.Context,
	year, month int,
	status domain.IncomePeriodStatus,
	reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.SetMonthlyIncomeStatus(ctx, year, month, status, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller set monthly income status: %w", err)
	}

	return ev, nil
}

// EditMonthlyIncomeField updates and pins one editable monthly income period field.
func (c *Controller) EditMonthlyIncomeField(
	ctx context.Context,
	year, month int,
	field, newValue, reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.EditMonthlyIncomeField(ctx, year, month, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller edit monthly income field: %w", err)
	}

	return ev, nil
}

// ResetMonthlyIncomeOverride unpins a manually overridden monthly income field.
func (c *Controller) ResetMonthlyIncomeOverride(
	ctx context.Context,
	year, month int,
	field, reason string,
) (domain.AuditEvent, error) {
	ev, err := c.ledger.ResetMonthlyIncomeOverride(ctx, year, month, field, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("controller reset monthly income override: %w", err)
	}

	return ev, nil
}

// ApplyBaselineToProjectedMonths recalculates unpinned fields of projected months
// for year from the saved annual IncomeBaseline.
func (c *Controller) ApplyBaselineToProjectedMonths(
	ctx context.Context,
	year int,
	reason string,
) ([]domain.AuditEvent, error) {
	events, err := c.ledger.ApplyBaselineToProjectedMonths(ctx, year, reason)
	if err != nil {
		return nil, fmt.Errorf("controller apply baseline to projected months: %w", err)
	}

	return events, nil
}

// SyncMonthlyPeriodFromPayStubs recomputes unpinned monthly income totals from
// actual pay stubs for (year, month).
func (c *Controller) SyncMonthlyPeriodFromPayStubs(
	ctx context.Context,
	year, month int,
	reason string,
) ([]domain.AuditEvent, error) {
	events, err := c.ledger.SyncMonthlyPeriodFromPayStubs(ctx, year, month, reason)
	if err != nil {
		return nil, fmt.Errorf("controller sync monthly period from pay stubs: %w", err)
	}

	return events, nil
}

func (c *Controller) notifyAuditEvents(events ...domain.AuditEvent) {
	for _, event := range events {
		if event.ID != "" {
			for _, observer := range c.auditObservers {
				observer.OnAuditEvent(event)
			}
		}
	}
}
