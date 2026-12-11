package controller_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
)

func TestControllerDiffReadOnlyNewAccount(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)
	stmtRaw := readGoldenFixture(t, "statement.json")

	diff1, err := ctrl.Diff(ctx, jsonv1.FormatName, stmtRaw, "statement.json")
	if err != nil {
		t.Fatalf("Diff 1: %v", err)
	}

	if !diff1.CanCommit || len(diff1.Accounts) != 1 || !diff1.Accounts[0].IsNew ||
		diff1.Accounts[0].BeforeBalance != nil {
		t.Fatalf("unexpected diff1: %+v", diff1)
	}

	batches, err := ctrl.ListBatches(ctx)
	if err != nil || len(batches) != 0 {
		t.Fatalf("Diff mutated import_batches: (%d, %v)", len(batches), err)
	}

	accts, err := ctrl.ListAccounts(ctx)
	if err != nil || len(accts) != 0 {
		t.Fatalf("Diff mutated accounts: (%d, %v)", len(accts), err)
	}
}

func TestControllerDiffExistingAccountDelta(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)

	snap1 := readGoldenFixture(t, "account_snapshot.json")
	if _, impErr := ctrl.Import(ctx, snap1, "snap1.json"); impErr != nil {
		t.Fatalf("Import snap1: %v", impErr)
	}

	snap2 := []byte(`{
		"schema_version": 1,
		"payload_type": "account_snapshot",
		"source": "manual",
		"exported_at": "2026-12-01T00:00:00Z",
		"payload": {
			"as_of_date": "2026-12-01",
			"accounts": [{
				"institution": "Amex",
				"name": "HYSA",
				"mask_last4": "2270",
				"account_group": "cash",
				"tax_bucket": "taxable",
				"rate_type": "apy",
				"annual_rate_pct": "3.40",
				"fee_pct": "0.00",
				"monthly_contrib": "800.00",
				"balance": "60000.00"
			}]
		}
	}`)

	diff2, err := ctrl.Diff(ctx, jsonv1.FormatName, snap2, "snap2.json")
	if err != nil || !diff2.CanCommit || len(diff2.Accounts) != 1 {
		t.Fatalf("Diff 2 = (%+v, %v)", diff2, err)
	}

	ad := diff2.Accounts[0]
	if ad.IsNew || ad.BeforeBalance == nil || ad.AfterBalance == nil ||
		*ad.Delta != (*ad.AfterBalance-*ad.BeforeBalance) {
		t.Fatalf("unexpected existing account diff: %+v", ad)
	}
}

func TestControllerDiffBlockingError(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)

	badStmt := []byte(`{
		"schema_version": 1,
		"payload_type": "statement",
		"source": "manual",
		"exported_at": "2026-12-01T00:00:00Z",
		"payload": {
			"account": {
				"institution": "Chase",
				"name": "Checking",
				"mask_last4": "1234",
				"account_group": "cash",
				"tax_bucket": "taxable"
			},
			"period": {
				"start_date": "2026-11-01",
				"end_date": "2026-11-30"
			},
			"opening_balance": "100.00",
			"closing_balance": "999.00",
			"transactions": [{
				"posted_date": "2026-11-10",
				"description": "Coffee",
				"amount": "-5.00"
			}]
		}
	}`)

	diff, err := ctrl.Diff(ctx, jsonv1.FormatName, badStmt, "bad.json")
	if err != nil {
		t.Fatalf("Diff badStmt: %v", err)
	}

	if diff.CanCommit || diff.Errors == 0 || len(diff.Report.Errors) != diff.Errors {
		t.Fatalf("expected CanCommit=false with errors, got %+v", diff)
	}
}

func TestControllerStageCommitAndGetBatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)
	stmtRaw := readGoldenFixture(t, "statement.json")

	staged, err := ctrl.Stage(ctx, jsonv1.FormatName, stmtRaw, "statement.json")
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}

	if staged.Batch.State != domain.BatchStateVerified {
		t.Fatalf("staged state = %s, want verified", staged.Batch.State)
	}

	txs, err := ctrl.ListTransactions(ctx)
	if err != nil || len(txs) != 0 {
		t.Fatalf("expected 0 transactions after Stage, got (%d, %v)", len(txs), err)
	}

	detail, err := ctrl.GetBatch(ctx, staged.Batch.ID)
	if err != nil || detail.Batch.ID != staged.Batch.ID || len(detail.Artifact.RawBytes) == 0 {
		t.Fatalf("GetBatch = (%+v, %v)", detail, err)
	}

	committed, err := ctrl.CommitBatch(ctx, staged.Batch.ID)
	if err != nil {
		t.Fatalf("CommitBatch: %v", err)
	}

	if committed.Batch.State != domain.BatchStateCommitted || committed.RecordsApplied == 0 {
		t.Fatalf("unexpected CommitBatch result: %+v", committed)
	}

	if _, _, rejErr := ctrl.RejectBatch(ctx, staged.Batch.ID, "too late"); !errors.Is(
		rejErr,
		domain.ErrInvalidTransition,
	) {
		t.Fatalf("expected ErrInvalidTransition rejecting committed batch, got %v", rejErr)
	}
}

func TestControllerStageAndRejectBatch(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	auditObs := &accountAuditSpy{}

	ctrl, err := controller.NewBuilder().
		WithVaultPath(":memory:").
		WithAuditObserver(auditObs).
		Build(ctx)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	stubsRaw := readGoldenFixture(t, "pay_stubs.json")

	staged, err := ctrl.Stage(ctx, jsonv1.FormatName, stubsRaw, "pay_stubs.json")
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}

	rejBatch, rejEv, err := ctrl.RejectBatch(ctx, staged.Batch.ID, "duplicate file")
	if err != nil {
		t.Fatalf("RejectBatch: %v", err)
	}

	if rejBatch.State != domain.BatchStateRejected || rejEv.EntityType != "import_batch" {
		t.Fatalf("unexpected RejectBatch result: (%+v, %+v)", rejBatch, rejEv)
	}

	if len(auditObs.events) == 0 {
		t.Fatal("expected AuditObserver to receive reject audit event")
	}

	if _, comErr := ctrl.CommitBatch(ctx, staged.Batch.ID); !errors.Is(
		comErr,
		domain.ErrInvalidTransition,
	) {
		t.Fatalf("expected ErrInvalidTransition committing rejected batch, got %v", comErr)
	}
}

func TestControllerDiffStageNotFoundAndErrorPaths(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)

	if _, err := ctrl.Diff(ctx, "unknown", []byte(`{}`), "bad.json"); err == nil {
		t.Fatal("expected Diff error for unsupported format")
	}

	if _, err := ctrl.Stage(ctx, "unknown", []byte(`{}`), "bad.json"); err == nil {
		t.Fatal("expected Stage error for unsupported format")
	}

	if _, err := ctrl.CommitBatch(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("CommitBatch missing err = %v, want ErrNotFound", err)
	}

	if _, _, err := ctrl.RejectBatch(ctx, "missing", "r"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("RejectBatch missing err = %v, want ErrNotFound", err)
	}

	if _, err := ctrl.GetBatch(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetBatch missing err = %v, want ErrNotFound", err)
	}
}
