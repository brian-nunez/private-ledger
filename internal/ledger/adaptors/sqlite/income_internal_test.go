package sqlite

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestIncomeClosedDBErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vault, repo := openInternalSnapshotRepo(t)
	_ = vault.Close()

	if _, _, err := repo.GetIncomeBaseline(ctx, 2026); err == nil {
		t.Fatal("expected closed DB error on GetIncomeBaseline")
	}

	if _, err := repo.YTDActualPayStubGross(ctx, 2026); err == nil {
		t.Fatal("expected closed DB error on YTDActualPayStubGross")
	}

	if _, err := repo.ListMonthlyIncomePeriods(ctx, 2026); err == nil {
		t.Fatal("expected closed DB error on ListMonthlyIncomePeriods")
	}

	if _, err := repo.UpsertIncomeBaseline(ctx, domain.IncomeBaseline{
		Year: 2026, BonusMonth: 3, PaychecksPerYear: 24,
	}, "r"); err == nil {
		t.Fatal("expected closed DB error on UpsertIncomeBaseline")
	}

	if _, err := repo.SetMonthlyIncomeStatus(
		ctx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"r",
	); err == nil {
		t.Fatal("expected closed DB error on SetMonthlyIncomeStatus")
	}

	if _, err := repo.EditMonthlyIncomeField(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldPayCents,
		"1",
		"r",
	); err == nil {
		t.Fatal("expected closed DB error on EditMonthlyIncomeField")
	}

	if _, err := repo.ResetMonthlyIncomeOverride(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldPayCents,
		"r",
	); err == nil {
		t.Fatal("expected closed DB error on ResetMonthlyIncomeOverride")
	}

	if _, err := repo.ApplyBaselineToProjectedMonths(ctx, 2026, "r"); err == nil {
		t.Fatal("expected closed DB error on ApplyBaselineToProjectedMonths")
	}

	if _, err := repo.SyncMonthlyPeriodFromPayStubs(ctx, 2026, 1, "r"); err == nil {
		t.Fatal("expected closed DB error on SyncMonthlyPeriodFromPayStubs")
	}
}

func TestIncomeBadOverrideJSONAndDroppedTables(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vault, _ := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = vault.Close() })

	db := vault.DB()

	if _, err := db.ExecContext(ctx, `
INSERT INTO monthly_income_periods (year, month, status, overridden_fields_json)
VALUES (2026, 1, 'projected', '{bad-json')`); err != nil {
		t.Fatalf("insert bad json: %v", err)
	}

	if _, _, err := getMonthlyIncomePeriodQuery(ctx, db, 2026, 1); err == nil {
		t.Fatal("expected decodeOverriddenFields error")
	}

	vaultDrop, repoDrop := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = vaultDrop.Close() })

	tx, err := vaultDrop.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}

	t.Cleanup(func() { rollbackTxCleanup(t, tx) })

	for _, ddl := range []string{
		`DROP TABLE pay_stubs`,
		`DROP TABLE monthly_income_periods`,
		`DROP TABLE income_baselines`,
	} {
		if _, dropErr := tx.ExecContext(ctx, ddl); dropErr != nil {
			t.Fatalf("%s: %v", ddl, dropErr)
		}
	}

	if _, txErr := repoDrop.upsertIncomeBaselineTx(ctx, tx, domain.IncomeBaseline{
		Year: 2026, BonusMonth: 3, PaychecksPerYear: 24,
	}, "r"); txErr == nil {
		t.Fatal("expected upsertIncomeBaselineTx error")
	}

	if _, txErr := repoDrop.setMonthlyIncomeStatusTx(
		ctx,
		tx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"r",
	); txErr == nil {
		t.Fatal("expected setMonthlyIncomeStatusTx error")
	}

	if _, txErr := repoDrop.editMonthlyIncomeFieldTx(
		ctx,
		tx,
		2026,
		1,
		ledger.IncomePeriodFieldPayCents,
		1,
		"r",
	); txErr == nil {
		t.Fatal("expected editMonthlyIncomeFieldTx error")
	}

	if _, txErr := repoDrop.resetMonthlyIncomeOverrideTx(
		ctx,
		tx,
		2026,
		1,
		ledger.IncomePeriodFieldPayCents,
		"r",
	); txErr == nil {
		t.Fatal("expected resetMonthlyIncomeOverrideTx error")
	}

	if _, txErr := repoDrop.applyBaselineToProjectedMonthsTx(ctx, tx, 2026, "r"); txErr == nil {
		t.Fatal("expected applyBaselineToProjectedMonthsTx error")
	}

	if _, txErr := repoDrop.syncMonthlyPeriodFromPayStubsTx(ctx, tx, 2026, 1, "r"); txErr == nil {
		t.Fatal("expected syncMonthlyPeriodFromPayStubsTx error")
	}

	if txErr := upsertMonthlyIncomePeriodTx(
		ctx,
		tx,
		emptyMonthlyIncomePeriod(2026, 1, domain.IncomePeriodStatusProjected),
	); txErr == nil {
		t.Fatal("expected upsertMonthlyIncomePeriodTx error")
	}
}

