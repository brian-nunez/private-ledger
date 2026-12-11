package controller_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

type recordingBatchObserver struct {
	mu     sync.Mutex
	events []ingest.BatchEvent
}

func (o *recordingBatchObserver) OnBatchTransition(event ingest.BatchEvent) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.events = append(o.events, event)
}

func (o *recordingBatchObserver) snapshot() []ingest.BatchEvent {
	o.mu.Lock()
	defer o.mu.Unlock()

	return slices.Clone(o.events)
}

type recordingAuditObserver struct {
	mu     sync.Mutex
	events []domain.AuditEvent
}

func (o *recordingAuditObserver) OnAuditEvent(event domain.AuditEvent) {
	o.mu.Lock()
	defer o.mu.Unlock()

	o.events = append(o.events, event)
}

func (o *recordingAuditObserver) snapshot() []domain.AuditEvent {
	o.mu.Lock()
	defer o.mu.Unlock()

	return slices.Clone(o.events)
}

func readGoldenFixture(t *testing.T, name string) []byte {
	t.Helper()

	path := filepath.Join("..", "ingest", "adaptors", "jsonv1", "testdata", "v1", name)

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden fixture %s: %v", path, err)
	}

	return raw
}

func TestBuilderRequiresVaultPath(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	_, err := controller.NewBuilder().Build(ctx)
	if err == nil {
		t.Fatal("expected error when vault path is missing")
	}
}

func TestControllerEndToEndLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	batchObs := &recordingBatchObserver{}
	auditObs := &recordingAuditObserver{}

	ctrl, err := controller.NewBuilder().
		WithVaultPath(filepath.Join(tmpDir, "vault.db")).
		WithBackupDir(filepath.Join(tmpDir, "backups")).
		WithStrictJSON(true).
		WithBatchObserver(batchObs).
		WithAuditObserver(auditObs).
		Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	defer func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			t.Errorf("close controller: %v", closeErr)
		}
	}()

	raw := readGoldenFixture(t, "statement.json")
	batchID := verifyAndImportStatement(t, ctrl, raw)
	targetTxID := editAndResetOverride(t, ctrl, batchID)
	forcedRollbackAndVerifyEmpty(t, ctrl, batchID, targetTxID)

	auditEvents, err := ctrl.ListAuditEvents(ctx, "transaction", targetTxID)
	if err != nil {
		t.Fatalf("list audit events: %v", err)
	}

	if len(auditEvents) < 3 {
		t.Fatalf("expected at least 3 transaction audit events, got %d", len(auditEvents))
	}

	if len(auditObs.snapshot()) < 3 {
		t.Fatalf("expected AuditObserver to receive >=3 events, got %d", len(auditObs.snapshot()))
	}

	if len(batchObs.snapshot()) < 4 {
		t.Fatalf(
			"expected BatchObserver to receive >=4 transitions, got %d",
			len(batchObs.snapshot()),
		)
	}
}

func verifyAndImportStatement(
	t *testing.T,
	ctrl *controller.Controller,
	raw []byte,
) string {
	t.Helper()

	ctx := t.Context()

	dryRun, err := ctrl.Verify(ctx, raw, "statement.json")
	if err != nil {
		t.Fatalf("verify statement: %v", err)
	}

	if dryRun.Report.HasErrors() || len(dryRun.Report.ToAdd) != 2 {
		t.Fatalf("unexpected dry-run report: %+v", dryRun.Report)
	}

	batches, err := ctrl.ListBatches(ctx)
	if err != nil {
		t.Fatalf("list batches after dry run: %v", err)
	}

	if len(batches) != 0 {
		t.Fatalf("expected dry run to leave 0 batches, got %d", len(batches))
	}

	importRes, err := ctrl.Import(ctx, raw, "statement.json")
	if err != nil {
		t.Fatalf("import statement: %v", err)
	}

	if importRes.Batch.State != domain.BatchStateCommitted || importRes.RecordsApplied != 2 {
		t.Fatalf("unexpected import result: %+v", importRes)
	}

	dupRes, dupErr := ctrl.Import(ctx, raw, "statement.json")
	if !errors.Is(dupErr, domain.ErrDuplicateArtifact) {
		t.Fatalf("expected ErrDuplicateArtifact on duplicate import, got %v", dupErr)
	}

	if dupRes == nil || dupRes.Batch.State != domain.BatchStateRejected {
		t.Fatalf("expected rejected batch result on duplicate import, got %+v", dupRes)
	}

	return importRes.Batch.ID
}

