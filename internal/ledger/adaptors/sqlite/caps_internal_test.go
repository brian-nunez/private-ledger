package sqlite

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestContributionCapAuditFailureRollsBackWrite(t *testing.T) {
	t.Parallel()

	v, repo := openInternalSnapshotRepo(t)
	ctx := t.Context()

	fixture := `
INSERT INTO accounts (id, institution, name, account_group, tax_bucket, rate_type, created_at, updated_at)
VALUES ('acct', 'Bank', 'HSA', 'retirement', 'tax_free', 'apy', '', '');
CREATE TRIGGER reject_cap_audit BEFORE INSERT ON audit_events
BEGIN SELECT RAISE(ABORT, 'blocked cap audit'); END;
`
	if _, err := v.DB().ExecContext(ctx, fixture); err != nil {
		t.Fatal(err)
	}

	limitConfig := domain.ContributionCap{
		Year:      2026,
		Label:     "HSA",
		AccountID: "acct",
		AnnualCap: 430_000,
	}
	if _, err := repo.SaveContributionCap(ctx, limitConfig, "set limit"); err == nil {
		t.Fatal("cap save succeeded with failing audit")
	}

	snap, err := repo.ReadVaultSnapshot(ctx, false)
	if err != nil || len(snap.ContributionCaps) != 0 {
		t.Fatalf("failed cap write persisted data: %+v, %v", snap.ContributionCaps, err)
	}

	limitConfig.AnnualCap = -1
	if _, err = repo.SaveContributionCap(ctx, limitConfig, "negative cap"); err == nil {
		t.Fatal("database accepted a negative cap")
	}

	if _, err = scanContributionCap(v.DB().QueryRowContext(ctx, "SELECT 1")); err == nil {
		t.Fatal("scan accepted incomplete cap")
	}

	verifySuccessfulCapWrites(t, repo)

	if _, err = v.DB().ExecContext(ctx, "DROP TABLE contribution_caps"); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.SaveContributionCap(ctx, limitConfig, "missing table"); err == nil {
		t.Fatal("cap save succeeded without storage table")
	}
}

func verifySuccessfulCapWrites(t *testing.T, repo *Repository) {
	t.Helper()

	ctx := t.Context()

	db, err := repo.db()
	if err != nil {
		t.Fatal(err)
	}

	if _, err = db.ExecContext(ctx, "DROP TRIGGER reject_cap_audit"); err != nil {
		t.Fatal(err)
	}

	config := domain.ContributionCap{
		Year:      2026,
		Label:     "HSA",
		AccountID: "missing",
		AnnualCap: 430_000,
	}
	if _, err = repo.SaveContributionCap(ctx, config, "missing account"); err == nil {
		t.Fatal("cap save succeeded without a matching account")
	}

	config.AccountID = "acct"
	if _, err = repo.SaveContributionCap(ctx, config, "initial"); err != nil {
		t.Fatal(err)
	}

	config.AnnualCap = 440_000

	event, err := repo.SaveContributionCap(ctx, config, "update")
	if err != nil || event.OldValue != "4300.00" {
		t.Fatalf("audit of update=%+v, %v", event, err)
	}

	out, err := repo.ReadVaultSnapshot(ctx, false)
	if err != nil || len(out.ContributionCaps) != 1 || out.ContributionCaps[0] != config {
		t.Fatalf("stored caps=%+v, %v", out.ContributionCaps, err)
	}
}
