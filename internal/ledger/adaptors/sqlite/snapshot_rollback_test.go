package sqlite_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
)

func stageAndVerifySnapshotBatch(t *testing.T, repo *sqlite.Repository, batchID, sha string) {
	t.Helper()

	ctx := t.Context()

	if err := repo.StageBatch(ctx, domain.RawArtifact{
		SHA256:           sha,
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: batchID + ".json",
		RawBytes:         []byte(`{"schema_version":1,"payload_type":"account_snapshot"}`),
	}, domain.ImportBatch{
		ID:             batchID,
		State:          domain.BatchStateStaged,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: sha,
		SummaryJSON:    "{}",
	}); err != nil {
		t.Fatalf("StageBatch %s: %v", batchID, err)
	}

	if err := repo.UpdateBatchState(ctx, batchID, domain.BatchStateVerified, "{}"); err != nil {
		t.Fatalf("UpdateBatchState %s: %v", batchID, err)
	}
}

func TestRollbackAccountSnapshotRestoresUpdatedAccount(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	initial := domain.Account{
		Institution:    "Amex",
		Name:           "HYSA",
		MaskLast4:      "2270",
		AccountGroup:   domain.AccountGroupCash,
		TaxBucket:      domain.TaxBucketTaxable,
		RateType:       domain.RateTypeAPY,
		AnnualRate:     34000,
		Fee:            0,
		MonthlyContrib: 80000,
		CurrentBalance: 5840000,
	}

	stageAndVerifySnapshotBatch(t, repo, "snap-1", "sha-snap-1")

	if _, err := repo.CommitAccountSnapshot(ctx, "snap-1", []domain.Account{initial}); err != nil {
		t.Fatalf("CommitAccountSnapshot snap-1: %v", err)
	}

	updated := domain.Account{
		Institution:    "Amex",
		Name:           "HYSA",
		MaskLast4:      "2270",
		AccountGroup:   domain.AccountGroupBrokerage,
		TaxBucket:      domain.TaxBucketTaxFree,
		RateType:       domain.RateTypeReturn,
		AnnualRate:     42500,
		Fee:            3500,
		MonthlyContrib: 120000,
		CurrentBalance: 6100000,
	}

	stageAndVerifySnapshotBatch(t, repo, "snap-2", "sha-snap-2")

	if _, err := repo.CommitAccountSnapshot(ctx, "snap-2", []domain.Account{updated}); err != nil {
		t.Fatalf("CommitAccountSnapshot snap-2: %v", err)
	}

	if _, err := repo.RollbackBatch(ctx, "snap-2", false); err != nil {
		t.Fatalf("RollbackBatch snap-2: %v", err)
	}

	got, found, err := repo.FindAccountByKey(ctx, "Amex", "HYSA", "2270")
	if err != nil || !found {
		t.Fatalf("FindAccountByKey after rollback: found=%v err=%v", found, err)
	}

	if got.CurrentBalance != initial.CurrentBalance ||
		got.AnnualRate != initial.AnnualRate ||
		got.Fee != initial.Fee ||
		got.MonthlyContrib != initial.MonthlyContrib ||
		got.RateType != initial.RateType ||
		got.AccountGroup != initial.AccountGroup ||
		got.TaxBucket != initial.TaxBucket {
		t.Fatalf("restored account = %+v, want initial %+v", got, initial)
	}
}

func TestRollbackAccountSnapshotConflictGuards(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)

	base := domain.Account{
		Institution:    "Amex",
		Name:           "HYSA",
		MaskLast4:      "2270",
		AccountGroup:   domain.AccountGroupCash,
		TaxBucket:      domain.TaxBucketTaxable,
		RateType:       domain.RateTypeAPY,
		AnnualRate:     34000,
		CurrentBalance: 5000000,
	}

	stageAndVerifySnapshotBatch(t, repo, "snap-create", "sha-create")

	if _, err := repo.CommitAccountSnapshot(
		ctx,
		"snap-create",
		[]domain.Account{base},
	); err != nil {
		t.Fatalf("CommitAccountSnapshot snap-create: %v", err)
	}

	acct, _, err := repo.FindAccountByKey(ctx, "Amex", "HYSA", "2270")
	if err != nil {
		t.Fatal(err)
	}

	// Simulate a newer modification after commit (updated_at > committed_at).
	if _, err = v.DB().ExecContext(
		ctx,
		`UPDATE accounts SET updated_at = '2099-01-01T00:00:00Z' WHERE id = ?`,
		acct.ID,
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.RollbackBatch(ctx, "snap-create", false); !errors.Is(
		err,
		domain.ErrManualOverrideConflict,
	) {
		t.Fatalf(
			"rollback modified account without force = %v, want ErrManualOverrideConflict",
			err,
		)
	}

	// Attach a dependent rate schedule -> even forced rollback must refuse deleting created account.
	if _, err = v.DB().ExecContext(
		ctx,
		`INSERT INTO account_rate_schedules (account_id, year, month, rate_micro_pct, monthly_contrib_cents)
		 VALUES (?, 2026, 1, 42500, 50000)`,
		acct.ID,
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.RollbackBatch(ctx, "snap-create", true); !errors.Is(
		err,
		domain.ErrManualOverrideConflict,
	) {
		t.Fatalf(
			"forced rollback with dependent schedule = %v, want ErrManualOverrideConflict",
			err,
		)
	}

	// Remove dependent schedule -> forced rollback now succeeds.
	if _, err = v.DB().ExecContext(
		ctx,
		`DELETE FROM account_rate_schedules WHERE account_id = ?`,
		acct.ID,
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.RollbackBatch(ctx, "snap-create", true); err != nil {
		t.Fatalf("forced rollback after removing dependents: %v", err)
	}
}