func editAndResetOverride(
	t *testing.T,
	ctrl *controller.Controller,
	batchID string,
) string {
	t.Helper()

	ctx := t.Context()

	txs, err := ctrl.ListTransactions(ctx)
	if err != nil || len(txs) != 2 {
		t.Fatalf("list transactions: err=%v count=%d", err, len(txs))
	}

	txID := txs[0].ID

	editEvent, err := ctrl.EditTransaction(
		ctx,
		txID,
		ledger.FieldDisplayDescription,
		"Whole Foods Groceries",
		"cleanup",
	)
	if err != nil || editEvent.NewValue != "Whole Foods Groceries" {
		t.Fatalf("edit transaction: err=%v event=%+v", err, editEvent)
	}

	updatedTx, err := ctrl.GetTransaction(ctx, txID)
	if err != nil || !slices.Contains(updatedTx.OverriddenFields, ledger.FieldDisplayDescription) {
		t.Fatalf("expected display_description override pin: err=%v tx=%+v", err, updatedTx)
	}

	if _, rbErr := ctrl.Rollback(ctx, batchID, false); !errors.Is(
		rbErr,
		domain.ErrManualOverrideConflict,
	) {
		t.Fatalf("expected ErrManualOverrideConflict on rollback without force, got %v", rbErr)
	}

	if _, err = ctrl.ResetTransactionOverride(
		ctx,
		txID,
		ledger.FieldDisplayDescription,
		"allow auto rules",
	); err != nil {
		t.Fatalf("reset transaction override: %v", err)
	}

	resetTx, err := ctrl.GetTransaction(ctx, txID)
	if err != nil || len(resetTx.OverriddenFields) != 0 {
		t.Fatalf("expected overrides cleared: err=%v tx=%+v", err, resetTx)
	}

	return txID
}

func forcedRollbackAndVerifyEmpty(
	t *testing.T,
	ctrl *controller.Controller,
	batchID, txID string,
) {
	t.Helper()

	ctx := t.Context()

	if _, err := ctrl.EditTransaction(
		ctx,
		txID,
		ledger.FieldDisplayDescription,
		"Pinned Again",
		"re-pin before forced rollback",
	); err != nil {
		t.Fatalf("re-edit transaction: %v", err)
	}

	rolledBack, err := ctrl.Rollback(ctx, batchID, true)
	if err != nil || rolledBack.State != domain.BatchStateRolledBack {
		t.Fatalf("forced rollback: err=%v batch=%+v", err, rolledBack)
	}

	remainingTxs, err := ctrl.ListTransactions(ctx)
	if err != nil || len(remainingTxs) != 0 {
		t.Fatalf("expected 0 transactions after rollback: err=%v count=%d", err, len(remainingTxs))
	}
}

func seedWholeFoodsRule(t *testing.T, vaultPath string) {
	t.Helper()

	ctx := t.Context()

	seedVault, err := sqlitevault.NewVaultBuilder().WithPath(vaultPath).Build()
	if err != nil {
		t.Fatalf("build seed vault: %v", err)
	}

	if err = seedVault.Open(ctx); err != nil {
		t.Fatalf("open seed vault: %v", err)
	}

	seedRepo, err := sqlite.NewRepository(seedVault)
	if err != nil {
		t.Fatalf("new seed repo: %v", err)
	}

	if err = seedRepo.SaveCategorizationRule(ctx, domain.CategorizationRule{
		ID:         "rule-wf",
		Priority:   10,
		Pattern:    "whole foods",
		MatchMode:  domain.MatchModeContains,
		FlowTypeID: "ft_expense",
		BucketID:   "bkt_shopping",
		Enabled:    true,
	}); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	if err = seedVault.Close(); err != nil {
		t.Fatalf("close seed vault: %v", err)
	}
}