func TestIncomeYTDQueryAndMissingMonthlyTableErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	v2, r2 := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = v2.Close() })

	if _, err := v2.DB().ExecContext(ctx, `DROP TABLE pay_stubs`); err != nil {
		t.Fatalf("drop pay_stubs: %v", err)
	}

	if _, err := r2.YTDActualPayStubGross(ctx, 2026); err == nil {
		t.Fatal("expected YTDActualPayStubGross error")
	}

	v3, r3 := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = v3.Close() })

	if _, err := r3.UpsertIncomeBaseline(ctx, domain.IncomeBaseline{
		Year: 2026, BaseSalary: 12_000_000, BonusMonth: 3, PaychecksPerYear: 24,
	}, "seed"); err != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", err)
	}

	tx, err := v3.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}

	t.Cleanup(func() { rollbackTxCleanup(t, tx) })

	if _, dropErr := tx.ExecContext(ctx, `DROP TABLE monthly_income_periods`); dropErr != nil {
		t.Fatalf("drop monthly_income_periods: %v", dropErr)
	}

	if _, txErr := r3.applyBaselineToProjectedMonthsTx(ctx, tx, 2026, "r"); txErr == nil {
		t.Fatal("expected loadMonthlyPeriodsMapTx error")
	}

	if _, txErr := r3.syncMonthlyPeriodFromPayStubsTx(ctx, tx, 2026, 1, "r"); txErr == nil {
		t.Fatal("expected getMonthlyIncomePeriodQuery error in sync")
	}
}

