// Package controller is the composition root that wires storage vaults,
// SQLite repositories, format decoders, ingestion pipelines, canonical ledger
// services, and observers for thin entry points.
package controller

import (
	"context"
	"fmt"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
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
	batchObservers []ingest.BatchObserver
	auditObservers []ledger.AuditObserver
}

// Controller coordinates ingestion and canonical ledger operations over a
// single opened SQLite vault.
type Controller struct {
	vault          *sqlitevault.Vault
	pipeline       *ingest.Pipeline
	ledger         *ledger.Service
	auditObservers []ledger.AuditObserver
}

// VerificationReport aliases verify.Report so thin entry points can inspect
// verification outcomes without importing internal/verify directly.
type VerificationReport = verify.Report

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

	ctrl, err := b.wireController(vault)
	if err != nil {
		_ = vault.Close()

		return nil, err
	}

	return ctrl, nil
}

func (b *Builder) openVault(ctx context.Context) (*sqlitevault.Vault, error) {
	vaultBuilder := sqlitevault.NewVaultBuilder().WithPath(b.vaultPath)
	if b.backupDir != "" {
		vaultBuilder = vaultBuilder.WithBackupDir(b.backupDir)
	}

	vault, err := vaultBuilder.Build()
	if err != nil {
		return nil, fmt.Errorf("build vault: %w", err)
	}

	if err = vault.Open(ctx); err != nil {
		return nil, fmt.Errorf("open vault: %w", err)
	}

	return vault, nil
}

func (b *Builder) wireController(vault *sqlitevault.Vault) (*Controller, error) {
	repo, err := sqlite.NewRepository(vault)
	if err != nil {
		return nil, fmt.Errorf("create sqlite repository: %w", err)
	}

	decoder, err := jsonv1.NewDecoderBuilder().WithStrict(b.strictJSON).Build()
	if err != nil {
		return nil, fmt.Errorf("build jsonv1 decoder: %w", err)
	}

	pipelineBuilder := ingest.NewPipelineBuilder().
		WithDecoder(decoder).
		WithStore(repo).
		WithReader(repo)
	for _, observer := range slices.Clone(b.batchObservers) {
		pipelineBuilder = pipelineBuilder.WithObserver(observer)
	}

	pipeline, err := pipelineBuilder.Build()
	if err != nil {
		return nil, fmt.Errorf("build ingest pipeline: %w", err)
	}

	auditObservers := slices.Clone(b.auditObservers)

	serviceBuilder := ledger.NewServiceBuilder().
		WithReader(repo).
		WithWriter(repo)
	for _, observer := range auditObservers {
		serviceBuilder = serviceBuilder.WithObserver(observer)
	}

	svc, err := serviceBuilder.Build()
	if err != nil {
		return nil, fmt.Errorf("build ledger service: %w", err)
	}

	return &Controller{
		vault:          vault,
		pipeline:       pipeline,
		ledger:         svc,
		auditObservers: auditObservers,
	}, nil
}

// Close closes the underlying SQLite vault connection.
func (c *Controller) Close() error {
	if err := c.vault.Close(); err != nil {
		return fmt.Errorf("close controller vault: %w", err)
	}

	return nil
}

// Verify runs Decode -> Upcast -> Verify in dry-run mode without mutating
// storage.
func (c *Controller) Verify(
	ctx context.Context,
	raw []byte,
	filename string,
) (*ingest.DryRunResult, error) {
	res, err := c.pipeline.DryRun(ctx, jsonv1.FormatName, raw, filename)
	if err != nil {
		return nil, fmt.Errorf("verify %s: %w", filename, err)
	}

	return res, nil
}

// Import stages and verifies raw bytes, committing atomically when zero
// blocking verification errors are present.
func (c *Controller) Import(
	ctx context.Context,
	raw []byte,
	filename string,
) (*ImportResult, error) {
	stageRes, err := c.pipeline.StageAndVerify(ctx, jsonv1.FormatName, raw, filename)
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
	filter := ledger.TransactionFilter{
		AccountID: "",
		BatchID:   "",
	}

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

func (c *Controller) notifyAuditEvents(events ...domain.AuditEvent) {
	for _, event := range events {
		if event.ID == "" {
			continue
		}

		for _, observer := range c.auditObservers {
			observer.OnAuditEvent(event)
		}
	}
}