func TestControllerAuditObserverReceivesCommitRuleAndRollbackEvents(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vaultPath := filepath.Join(t.TempDir(), "vault.db")
	seedWholeFoodsRule(t, vaultPath)

	auditObs := &recordingAuditObserver{}

	ctrl, err := controller.NewBuilder().
		WithVaultPath(vaultPath).
		WithAuditObserver(auditObs).
		Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	defer func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			t.Errorf("close controller: %v", closeErr)
		}
	}()

	raw := readGoldenFixture(t, "statement.json")

	importRes, err := ctrl.Import(ctx, raw, "statement.json")
	if err != nil {
		t.Fatalf("import statement: %v", err)
	}

	if !slices.ContainsFunc(auditObs.snapshot(), func(ev domain.AuditEvent) bool {
		return ev.Source == domain.AuditSourceRule
	}) {
		t.Fatalf(
			"expected AuditObserver to receive commit-time rule event, got %+v",
			auditObs.snapshot(),
		)
	}

	if _, err = ctrl.Rollback(ctx, importRes.Batch.ID, false); err != nil {
		t.Fatalf("rollback statement: %v", err)
	}

	if !slices.ContainsFunc(auditObs.snapshot(), func(ev domain.AuditEvent) bool {
		return ev.Source == domain.AuditSourceRollback && ev.EntityID == importRes.Batch.ID
	}) {
		t.Fatalf("expected AuditObserver to receive rollback event, got %+v", auditObs.snapshot())
	}
}

type cancelOnVerifiedObserver struct {
	cancel context.CancelFunc
}

func (o *cancelOnVerifiedObserver) OnBatchTransition(event ingest.BatchEvent) {
	if event.ToState == domain.BatchStateVerified {
		o.cancel()
	}
}

func TestControllerErrorPaths(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()

	if _, err := controller.NewBuilder().
		WithVaultPath(tmpDir).
		WithBatchObserver(nil).
		WithAuditObserver(nil).
		Build(ctx); err == nil {
		t.Fatal("expected openVault error when vault path is a directory")
	}

	ctrl, err := controller.NewBuilder().
		WithVaultPath(filepath.Join(tmpDir, "err_vault.db")).
		Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	if _, err = ctrl.Verify(ctx, []byte("not-json"), "bad.json"); err == nil {
		t.Fatal("expected Verify error on invalid JSON")
	}

	if _, err = ctrl.Import(ctx, []byte("not-json"), "bad.json"); err == nil {
		t.Fatal("expected Import error on invalid JSON")
	}

	if _, err = ctrl.GetTransaction(ctx, "missing-tx"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetTransaction missing = %v, want ErrNotFound", err)
	}

	if _, err = ctrl.EditTransaction(
		ctx,
		"tx-1",
		"invalid_field",
		"val",
		"reason",
	); !errors.Is(err, ledger.ErrInvalidField) {
		t.Fatalf("EditTransaction invalid field = %v, want ErrInvalidField", err)
	}

	if _, err = ctrl.ResetTransactionOverride(
		ctx,
		"tx-1",
		"invalid_field",
		"reason",
	); !errors.Is(err, ledger.ErrInvalidField) {
		t.Fatalf("ResetTransactionOverride invalid field = %v, want ErrInvalidField", err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatalf("close controller: %v", err)
	}

	if _, err = ctrl.ListBatches(ctx); err == nil {
		t.Fatal("expected ListBatches error on closed vault")
	}

	if _, err = ctrl.ListTransactions(ctx); err == nil {
		t.Fatal("expected ListTransactions error on closed vault")
	}

	if _, err = ctrl.ListAuditEvents(ctx, "", ""); err == nil {
		t.Fatal("expected ListAuditEvents error on closed vault")
	}

	importCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	commitFailCtrl, err := controller.NewBuilder().
		WithVaultPath(filepath.Join(tmpDir, "commit_fail.db")).
		WithBatchObserver(&cancelOnVerifiedObserver{cancel: cancel}).
		Build(ctx)
	if err != nil {
		t.Fatalf("build commitFailCtrl: %v", err)
	}

	defer func() {
		if closeErr := commitFailCtrl.Close(); closeErr != nil {
			t.Errorf("close commitFailCtrl: %v", closeErr)
		}
	}()

	raw := readGoldenFixture(t, "statement.json")
	if _, err = commitFailCtrl.Import(importCtx, raw, "statement.json"); !errors.Is(
		err,
		context.Canceled,
	) {
		t.Fatalf("expected context.Canceled during commit, got %v", err)
	}
}

func TestControllerBackupAndDefaultBackupDir(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	vaultPath := filepath.Join(tmpDir, "vault.db")

	ctrl, err := controller.NewBuilder().WithVaultPath(vaultPath).Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	defer func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			t.Errorf("close ctrl: %v", closeErr)
		}
	}()

	wantBackupDir := filepath.Join(tmpDir, ".backups")
	if got := ctrl.BackupDir(); got != wantBackupDir {
		t.Fatalf("default BackupDir() = %q, want %q", got, wantBackupDir)
	}

	raw := readGoldenFixture(t, "pay_stubs.json")
	if _, err = ctrl.Import(ctx, raw, "pay_stubs.json"); err != nil {
		t.Fatalf("import pay_stubs: %v", err)
	}

	backupPath := filepath.Join(tmpDir, "export.bak.db")

	backupRes, err := ctrl.Backup(ctx, backupPath)
	if err != nil {
		t.Fatalf("Backup failed: %v", err)
	}

	if backupRes.Path != backupPath || backupRes.SchemaVersion != 4 {
		t.Fatalf("unexpected BackupResult: %+v", backupRes)
	}

	if _, err = ctrl.Backup(ctx, backupPath); !errors.Is(err, sqlitevault.ErrDestinationExists) {
		t.Fatalf("duplicate Backup = %v, want ErrDestinationExists", err)
	}

	memCtrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("build mem controller: %v", err)
	}

	defer func() {
		if closeErr := memCtrl.Close(); closeErr != nil {
			t.Errorf("close memCtrl: %v", closeErr)
		}
	}()

	if got := memCtrl.BackupDir(); got != "" {
		t.Fatalf("memory BackupDir() = %q, want empty", got)
	}
}

