package sqlite_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
)

func sampleIncomeBaseline() domain.IncomeBaseline {
	return domain.IncomeBaseline{
		Year:             2026,
		BaseSalary:       24_000_000,
		AnnualBonus:      1_000_000,
		BonusMonth:       3,
		PaychecksPerYear: 26,
		FedRate:          200_000,
		StateRate:        50_000,
		SSRate:           62_000,
		SSWageCap:        17_610_000,
		MedRate:          14_500,
		PreTaxAnnual:     2_400_000,
	}
}

func seedYearMonths(t *testing.T, repo *sqlite.Repository, b domain.IncomeBaseline) {
	t.Helper()

	ctx := t.Context()

	if _, err := repo.UpsertIncomeBaseline(ctx, b, "init"); err != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", err)
	}

	if _, err := repo.ApplyBaselineToProjectedMonths(ctx, b.Year, "seed"); err != nil {
		t.Fatalf("ApplyBaselineToProjectedMonths: %v", err)
	}
}

func TestIncomeBaselineCRUDAndValidation(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()

	if _, found, err := repo.GetIncomeBaseline(ctx, 2026); err != nil || found {
		t.Fatalf("expected not found, got (%v, %v)", found, err)
	}

	b := sampleIncomeBaseline()

	ev, err := repo.UpsertIncomeBaseline(ctx, b, "initial baseline")
	if err != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", err)
	}

	if ev.Source != domain.AuditSourceManual || ev.EntityID != "2026" {
		t.Fatalf("unexpected audit event: %+v", ev)
	}

	b.BaseSalary = 25_000_000

	ev2, err := repo.UpsertIncomeBaseline(ctx, b, "raise")
	if err != nil {
		t.Fatalf("second UpsertIncomeBaseline: %v", err)
	}

	if ev2.OldValue == "" || ev2.NewValue == ev2.OldValue {
		t.Fatalf("expected non-empty changed old/new audit values: %+v", ev2)
	}

	got, found, err := repo.GetIncomeBaseline(ctx, 2026)
	if err != nil || !found || got.BaseSalary != 25_000_000 {
		t.Fatalf("GetIncomeBaseline = (%+v, %v, %v)", got, found, err)
	}

	bad := b
	bad.PaychecksPerYear = 0

	if _, badErr := repo.UpsertIncomeBaseline(
		ctx,
		bad,
		"bad",
	); !errors.Is(
		badErr,
		domain.ErrInvalidMoney,
	) {
		t.Fatalf("expected ErrInvalidMoney, got %v", badErr)
	}
}

func TestApplyBaselineProjectedOASDICapAndPinnedOverride(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()

	b := domain.IncomeBaseline{
		Year:             2026,
		BaseSalary:       19_200_000,
		AnnualBonus:      0,
		BonusMonth:       3,
		PaychecksPerYear: 24,
		FedRate:          200_000,
		StateRate:        50_000,
		SSRate:           62_000,
		SSWageCap:        17_000_000,
		MedRate:          14_500,
		PreTaxAnnual:     1_200_000,
	}
	seedYearMonths(t, repo, b)

	for m := 1; m <= 10; m++ {
		if _, err := repo.SetMonthlyIncomeStatus(
			ctx,
			2026,
			m,
			domain.IncomePeriodStatusActual,
			"lock",
		); err != nil {
			t.Fatalf("SetMonthlyIncomeStatus month %d: %v", m, err)
		}
	}

	if _, err := repo.EditMonthlyIncomeField(
		ctx,
		2026,
		11,
		ledger.IncomePeriodFieldFedCents,
		"777777",
		"pin fed",
	); err != nil {
		t.Fatalf("EditMonthlyIncomeField: %v", err)
	}

	b.BaseSalary = 24_000_000
	if _, err := repo.UpsertIncomeBaseline(ctx, b, "raise"); err != nil {
		t.Fatalf("UpsertIncomeBaseline raise: %v", err)
	}

	events, err := repo.ApplyBaselineToProjectedMonths(ctx, 2026, "reapply")
	if err != nil || len(events) != 2 {
		t.Fatalf("reapply = (%d, %v), want 2 events", len(events), err)
	}

	periods, err := repo.ListMonthlyIncomePeriods(ctx, 2026)
	if err != nil || len(periods) != 12 {
		t.Fatalf("ListMonthlyIncomePeriods = (%d, %v)", len(periods), err)
	}

	if periods[0].Pay != 1_600_000 || periods[9].Pay != 1_600_000 {
		t.Fatalf("actual months modified: m1=%+v m10=%+v", periods[0], periods[9])
	}

	assertProjectedOASDIMonths(t, periods[10], periods[11])
}

func assertProjectedOASDIMonths(t *testing.T, m11, m12 domain.MonthlyIncomePeriod) {
	t.Helper()

	if m11.Pay != 2_000_000 || m11.Fed != 777_777 || m11.SS != 62_000 {
		t.Fatalf("month 11 unexpected: %+v", m11)
	}

	if m12.Pay != 2_000_000 || m12.SS != 0 {
		t.Fatalf("month 12 unexpected: %+v", m12)
	}
}

