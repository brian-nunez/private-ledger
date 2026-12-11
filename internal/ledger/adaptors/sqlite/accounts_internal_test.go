package sqlite

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestAccountsAndRateSchedulesErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openInternalSnapshotRepo(t)

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "seed")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 1, Rate: 42500, MonthlyContrib: 50000,
	}, "seed"); err != nil {
		t.Fatal(err)
	}

	origNewID := repo.newID
	repo.newID = func() (string, error) { return "", errors.New("id fail") }

	if _, _, err = repo.CreateAccount(ctx, domain.Account{
		Institution: "Chase", Name: "New", AccountGroup: domain.AccountGroupCash,
		TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY,
	}, "r"); err == nil {
		t.Fatal("expected CreateAccount newID error")
	}

	calls := 0
	repo.newID = func() (string, error) {
		calls++
		if calls == 1 {
			return "id-ok-1", nil
		}

		return "", errors.New("audit id fail")
	}

	if _, _, err = repo.CreateAccount(ctx, domain.Account{
		Institution: "Chase", Name: "New2", AccountGroup: domain.AccountGroupCash,
		TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY,
	}, "r"); err == nil {
		t.Fatal("expected CreateAccount audit id error")
	}

	repo.newID = func() (string, error) { return "", errors.New("audit id fail") }

	if _, err = repo.EditAccountField(ctx, acct.ID, ledger.AccountFieldName, "X", "r"); err == nil {
		t.Fatal("expected EditAccountField audit error")
	}

	if _, err = repo.SetAccountArchived(ctx, acct.ID, true, "r"); err == nil {
		t.Fatal("expected SetAccountArchived audit error")
	}

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 2,
	}, "r"); err == nil {
		t.Fatal("expected UpsertAccountRateSchedule audit error")
	}

	if _, err = repo.FillForwardAccountRate(ctx, acct.ID, 2026, 6, 0, 0, "r"); err == nil {
		t.Fatal("expected FillForwardAccountRate audit error")
	}

	if _, err = repo.DeleteAccountRateSchedule(ctx, acct.ID, 2026, 1, "r"); err == nil {
		t.Fatal("expected DeleteAccountRateSchedule audit error")
	}

	repo.newID = origNewID

	if err = v.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.GetAccount(ctx, acct.ID); err == nil {
		t.Fatal("expected GetAccount error on closed vault")
	}

	if _, err = repo.ListAccountRateSchedules(ctx, acct.ID, 2026); err == nil {
		t.Fatal("expected ListAccountRateSchedules error on closed vault")
	}
}

func TestAccountsSQLFailureBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openInternalSnapshotRepo(t)

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "seed")
	if err != nil {
		t.Fatal(err)
	}

	vDrop, repoDrop := openInternalSnapshotRepo(t)
	if _, err = vDrop.DB().ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}

	if _, err = vDrop.DB().ExecContext(ctx, "DROP TABLE accounts"); err != nil {
		t.Fatal(err)
	}

	if _, err = repoDrop.GetAccount(ctx, "a1"); err == nil {
		t.Fatal("expected GetAccount error on dropped accounts table")
	}

	if _, _, err = repoDrop.CreateAccount(ctx, domain.Account{
		Institution: "A", Name: "B", AccountGroup: domain.AccountGroupCash,
		TaxBucket: domain.TaxBucketTaxable, RateType: domain.RateTypeAPY,
	}, "r"); err == nil {
		t.Fatal("expected CreateAccount error on dropped accounts table")
	}

	if _, err = v.DB().ExecContext(
		ctx,
		`CREATE TRIGGER block_acct_upd BEFORE UPDATE ON accounts
		 BEGIN SELECT RAISE(ABORT, 'blocked'); END`,
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.EditAccountField(
		ctx,
		acct.ID,
		ledger.AccountFieldName,
		"Blocked",
		"r",
	); err == nil {
		t.Fatal("expected EditAccountField update trigger error")
	}

	if _, err = repo.SetAccountArchived(ctx, acct.ID, true, "r"); err == nil {
		t.Fatal("expected SetAccountArchived update trigger error")
	}
}

func TestRateSchedulesSQLAndScanErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	v, repo := openInternalSnapshotRepo(t)

	acct, _, err := repo.CreateAccount(ctx, domain.Account{
		Institution:  "Amex",
		Name:         "HYSA",
		MaskLast4:    "2270",
		AccountGroup: domain.AccountGroupCash,
		TaxBucket:    domain.TaxBucketTaxable,
		RateType:     domain.RateTypeAPY,
	}, "seed")
	if err != nil {
		t.Fatal(err)
	}

	if _, err = v.DB().ExecContext(ctx, `DROP TABLE account_rate_schedules`); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.ListAccountRateSchedules(ctx, acct.ID, 2026); err == nil {
		t.Fatal("expected ListAccountRateSchedules error on dropped table")
	}

	if _, err = repo.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID: acct.ID, Year: 2026, Month: 1,
	}, "r"); err == nil {
		t.Fatal("expected UpsertAccountRateSchedule error on dropped table")
	}

	if _, err = repo.DeleteAccountRateSchedule(ctx, acct.ID, 2026, 1, "r"); err == nil {
		t.Fatal("expected DeleteAccountRateSchedule error on dropped table")
	}

	tx, err := v.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}

	rollbackTxCleanup(t, tx)

	if err = checkAccountKeyConflictOnEditTx(
		canceledCtx,
		tx,
		acct,
		ledger.AccountFieldName,
		"New",
	); err == nil {
		t.Fatal("expected canceled ctx error in checkAccountKeyConflictOnEditTx")
	}

	boom := errors.New("scan fail")
	badDB := sql.OpenDB(integrityErrConnector{
		rows: &integrityErrRows{
			cols:   []string{"account_id", "year", "month", "rate", "contrib"},
			data:   [][]driver.Value{{nil, "bad-int", "bad-int", "bad-int", "bad-int"}},
			endErr: boom,
		},
	})

	t.Cleanup(func() { _ = badDB.Close() })

	if err = scanIntegrityRows(ctx, badDB, "rate", "SELECT 1", nil, func(s rowScanner) error {
		_, scanErr := scanAccountRateSchedule(s)

		return scanErr
	}); err == nil {
		t.Fatal("expected scan error")
	}
}
