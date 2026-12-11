package sqlite

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestPayStubSQLAndAuditErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openInternalSnapshotRepo(t)

	if _, err := v.DB().ExecContext(
		ctx,
		`INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at)
		 VALUES ('sha_ps', 'json_v1', 1, 'ps.json', '{}', 'now')`,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := v.DB().ExecContext(
		ctx,
		`INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, summary_json, created_at, committed_at)
		 VALUES ('b_ps', 'committed', 'json_v1', 1, 'sha_ps', '{}', 'now', 'now')`,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := v.DB().ExecContext(
		ctx,
		`INSERT INTO pay_stubs (id, batch_id, pay_date, source, stub_type, status, gross_cents, pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, net_cents, dedupe_fingerprint, overridden_fields_json, created_at, updated_at)
		 VALUES ('ps_e', 'b_ps', '2026-01-15', 'Acme', 'paycheck', 'actual', 1000, 0, 0, 0, 0, 0, 1000, 'fp_e', '["source"]', 'now', 'now')`,
	); err != nil {
		t.Fatal(err)
	}

	// Failing newID covers audit insert failure in EditPayStubAmounts.
	origNewID := repo.newID
	repo.newID = func() (string, error) { return "", errors.New("id fail") }

	if _, err := repo.EditPayStubAmounts(
		ctx,
		"ps_e",
		ledger.PayStubAmounts{Gross: 2000, Net: 2000},
		"r",
	); err == nil {
		t.Fatal("expected audit error in EditPayStubAmounts")
	}

	repo.newID = origNewID

	// Trigger blocks UPDATE on pay_stubs for EditPayStubField, EditPayStubAmounts, ResetPayStubOverride.
	if _, err := v.DB().ExecContext(
		ctx,
		`CREATE TRIGGER block_ps_upd BEFORE UPDATE ON pay_stubs
		 BEGIN SELECT RAISE(ABORT, 'blocked'); END`,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.EditPayStubField(
		ctx,
		"ps_e",
		ledger.PayStubFieldSource,
		"New",
		"r",
	); err == nil {
		t.Fatal("expected trigger error in EditPayStubField")
	}

	if _, err := repo.EditPayStubAmounts(
		ctx,
		"ps_e",
		ledger.PayStubAmounts{Gross: 2000, Net: 2000},
		"r",
	); err == nil {
		t.Fatal("expected trigger error in EditPayStubAmounts")
	}

	if _, err := repo.ResetPayStubOverride(
		ctx,
		"ps_e",
		ledger.PayStubFieldSource,
		"r",
	); err == nil {
		t.Fatal("expected trigger error in ResetPayStubOverride")
	}

	// Dropped table error on getPayStubQuery.
	vDrop, repoDrop := openInternalSnapshotRepo(t)
	if _, err := vDrop.DB().ExecContext(ctx, "DROP TABLE pay_stubs"); err != nil {
		t.Fatal(err)
	}

	if _, err := repoDrop.GetPayStub(ctx, "ps_e"); err == nil {
		t.Fatal("expected GetPayStub error on dropped table")
	}

	// Closed vault errors.
	if err := v.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.GetPayStub(ctx, "ps_e"); err == nil {
		t.Fatal("expected GetPayStub error on closed vault")
	}

	if _, err := repo.ListPayStubsFiltered(ctx, ledger.PayStubFilter{}); err == nil {
		t.Fatal("expected ListPayStubsFiltered error on closed vault")
	}
}
