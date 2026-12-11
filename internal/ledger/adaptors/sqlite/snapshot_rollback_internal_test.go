package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func openInternalSnapshotRepo(t *testing.T) (*sqlitevault.Vault, *Repository) {
	t.Helper()

	v, err := sqlitevault.NewVaultBuilder().WithPath(":memory:").Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = v.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := v.Close(); closeErr != nil {
			t.Errorf("close vault: %v", closeErr)
		}
	})

	repo, err := NewRepository(v)
	if err != nil {
		t.Fatal(err)
	}

	return v, repo
}

func rollbackTxCleanup(t *testing.T, tx *sql.Tx) {
	t.Helper()

	t.Cleanup(func() {
		if err := tx.Rollback(); err != nil && !errors.Is(err, sql.ErrTxDone) {
			t.Errorf("rollback tx: %v", err)
		}
	})
}

func seedRawAndCommittedBatchTx(t *testing.T, tx *sql.Tx, sha, batchID string) {
	t.Helper()

	ctx := t.Context()

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at)
		 VALUES (?, 'json_v1', 1, 'f.json', '{}', 'now')`,
		sha,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, summary_json, created_at, committed_at)
		 VALUES (?, 'committed', 'json_v1', 1, ?, '{}', 'now', 'now')`,
		batchID,
		sha,
	); err != nil {
		t.Fatal(err)
	}
}

func TestSnapshotRecordErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openInternalSnapshotRepo(t)

	tx, err := v.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	rollbackTxCleanup(t, tx)

	failRepo := &Repository{
		vault: v,
		newID: func() (string, error) { return "", errors.New("entropy fail") },
	}

	if err = failRepo.recordSnapshotCreatedTx(ctx, tx, "b1", "a1", 100, "now"); err == nil {
		t.Fatal("expected newID error in recordSnapshotCreatedTx")
	}

	if err = failRepo.upsertSnapshotAccountTx(ctx, tx, "b1", domain.Account{
		Institution:  "Amex",
		Name:         "New",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "now"); err == nil {
		t.Fatal("expected insertAccountTx error in upsertSnapshotAccountTx")
	}

	seedRawAndCommittedBatchTx(t, tx, "s1", "b1")

	acctID, err := repo.insertAccountTx(ctx, tx, domain.Account{
		Institution:  "Amex",
		Name:         "Existing",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, nil, "now")
	if err != nil {
		t.Fatal(err)
	}

	if err = failRepo.recordSnapshotUpdatedTx(ctx, tx, "b1", acctID, 500, "now"); err == nil {
		t.Fatal("expected newID error in recordSnapshotUpdatedTx")
	}

	if err = repo.recordSnapshotUpdatedTx(ctx, tx, "b1", "missing-acct", 500, "now"); err == nil {
		t.Fatal("expected missing account error in recordSnapshotUpdatedTx")
	}

	if err = repo.recordSnapshotCreatedTx(
		ctx,
		tx,
		"missing-batch",
		acctID,
		100,
		"now",
	); err == nil {
		t.Fatal("expected FK error in recordSnapshotCreatedTx")
	}

	if err = repo.recordSnapshotUpdatedTx(
		ctx,
		tx,
		"missing-batch",
		acctID,
		100,
		"now",
	); err == nil {
		t.Fatal("expected FK error in recordSnapshotUpdatedTx")
	}

	if err = repo.upsertSnapshotAccountTx(ctx, tx, "missing-batch", domain.Account{
		Institution:  "Amex",
		Name:         "Existing",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "now"); err == nil {
		t.Fatal("expected recordSnapshotUpdatedTx error in upsertSnapshotAccountTx")
	}
}

func TestSnapshotCanceledContextErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	v, repo := openInternalSnapshotRepo(t)

	tx, err := v.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	rollbackTxCleanup(t, tx)

	if _, err = repo.rollbackAccountSnapshotTx(canceledCtx, tx, "b1", false); err == nil {
		t.Fatal("expected canceled ctx error in rollbackAccountSnapshotTx")
	}

	if _, err = loadSnapshotChangesTx(canceledCtx, tx, "b1"); err == nil {
		t.Fatal("expected canceled ctx error in loadSnapshotChangesTx")
	}

	if _, err = countAccountDependentsTx(canceledCtx, tx, "a1"); err == nil {
		t.Fatal("expected canceled ctx error in countAccountDependentsTx")
	}

	if err = validateSnapshotRollbackTx(
		canceledCtx,
		tx,
		"b1",
		"now",
		[]snapshotChangeRow{{accountID: "a1", action: snapshotActionCreated}},
		true,
	); err == nil {
		t.Fatal("expected countAccountDependentsTx error in validateSnapshotRollbackTx")
	}

	if err = repo.revertSingleSnapshotChangeTx(
		canceledCtx,
		tx,
		"b1",
		snapshotChangeRow{accountID: "a1", action: snapshotActionCreated},
		"now",
	); err == nil {
		t.Fatal("expected delete error in revertSingleSnapshotChangeTx(created)")
	}

	if err = repo.revertSingleSnapshotChangeTx(
		canceledCtx,
		tx,
		"b1",
		snapshotChangeRow{accountID: "a1", action: snapshotActionUpdated},
		"now",
	); err == nil {
		t.Fatal("expected update error in revertSingleSnapshotChangeTx(updated)")
	}
}

func TestSnapshotRollbackTxFailurePaths(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	v1, repo1 := openInternalSnapshotRepo(t)
	if _, err := v1.DB().ExecContext(ctx, "DROP TABLE account_snapshot_changes"); err != nil {
		t.Fatal(err)
	}

	tx1, err := v1.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	rollbackTxCleanup(t, tx1)
	seedRawAndCommittedBatchTx(t, tx1, "s1", "b1")

	if _, err = repo1.rollbackAccountSnapshotTx(ctx, tx1, "b1", false); err == nil {
		t.Fatal("expected loadSnapshotChangesTx error when table dropped")
	}

	v2, repo2 := openInternalSnapshotRepo(t)

	tx2, err := v2.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	rollbackTxCleanup(t, tx2)
	seedRawAndCommittedBatchTx(t, tx2, "s2", "b2")

	acctID, err := repo2.insertAccountTx(ctx, tx2, domain.Account{
		Institution:  "Amex",
		Name:         "FailRevert",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, nil, "now")
	if err != nil {
		t.Fatal(err)
	}

	if err = repo2.recordSnapshotCreatedTx(ctx, tx2, "b2", acctID, 100, "now"); err != nil {
		t.Fatal(err)
	}

	if _, err = tx2.ExecContext(
		ctx,
		`CREATE TRIGGER block_snap_del BEFORE DELETE ON account_snapshot_changes
		 BEGIN SELECT RAISE(ABORT, 'blocked'); END`,
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo2.rollbackAccountSnapshotTx(ctx, tx2, "b2", true); err == nil {
		t.Fatal("expected delete snapshot changes trigger error")
	}

	if _, err = tx2.ExecContext(ctx, `DROP TRIGGER block_snap_del`); err != nil {
		t.Fatal(err)
	}

	repo2.newID = func() (string, error) { return "", errors.New("audit id fail") }
	if _, err = repo2.rollbackAccountSnapshotTx(ctx, tx2, "b2", true); err == nil {
		t.Fatal("expected revertSingleSnapshotChangeTx audit id error")
	}
}

func TestLoadSnapshotChangesScanAndRowsErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("mock rows err")

	badScanDB := sql.OpenDB(integrityErrConnector{
		rows: &integrityErrRows{
			cols: []string{
				"id",
				"account_id",
				"action",
				"b",
				"r",
				"f",
				"m",
				"rt",
				"g",
				"tb",
				"nb",
				"u",
			},
			data: [][]driver.Value{
				{nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, "bad-int", nil},
			},
			endErr: boom,
		},
	})

	t.Cleanup(func() { _ = badScanDB.Close() })

	badTx, err := badScanDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	rollbackTxCleanup(t, badTx)

	if _, err = loadSnapshotChangesTx(ctx, badTx, "b"); err == nil {
		t.Fatal("expected scan error in loadSnapshotChangesTx")
	}

	errRowsDB := sql.OpenDB(integrityErrConnector{
		rows: &integrityErrRows{
			cols: []string{
				"id",
				"account_id",
				"action",
				"b",
				"r",
				"f",
				"m",
				"rt",
				"g",
				"tb",
				"nb",
				"u",
			},
			endErr: boom,
		},
	})

	t.Cleanup(func() { _ = errRowsDB.Close() })

	errTx, err := errRowsDB.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	rollbackTxCleanup(t, errTx)

	if _, err = loadSnapshotChangesTx(ctx, errTx, "b"); !errors.Is(err, boom) {
		t.Fatalf("expected rows.Err %v, got %v", boom, err)
	}
}
