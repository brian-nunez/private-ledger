package controller_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors/jsonv1"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func TestControllerReplayVerifyEmptyAndFullClean(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)

	// Empty vault -> Clean == true, BatchesReplayed == 0.
	emptyReport, err := ctrl.ReplayVerify(ctx)
	if err != nil || !emptyReport.Clean || emptyReport.BatchesReplayed != 0 {
		t.Fatalf("empty ReplayVerify = (%+v, %v)", emptyReport, err)
	}

	// Import statement, pay_stubs, account_snapshot, plus stage & reject one batch.
	if _, err = ctrl.Import(
		ctx,
		readGoldenFixture(t, "statement.json"),
		"statement.json",
	); err != nil {
		t.Fatalf("Import statement: %v", err)
	}

	if _, err = ctrl.Import(
		ctx,
		readGoldenFixture(t, "pay_stubs.json"),
		"pay_stubs.json",
	); err != nil {
		t.Fatalf("Import pay_stubs: %v", err)
	}

	if _, err = ctrl.Import(
		ctx,
		readGoldenFixture(t, "account_snapshot.json"),
		"account_snapshot.json",
	); err != nil {
		t.Fatalf("Import snapshot: %v", err)
	}

	// Stage and reject a duplicate batch so rejected batches exist in import_batches.
	dupSnap := []byte(`{
		"schema_version": 1,
		"payload_type": "account_snapshot",
		"source": "manual",
		"exported_at": "2026-12-02T00:00:00Z",
		"payload": {
			"as_of_date": "2026-12-02",
			"accounts": [{
				"institution": "Ally",
				"name": "Checking",
				"mask_last4": "9999",
				"account_group": "cash",
				"tax_bucket": "taxable",
				"rate_type": "apy",
				"annual_rate_pct": "1.00",
				"fee_pct": "0.00",
				"monthly_contrib": "0.00",
				"balance": "100.00"
			}]
		}
	}`)

	staged, err := ctrl.Stage(ctx, jsonv1.FormatName, dupSnap, "dup.json")
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}

	if _, _, err = ctrl.RejectBatch(ctx, staged.Batch.ID, "discard"); err != nil {
		t.Fatalf("RejectBatch: %v", err)
	}

	report, err := ctrl.ReplayVerify(ctx)
	if err != nil {
		t.Fatalf("ReplayVerify: %v", err)
	}

	if !report.Clean || report.BatchesReplayed != 3 ||
		len(report.Divergences) != 0 || len(report.BatchErrors) != 0 {
		t.Fatalf("expected clean replay of 3 committed batches, got %+v", report)
	}
}

func TestControllerReplayVerifyManualEditAndRuleDrift(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)

	if _, err := ctrl.Import(
		ctx,
		readGoldenFixture(t, "statement.json"),
		"statement.json",
	); err != nil {
		t.Fatalf("Import statement: %v", err)
	}

	txs, err := ctrl.ListTransactions(ctx)
	if err != nil || len(txs) < 2 {
		t.Fatalf("ListTransactions = (%d, %v)", len(txs), err)
	}

	// Manual edit on tx[0] display_description -> recorded in overridden_fields_json.
	if _, err = ctrl.EditTransaction(
		ctx, txs[0].ID, ledger.FieldDisplayDescription, "Custom Desc", "clean up",
	); err != nil {
		t.Fatalf("EditTransactionField: %v", err)
	}

	// Rule-applied bucket on tx[1] -> recorded in audit_events with source='rule'.
	bucket, _, err := ctrl.SaveBucket(ctx, domain.Bucket{Name: "Replay Custom Bucket"}, "add")
	if err != nil {
		t.Fatalf("SaveBucket: %v", err)
	}

	if err = ctrl.SaveCategorizationRule(ctx, domain.CategorizationRule{
		Priority:  1,
		Pattern:   txs[1].RawDescription,
		MatchMode: domain.MatchModeExact,
		BucketID:  bucket.ID,
		Enabled:   true,
	}); err != nil {
		t.Fatalf("SaveCategorizationRule: %v", err)
	}

	if _, err = ctrl.ApplyRules(ctx); err != nil {
		t.Fatalf("ApplyRules: %v", err)
	}

	report, err := ctrl.ReplayVerify(ctx)
	if err != nil {
		t.Fatalf("ReplayVerify: %v", err)
	}

	if !report.Clean || len(report.Divergences) != 0 || len(report.ExpectedDrift) < 2 {
		t.Fatalf("expected Clean=true with >=2 ExpectedDrift, got %+v", report)
	}
}

func execTamperSQL(t *testing.T, vaultPath, query string, args ...any) {
	t.Helper()

	ctx := t.Context()

	v, err := sqlitevault.NewVaultBuilder().WithPath(vaultPath).Build()
	if err != nil {
		t.Fatalf("Build vault: %v", err)
	}

	if err = v.Open(ctx); err != nil {
		t.Fatalf("Open vault: %v", err)
	}

	if _, err = v.DB().ExecContext(ctx, query, args...); err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}

	if err = v.Close(); err != nil {
		t.Fatalf("Close vault: %v", err)
	}
}

func TestControllerReplayVerifyDetectsTamperAndCorruptArtifact(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vaultPath := filepath.Join(t.TempDir(), "replay.db")

	ctrl, err := controller.NewBuilder().WithVaultPath(vaultPath).Build(ctx)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	impRes, err := ctrl.Import(ctx, readGoldenFixture(t, "statement.json"), "statement.json")
	if err != nil {
		t.Fatalf("Import: %v", err)
	}

	if closeErr := ctrl.Close(); closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	execTamperSQL(
		t,
		vaultPath,
		`UPDATE transactions SET amount_cents = amount_cents + 1 WHERE batch_id = ?`,
		impRes.Batch.ID,
	)

	ctrl2, err := controller.NewBuilder().WithVaultPath(vaultPath).Build(ctx)
	if err != nil {
		t.Fatalf("Build ctrl2: %v", err)
	}

	t.Cleanup(func() { _ = ctrl2.Close() })

	tamperReport, err := ctrl2.ReplayVerify(ctx)
	if err != nil {
		t.Fatalf("ReplayVerify tamper: %v", err)
	}

	if tamperReport.Clean || len(tamperReport.Divergences) == 0 {
		t.Fatalf("expected Clean=false with divergences on tamper, got %+v", tamperReport)
	}

	execTamperSQL(t, vaultPath, `UPDATE raw_artifacts SET raw_bytes = X'7B626164'`)

	corruptReport, err := ctrl2.ReplayVerify(ctx)
	if err != nil {
		t.Fatalf("ReplayVerify corrupt: %v", err)
	}

	if corruptReport.Clean || len(corruptReport.BatchErrors) != 1 ||
		corruptReport.BatchErrors[0].BatchID != impRes.Batch.ID {
		t.Fatalf("expected BatchErrors for %s, got %+v", impRes.Batch.ID, corruptReport)
	}
}

func TestControllerReplayVerifyClosedAndCancelledErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	_ = ctrl.Close()

	if _, repErr := ctrl.ReplayVerify(ctx); repErr == nil {
		t.Fatal("expected error on closed vault")
	}

	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()

	ctrl2 := openIncomeTestController(t)
	if _, repErr := ctrl2.ReplayVerify(cancelCtx); repErr == nil {
		t.Fatal("expected error on canceled context")
	}
}