func TestControllerVerifyVaultIntegrity(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	report, err := ctrl.VerifyVaultIntegrity(ctx)
	if err != nil || !report.Healthy {
		t.Fatalf("VerifyVaultIntegrity = (%+v, %v), want healthy", report, err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatalf("close ctrl: %v", err)
	}

	if _, err = ctrl.VerifyVaultIntegrity(ctx); err == nil {
		t.Fatal("expected VerifyVaultIntegrity error on closed vault")
	}
}

func TestControllerRestore(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()
	vaultPath := filepath.Join(tmpDir, "vault.db")

	ctrl, err := controller.NewBuilder().WithVaultPath(vaultPath).Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	raw := readGoldenFixture(t, "statement.json")
	if _, err = ctrl.Import(ctx, raw, "statement.json"); err != nil {
		t.Fatalf("import statement: %v", err)
	}

	backupPath := filepath.Join(tmpDir, "export.bak.db")

	backupRes, err := ctrl.Backup(ctx, backupPath)
	if err != nil {
		t.Fatalf("Backup failed: %v", err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatalf("close ctrl: %v", err)
	}

	restoredPath := filepath.Join(tmpDir, "restored.db")

	restoreRes, err := controller.Restore(ctx, backupPath, restoredPath, "")
	if err != nil {
		t.Fatalf("Restore failed: %v", err)
	}

	if restoreRes.BackupSHA256 != backupRes.SHA256 {
		t.Fatalf("Restore BackupSHA256 = %q, want %q", restoreRes.BackupSHA256, backupRes.SHA256)
	}

	restoredCtrl, err := controller.NewBuilder().WithVaultPath(restoredPath).Build(ctx)
	if err != nil {
		t.Fatalf("open restored vault: %v", err)
	}

	defer func() {
		if closeErr := restoredCtrl.Close(); closeErr != nil {
			t.Errorf("close restoredCtrl: %v", closeErr)
		}
	}()

	txs, err := restoredCtrl.ListTransactions(ctx)
	if err != nil || len(txs) == 0 {
		t.Fatalf("expected restored transactions, err=%v count=%d", err, len(txs))
	}

	if _, err = controller.Restore(
		ctx,
		filepath.Join(tmpDir, "missing.db"),
		restoredPath,
		"",
	); err == nil {
		t.Fatal("expected Restore error for missing backup")
	}
}
