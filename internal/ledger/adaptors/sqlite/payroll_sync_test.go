package sqlite_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
)

func payrollPeriod(t *testing.T, repo *sqlite.Repository) domain.MonthlyIncomePeriod {
	t.Helper()

	rows, err := repo.ListMonthlyIncomePeriods(t.Context(), 2026)
	if err != nil || len(rows) != 1 || rows[0].Month != 12 {
		t.Fatalf("December only: %+v, %v", rows, err)
	}

	return rows[0]
}

func TestPayrollWritesSynchronizeOnlyActualMonths(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo, _ := openWriteRepo(t)
	stub := writePayStub(t)
	stub.Fed = 1000
	estimate := stub
	estimate.PayDate = mustDate(t, "2026-11-01")
	estimate.DedupeFingerprint = "estimate"
	estimate.Status = domain.StubStatusEstimated

	stageAndVerifyBatchHelper(t, repo, "a", "sha1")

	if _, err := repo.CommitPayStubs(ctx, "a", []domain.PayStub{stub, estimate, stub}); err != nil {
		t.Fatal(err)
	}

	first := payrollPeriod(t, repo)
	if first.Pay != 5000 || first.Fed != 1000 || first.PaychecksCount != 1 ||
		first.Status != domain.IncomePeriodStatusActual {
		t.Fatalf("initial: %+v", first)
	}

	if _, err := repo.EditMonthlyIncomeField(
		ctx,
		2026,
		12,
		ledger.IncomePeriodFieldFedCents,
		"777",
		"pin",
	); err != nil {
		t.Fatal(err)
	}

	stub.DedupeFingerprint = "second"

	stageAndVerifyBatchHelper(t, repo, "b", "sha2")

	if _, err := repo.CommitPayStubs(ctx, "b", []domain.PayStub{stub}); err != nil {
		t.Fatal(err)
	}

	if p := payrollPeriod(t, repo); p.Pay != 10000 || p.Fed != 777 || p.PaychecksCount != 2 {
		t.Fatalf("combined: %+v", p)
	}

	assertPayrollRollback(t, repo)
}

func assertPayrollRollback(t *testing.T, repo *sqlite.Repository) {
	t.Helper()

	ctx := t.Context()
	if _, err := repo.RollbackBatch(ctx, "b", false); err != nil {
		t.Fatal(err)
	}

	if p := payrollPeriod(t, repo); p.Pay != 5000 || p.Fed != 777 || p.PaychecksCount != 1 {
		t.Fatalf("rollback: %+v", p)
	}

	if _, err := repo.RollbackBatch(ctx, "a", false); err != nil {
		t.Fatal(err)
	}

	if p := payrollPeriod(
		t,
		repo,
	); p.Pay != 0 || p.Fed != 777 ||
		p.Status != domain.IncomePeriodStatusProjected {
		t.Fatalf("last rollback: %+v", p)
	}
}

const blockPayroll = `CREATE TRIGGER reject_sync BEFORE INSERT ON monthly_income_periods BEGIN SELECT RAISE(ABORT,'blocked sync'); END`

func TestPayrollSyncFailureAbortsWholeMutation(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo, v := openWriteRepo(t)
	stageAndVerifyBatchHelper(t, repo, "a", "sha")
	stubs := []domain.PayStub{writePayStub(t)}
	execWriteFixture(t, v, blockPayroll)

	_, err := repo.CommitPayStubs(ctx, "a", stubs)
	requireWriteError(t, err, "blocked sync")
	execWriteFixture(t, v, "DROP TRIGGER reject_sync")

	if n, commitErr := repo.CommitPayStubs(ctx, "a", stubs); commitErr != nil || n != 1 {
		t.Fatalf("retry %d %v", n, commitErr)
	}

	rows, err := repo.ListPayStubs(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("pay stubs: %+v %v", rows, err)
	}

	id := rows[0].ID

	execWriteFixture(t, v, blockPayroll)

	amounts := ledger.PayStubAmounts{Gross: 6000, Net: 6000}
	_, err = repo.EditPayStubAmounts(ctx, id, amounts, "raise")
	requireWriteError(t, err, "blocked sync")
	_, err = repo.EditPayStubField(ctx, id, ledger.PayStubFieldStubType, "bonus", "classify")
	requireWriteError(t, err, "blocked sync")
	_, err = repo.RollbackBatch(ctx, "a", false)
	requireWriteError(t, err, "blocked sync")

	if got, getErr := repo.GetPayStub(
		ctx,
		id,
	); getErr != nil || got.Gross != 5000 ||
		got.StubType != domain.StubTypePaycheck {
		t.Fatalf("mutation leaked: %+v %v", got, getErr)
	}

	execWriteFixture(t, v, "DROP TRIGGER reject_sync")

	if _, err = repo.EditPayStubAmounts(ctx, id, amounts, "raise"); err != nil {
		t.Fatal(err)
	}

	if p := payrollPeriod(t, repo); p.Pay != 6000 {
		t.Fatalf("edited: %+v", p)
	}
}

func TestPayrollRejectsUnreadableDates(t *testing.T) {
	t.Parallel()
	repo, v := openWriteRepo(t)
	stageAndVerifyBatchHelper(t, repo, "a", "sha")
	execWriteFixture(
		t,
		v,
		`CREATE TRIGGER corrupt_date AFTER INSERT ON pay_stubs BEGIN UPDATE pay_stubs SET pay_date='broken'; END`,
	)
	_, err := repo.CommitPayStubs(t.Context(), "a", []domain.PayStub{writePayStub(t)})
	requireWriteError(t, err, "scan payroll month")
	execWriteFixture(t, v, "DROP TRIGGER corrupt_date")

	if _, err = repo.CommitPayStubs(
		t.Context(),
		"a",
		[]domain.PayStub{writePayStub(t)},
	); err != nil {
		t.Fatal(err)
	}

	execWriteFixture(t, v, "UPDATE pay_stubs SET pay_date='broken'")
	_, err = repo.RollbackBatch(t.Context(), "a", false)
	requireWriteError(t, err, "scan payroll month")
}

func TestPayrollStatusChangesReclassifyMonth(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	repo, _ := openWriteRepo(t)
	stageAndVerifyBatchHelper(t, repo, "a", "sha")

	if _, err := repo.CommitPayStubs(ctx, "a", []domain.PayStub{writePayStub(t)}); err != nil {
		t.Fatal(err)
	}

	rows, err := repo.ListPayStubs(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("stubs: %+v %v", rows, err)
	}

	id := rows[0].ID
	if _, err = repo.EditPayStubField(
		ctx,
		id,
		ledger.PayStubFieldStatus,
		"estimated",
		"correct",
	); err != nil {
		t.Fatal(err)
	}

	if p := payrollPeriod(t, repo); p.Status != domain.IncomePeriodStatusProjected || p.Pay != 0 {
		t.Fatalf("estimated: %+v", p)
	}

	if _, err = repo.EditPayStubField(
		ctx,
		id,
		ledger.PayStubFieldStatus,
		"actual",
		"paid",
	); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.EditPayStubField(
		ctx,
		id,
		ledger.PayStubFieldStubType,
		"bonus",
		"classify",
	); err != nil {
		t.Fatal(err)
	}

	if p := payrollPeriod(
		t,
		repo,
	); p.Status != domain.IncomePeriodStatusActual || p.Bonus != 5000 ||
		p.Pay != 0 {
		t.Fatalf("bonus: %+v", p)
	}
}