func TestMonthlyIncomeNotFoundAndValidationErrors(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()

	if _, err := repo.ApplyBaselineToProjectedMonths(
		ctx,
		2026,
		"none",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if _, err := repo.ApplyBaselineToProjectedMonths(
		ctx,
		1800,
		"bad",
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("expected ErrInvalidDate, got %v", err)
	}

	if _, err := repo.SetMonthlyIncomeStatus(
		ctx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if _, err := repo.EditMonthlyIncomeField(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldPayCents,
		"100",
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if _, err := repo.ResetMonthlyIncomeOverride(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldPayCents,
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if _, err := repo.SetMonthlyIncomeStatus(
		ctx,
		1800,
		1,
		domain.IncomePeriodStatusActual,
		"r",
	); err == nil {
		t.Fatal("expected invalid year")
	}

	if _, err := repo.EditMonthlyIncomeField(
		ctx,
		1800,
		1,
		ledger.IncomePeriodFieldPayCents,
		"1",
		"r",
	); err == nil {
		t.Fatal("expected invalid year")
	}

	if _, err := repo.EditMonthlyIncomeField(ctx, 2026, 1, "bad", "1", "r"); err == nil {
		t.Fatal("expected invalid field")
	}

	if _, err := repo.EditMonthlyIncomeField(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldPayCents,
		"-5",
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidMoney,
	) {
		t.Fatalf("expected ErrInvalidMoney, got %v", err)
	}

	if _, err := repo.ResetMonthlyIncomeOverride(
		ctx,
		1800,
		1,
		ledger.IncomePeriodFieldPayCents,
		"r",
	); err == nil {
		t.Fatal("expected invalid year")
	}

	if _, err := repo.ResetMonthlyIncomeOverride(ctx, 2026, 1, "bad", "r"); err == nil {
		t.Fatal("expected invalid field")
	}

	if _, err := repo.SyncMonthlyPeriodFromPayStubs(ctx, 1800, 1, "r"); err == nil {
		t.Fatal("expected invalid year")
	}
}

func TestMonthlyIncomeSameStateTransitionAndAllFieldEdits(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()

	seedYearMonths(t, repo, sampleIncomeBaseline())

	if _, err := repo.SetMonthlyIncomeStatus(
		ctx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"lock",
	); err != nil {
		t.Fatalf("projected -> actual: %v", err)
	}

	beforeAudit, err := repo.ListAuditEvents(ctx, "monthly_income_period", "2026-01")
	if err != nil {
		t.Fatalf("ListAuditEvents: %v", err)
	}

	if _, dupErr := repo.SetMonthlyIncomeStatus(
		ctx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"dup",
	); !errors.Is(
		dupErr,
		domain.ErrInvalidTransition,
	) {
		t.Fatalf("expected ErrInvalidTransition, got %v", dupErr)
	}

	afterAudit, err := repo.ListAuditEvents(ctx, "monthly_income_period", "2026-01")
	if err != nil || len(afterAudit) != len(beforeAudit) {
		t.Fatalf(
			"audit count changed on rejected transition: %d -> %d (err=%v)",
			len(beforeAudit),
			len(afterAudit),
			err,
		)
	}

	fields := []string{
		ledger.IncomePeriodFieldPaychecksCount,
		ledger.IncomePeriodFieldPayCents,
		ledger.IncomePeriodFieldBonusCents,
		ledger.IncomePeriodFieldPassiveCents,
		ledger.IncomePeriodFieldPreTaxCents,
		ledger.IncomePeriodFieldFedCents,
		ledger.IncomePeriodFieldStateCents,
		ledger.IncomePeriodFieldSSCents,
		ledger.IncomePeriodFieldMedCents,
	}
	for _, f := range fields {
		if _, editErr := repo.EditMonthlyIncomeField(
			ctx,
			2026,
			2,
			f,
			"123",
			"edit",
		); editErr != nil {
			t.Fatalf("EditMonthlyIncomeField(%s): %v", f, editErr)
		}
	}

	if _, rstErr := repo.ResetMonthlyIncomeOverride(
		ctx,
		2026,
		2,
		ledger.IncomePeriodFieldMedCents,
		"unpin",
	); rstErr != nil {
		t.Fatalf("ResetMonthlyIncomeOverride: %v", rstErr)
	}

	periods, err := repo.ListMonthlyIncomePeriods(ctx, 2026)
	if err != nil {
		t.Fatalf("ListMonthlyIncomePeriods: %v", err)
	}

	if slices.Contains(periods[1].OverriddenFields, ledger.IncomePeriodFieldMedCents) {
		t.Fatalf("med_cents should be unpinned: %+v", periods[1].OverriddenFields)
	}
}

func seedMarchPayStubs(t *testing.T, repo *sqlite.Repository) {
	t.Helper()

	ctx := t.Context()

	stubs := []domain.PayStub{
		{
			ID:                "ps-inc-1",
			BatchID:           "b-inc-1",
			PayDate:           mustDate(t, "2026-03-15"),
			Source:            "Acme Payroll",
			StubType:          domain.StubTypePaycheck,
			Status:            domain.StubStatusActual,
			Gross:             500_000,
			PreTax:            50_000,
			Fed:               100_000,
			State:             25_000,
			SS:                31_000,
			Med:               7_250,
			Net:               286_750,
			DedupeFingerprint: "fp-inc-1",
		},
		{
			ID:                "ps-inc-2",
			BatchID:           "b-inc-1",
			PayDate:           mustDate(t, "2026-03-31"),
			Source:            "Acme Bonus",
			StubType:          domain.StubTypeBonus,
			Status:            domain.StubStatusActual,
			Gross:             200_000,
			Fed:               44_000,
			State:             10_000,
			SS:                12_400,
			Med:               2_900,
			Net:               130_700,
			DedupeFingerprint: "fp-inc-2",
		},
		{
			ID:                "ps-inc-3",
			BatchID:           "b-inc-1",
			PayDate:           mustDate(t, "2026-03-31"),
			Source:            "Dividends",
			StubType:          domain.StubTypePassive,
			Status:            domain.StubStatusActual,
			Gross:             30_000,
			Net:               30_000,
			DedupeFingerprint: "fp-inc-3",
		},
	}

	if err := repo.StageBatch(ctx, domain.RawArtifact{
		SHA256:           "sha-income-sync",
		SourceFormat:     "json_v1",
		SchemaVersion:    1,
		OriginalFilename: "stubs.json",
		RawBytes:         []byte(`{}`),
		CreatedAt:        "2026-03-31T00:00:00Z",
	}, domain.ImportBatch{
		ID:             "b-inc-1",
		State:          domain.BatchStateVerified,
		SourceFormat:   "json_v1",
		SchemaVersion:  1,
		ArtifactSHA256: "sha-income-sync",
		CreatedAt:      "2026-03-31T00:00:00Z",
	}); err != nil {
		t.Fatalf("StageBatch: %v", err)
	}

	if _, err := repo.CommitPayStubs(ctx, "b-inc-1", stubs); err != nil {
		t.Fatalf("CommitPayStubs: %v", err)
	}
}

func TestSyncMonthlyPeriodFromPayStubsAndYTDGross(t *testing.T) {
	t.Parallel()

	repo := openTestRepo(t)
	ctx := t.Context()

	seedMarchPayStubs(t, repo)

	ytd, err := repo.YTDActualPayStubGross(ctx, 2026)
	if err != nil || ytd != 700_000 {
		t.Fatalf("YTDActualPayStubGross = (%d, %v), want 700000", ytd, err)
	}

	events, err := repo.SyncMonthlyPeriodFromPayStubs(ctx, 2026, 3, "march close")
	if err != nil || len(events) != 1 {
		t.Fatalf("SyncMonthlyPeriodFromPayStubs = (%d, %v)", len(events), err)
	}

	periods, err := repo.ListMonthlyIncomePeriods(ctx, 2026)
	if err != nil || len(periods) != 1 {
		t.Fatalf("ListMonthlyIncomePeriods = (%+v, %v)", periods, err)
	}

	want := domain.MonthlyIncomePeriod{
		Year:           2026,
		Month:          3,
		Status:         domain.IncomePeriodStatusActual,
		PaychecksCount: 1,
		Pay:            500_000,
		Bonus:          200_000,
		Passive:        30_000,
		PreTax:         50_000,
		Fed:            144_000,
		State:          35_000,
		SS:             43_400,
		Med:            10_150,
	}
	assertPeriodAmountsEqual(t, periods[0], want)

	if _, pinErr := repo.EditMonthlyIncomeField(
		ctx,
		2026,
		3,
		ledger.IncomePeriodFieldFedCents,
		"999999",
		"pin",
	); pinErr != nil {
		t.Fatalf("EditMonthlyIncomeField: %v", pinErr)
	}

	if _, resyncErr := repo.SyncMonthlyPeriodFromPayStubs(
		ctx,
		2026,
		3,
		"resync",
	); resyncErr != nil {
		t.Fatalf("second SyncMonthlyPeriodFromPayStubs: %v", resyncErr)
	}

	periods, err = repo.ListMonthlyIncomePeriods(ctx, 2026)
	if err != nil || periods[0].Fed != 999_999 {
		t.Fatalf("pinned fed_cents should survive resync: %+v (err=%v)", periods, err)
	}
}

func assertPeriodAmountsEqual(t *testing.T, got, want domain.MonthlyIncomePeriod) {
	t.Helper()

	if got.PaychecksCount != want.PaychecksCount || got.Pay != want.Pay ||
		got.Bonus != want.Bonus || got.Passive != want.Passive ||
		got.PreTax != want.PreTax || got.Fed != want.Fed ||
		got.State != want.State || got.SS != want.SS || got.Med != want.Med {
		t.Fatalf("monthly period = %+v, want %+v", got, want)
	}
}