func TestIncomeBlockedMonthlyUpdatesAndInvalidStoredStatus(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vault, repo := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = vault.Close() })

	if _, err := repo.UpsertIncomeBaseline(ctx, domain.IncomeBaseline{
		Year: 2026, BaseSalary: 12_000_000, BonusMonth: 3, PaychecksPerYear: 24,
	}, "seed"); err != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", err)
	}

	if _, err := repo.ApplyBaselineToProjectedMonths(ctx, 2026, "seed"); err != nil {
		t.Fatalf("ApplyBaselineToProjectedMonths: %v", err)
	}

	tx, err := vault.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}

	t.Cleanup(func() { rollbackTxCleanup(t, tx) })

	if _, pErr := tx.ExecContext(ctx, `PRAGMA ignore_check_constraints = ON`); pErr != nil {
		t.Fatalf("pragma: %v", pErr)
	}

	if _, uErr := tx.ExecContext(
		ctx,
		`UPDATE monthly_income_periods SET status = 'broken' WHERE year = 2026 AND month = 1`,
	); uErr != nil {
		t.Fatalf("corrupt status: %v", uErr)
	}

	if _, stErr := repo.setMonthlyIncomeStatusTx(
		ctx,
		tx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"r",
	); stErr == nil {
		t.Fatal("expected NewMonthlyIncomeMachine error")
	}

	if _, trErr := tx.ExecContext(ctx, `
CREATE TRIGGER block_mip_update BEFORE UPDATE ON monthly_income_periods
BEGIN SELECT RAISE(ABORT, 'blocked'); END`); trErr != nil {
		t.Fatalf("create trigger: %v", trErr)
	}

	if _, txErr := repo.setMonthlyIncomeStatusTx(
		ctx,
		tx,
		2026,
		2,
		domain.IncomePeriodStatusActual,
		"r",
	); txErr == nil {
		t.Fatal("expected blocked update error on setMonthlyIncomeStatusTx")
	}

	if _, txErr := repo.editMonthlyIncomeFieldTx(
		ctx,
		tx,
		2026,
		2,
		ledger.IncomePeriodFieldPayCents,
		1,
		"r",
	); txErr == nil {
		t.Fatal("expected blocked update error on editMonthlyIncomeFieldTx")
	}

	if _, txErr := repo.resetMonthlyIncomeOverrideTx(
		ctx,
		tx,
		2026,
		2,
		ledger.IncomePeriodFieldPayCents,
		"r",
	); txErr == nil {
		t.Fatal("expected blocked update error on resetMonthlyIncomeOverrideTx")
	}

	if _, txErr := repo.applyBaselineToProjectedMonthsTx(ctx, tx, 2026, "r"); txErr == nil {
		t.Fatal("expected blocked update error on applyBaselineToProjectedMonthsTx")
	}

	if _, txErr := repo.syncMonthlyPeriodFromPayStubsTx(ctx, tx, 2026, 2, "r"); txErr == nil {
		t.Fatal("expected blocked update error on syncMonthlyPeriodFromPayStubsTx")
	}
}

func TestIncomeBlockedAuditInserts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vault, repo := openInternalSnapshotRepo(t)
	t.Cleanup(func() { _ = vault.Close() })

	if _, err := repo.UpsertIncomeBaseline(ctx, domain.IncomeBaseline{
		Year: 2026, BaseSalary: 12_000_000, BonusMonth: 3, PaychecksPerYear: 24,
	}, "seed"); err != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", err)
	}

	tx, err := vault.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatalf("BeginTx: %v", err)
	}

	t.Cleanup(func() { rollbackTxCleanup(t, tx) })

	if _, trErr := tx.ExecContext(ctx, `
CREATE TRIGGER block_ib_upsert BEFORE UPDATE ON income_baselines
BEGIN SELECT RAISE(ABORT, 'blocked'); END`); trErr != nil {
		t.Fatalf("create trigger: %v", trErr)
	}

	if _, txErr := repo.upsertIncomeBaselineTx(ctx, tx, domain.IncomeBaseline{
		Year: 2026, BaseSalary: 13_000_000, BonusMonth: 3, PaychecksPerYear: 24,
	}, "r"); txErr == nil {
		t.Fatal("expected blocked upsert error")
	}

	if _, trErr := tx.ExecContext(ctx, `
CREATE TRIGGER block_audit_ins BEFORE INSERT ON audit_events
BEGIN SELECT RAISE(ABORT, 'blocked'); END`); trErr != nil {
		t.Fatalf("create audit trigger: %v", trErr)
	}

	if _, txErr := repo.applyBaselineToProjectedMonthsTx(ctx, tx, 2026, "r"); txErr == nil {
		t.Fatal("expected blocked audit error in applyBaselineToProjectedMonthsTx")
	}

	if _, txErr := repo.syncMonthlyPeriodFromPayStubsTx(ctx, tx, 2026, 1, "r"); txErr == nil {
		t.Fatal("expected blocked audit error in syncMonthlyPeriodFromPayStubsTx")
	}
}
