package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type stubIncomeRepo struct {
	baseline    domain.IncomeBaseline
	hasBaseline bool
	periods     []domain.MonthlyIncomePeriod
	event       domain.AuditEvent
	events      []domain.AuditEvent
	getErr      error
	upsertErr   error
	listErr     error
	statusErr   error
	editErr     error
	resetErr    error
	applyErr    error
	syncErr     error
}

func (s *stubIncomeRepo) GetIncomeBaseline(
	_ context.Context,
	_ int,
) (domain.IncomeBaseline, bool, error) {
	return s.baseline, s.hasBaseline, s.getErr
}

func (s *stubIncomeRepo) UpsertIncomeBaseline(
	_ context.Context,
	_ domain.IncomeBaseline,
	_ string,
) (domain.AuditEvent, error) {
	return s.event, s.upsertErr
}

func (s *stubIncomeRepo) ListMonthlyIncomePeriods(
	_ context.Context,
	_ int,
) ([]domain.MonthlyIncomePeriod, error) {
	return s.periods, s.listErr
}

func (s *stubIncomeRepo) SetMonthlyIncomeStatus(
	_ context.Context,
	_, _ int,
	_ domain.IncomePeriodStatus,
	_ string,
) (domain.AuditEvent, error) {
	return s.event, s.statusErr
}

func (s *stubIncomeRepo) EditMonthlyIncomeField(
	_ context.Context,
	_, _ int,
	_, _, _ string,
) (domain.AuditEvent, error) {
	return s.event, s.editErr
}

func (s *stubIncomeRepo) ResetMonthlyIncomeOverride(
	_ context.Context,
	_, _ int,
	_, _ string,
) (domain.AuditEvent, error) {
	return s.event, s.resetErr
}

func (s *stubIncomeRepo) ApplyBaselineToProjectedMonths(
	_ context.Context,
	_ int,
	_ string,
) ([]domain.AuditEvent, error) {
	return s.events, s.applyErr
}

func (s *stubIncomeRepo) SyncMonthlyPeriodFromPayStubs(
	_ context.Context,
	_, _ int,
	_ string,
) ([]domain.AuditEvent, error) {
	return s.events, s.syncErr
}

func TestMonthlyIncomeStateMachine(t *testing.T) {
	t.Parallel()

	if _, err := ledger.NewMonthlyIncomeState(domain.IncomePeriodStatus("bad")); !errors.Is(
		err,
		domain.ErrInvalidState,
	) {
		t.Fatalf("expected ErrInvalidState, got %v", err)
	}

	if st, err := ledger.NewMonthlyIncomeState(domain.IncomePeriodStatusActual); err != nil ||
		st.Name() != domain.IncomePeriodStatusActual {
		t.Fatalf("NewMonthlyIncomeState(actual) = (%v, %v)", st, err)
	}

	if _, err := ledger.NewMonthlyIncomeMachine(domain.MonthlyIncomePeriod{
		Year:   2026,
		Month:  1,
		Status: domain.IncomePeriodStatus("bad"),
	}); !errors.Is(err, domain.ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState, got %v", err)
	}

	m, err := ledger.NewMonthlyIncomeMachine(domain.MonthlyIncomePeriod{
		Year:   2026,
		Month:  1,
		Status: domain.IncomePeriodStatusProjected,
	})
	if err != nil {
		t.Fatalf("NewMonthlyIncomeMachine: %v", err)
	}

	if m.Status() != domain.IncomePeriodStatusProjected {
		t.Fatalf("status = %s, want projected", m.Status())
	}

	if trErr := m.MarkProjected(); !errors.Is(trErr, domain.ErrInvalidTransition) {
		t.Fatalf("same-state projected -> projected: got %v, want ErrInvalidTransition", trErr)
	}

	if trErr := m.TransitionTo(domain.IncomePeriodStatus("bad")); !errors.Is(
		trErr,
		domain.ErrInvalidEnum,
	) {
		t.Fatalf("invalid target status: got %v, want ErrInvalidEnum", trErr)
	}

	if trErr := m.TransitionTo(domain.IncomePeriodStatusActual); trErr != nil {
		t.Fatalf("projected -> actual: %v", trErr)
	}

	if m.Period().Status != domain.IncomePeriodStatusActual {
		t.Fatalf("period status = %s, want actual", m.Period().Status)
	}

	if trErr := m.MarkActual(); !errors.Is(trErr, domain.ErrInvalidTransition) {
		t.Fatalf("same-state actual -> actual: got %v, want ErrInvalidTransition", trErr)
	}

	if trErr := m.TransitionTo(domain.IncomePeriodStatusProjected); trErr != nil {
		t.Fatalf("actual -> projected: %v", trErr)
	}

	if m.Status() != domain.IncomePeriodStatusProjected {
		t.Fatalf("status = %s, want projected", m.Status())
	}
}

func TestValidateIncomeBaselineAndFields(t *testing.T) {
	t.Parallel()

	validFields := []string{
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
	for _, f := range validFields {
		if err := ledger.ValidateIncomePeriodEditableField(f); err != nil {
			t.Fatalf("ValidateIncomePeriodEditableField(%q): %v", f, err)
		}
	}

	if err := ledger.ValidateIncomePeriodEditableField("status"); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("expected ErrInvalidField, got %v", err)
	}

	valid := domain.IncomeBaseline{
		Year:             2026,
		BaseSalary:       18_000_000,
		AnnualBonus:      2_000_000,
		BonusMonth:       3,
		PaychecksPerYear: 24,
		FedRate:          220_000,
		StateRate:        50_000,
		SSRate:           62_000,
		SSWageCap:        17_610_000,
		MedRate:          14_500,
		PreTaxAnnual:     2_400_000,
	}
	if err := ledger.ValidateIncomeBaseline(valid); err != nil {
		t.Fatalf("valid baseline failed: %v", err)
	}

	badYear := valid

	badYear.Year = 1800
	if err := ledger.ValidateIncomeBaseline(badYear); !errors.Is(err, domain.ErrInvalidDate) {
		t.Fatalf("bad year: got %v", err)
	}

	badBonusMonth := valid

	badBonusMonth.BonusMonth = 13
	if err := ledger.ValidateIncomeBaseline(badBonusMonth); !errors.Is(err, domain.ErrInvalidDate) {
		t.Fatalf("bad bonus month: got %v", err)
	}

	badPP := valid

	badPP.PaychecksPerYear = 0
	if err := ledger.ValidateIncomeBaseline(badPP); !errors.Is(err, domain.ErrInvalidMoney) {
		t.Fatalf("bad paychecks_per_year: got %v", err)
	}

	badAmt := valid

	badAmt.BaseSalary = -1
	if err := ledger.ValidateIncomeBaseline(badAmt); !errors.Is(err, domain.ErrInvalidMoney) {
		t.Fatalf("negative amount: got %v", err)
	}

	badRate := valid

	badRate.FedRate = -1
	if err := ledger.ValidateIncomeBaseline(badRate); !errors.Is(err, domain.ErrInvalidRate) {
		t.Fatalf("negative rate: got %v", err)
	}
}

func TestProjectMonthlyIncomePeriodExactMathAndOASDICap(t *testing.T) {
	t.Parallel()

	if got := ledger.ApplyMicroPct(0, 62_000); got != 0 {
		t.Fatalf("ApplyMicroPct(0) = %d, want 0", got)
	}

	if got := ledger.ApplyMicroPct(100_000, 62_000); got != 6_200 {
		t.Fatalf("ApplyMicroPct(100_000, 6.2%%) = %d, want 6200", got)
	}

	baseline := domain.IncomeBaseline{
		Year:             2026,
		BaseSalary:       24_000_000,
		AnnualBonus:      1_200_000,
		BonusMonth:       3,
		PaychecksPerYear: 26,
		FedRate:          200_000,
		StateRate:        50_000,
		SSRate:           62_000,
		SSWageCap:        17_610_000,
		MedRate:          14_500,
		PreTaxAnnual:     2_600_000,
	}

	m3 := ledger.ProjectMonthlyIncomePeriod(domain.MonthlyIncomePeriod{
		Year:           2026,
		Month:          3,
		Status:         domain.IncomePeriodStatusProjected,
		PaychecksCount: 3,
	}, baseline, 0)
	if m3.Pay != 2_769_231 || m3.Bonus != 1_200_000 || m3.PreTax != 300_000 {
		t.Fatalf("month 3 projection unexpected: %+v", m3)
	}

	m11 := ledger.ProjectMonthlyIncomePeriod(domain.MonthlyIncomePeriod{
		Year:             2026,
		Month:            11,
		Status:           domain.IncomePeriodStatusProjected,
		PaychecksCount:   0,
		Fed:              999_999,
		OverriddenFields: []string{ledger.IncomePeriodFieldFedCents},
	}, baseline, 17_000_000)
	if m11.Pay != 2_000_000 || m11.Bonus != 0 || m11.SS != 37_820 || m11.Fed != 999_999 {
		t.Fatalf("month 11 projection unexpected: %+v", m11)
	}

	m12 := ledger.ProjectMonthlyIncomePeriod(domain.MonthlyIncomePeriod{
		Year:   2026,
		Month:  12,
		Status: domain.IncomePeriodStatusProjected,
	}, baseline, 19_000_000)
	if m12.SS != 0 {
		t.Fatalf("month 12 SS = %d, want 0", m12.SS)
	}

	uncapped := baseline
	uncapped.SSWageCap = 0

	mUncapped := ledger.ProjectMonthlyIncomePeriod(domain.MonthlyIncomePeriod{
		Year:   2026,
		Month:  12,
		Status: domain.IncomePeriodStatusProjected,
	}, uncapped, 99_000_000)
	if mUncapped.SS != 124_000 {
		t.Fatalf("uncapped SS = %d, want 124000", mUncapped.SS)
	}
}

func TestServiceIncomeOperations(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ev := domain.AuditEvent{ID: "aud-inc-1", EntityType: "income_baseline"}
	incRepo := &stubIncomeRepo{
		baseline: domain.IncomeBaseline{
			Year:             2026,
			BaseSalary:       12_000_000,
			BonusMonth:       3,
			PaychecksPerYear: 24,
		},
		hasBaseline: true,
		periods: []domain.MonthlyIncomePeriod{
			{Year: 2026, Month: 1, Status: domain.IncomePeriodStatusProjected},
		},
		event:  ev,
		events: []domain.AuditEvent{ev},
	}

	obs := &spyObserver{}
	baseRepo := &stubRepo{}

	svc, err := ledger.NewServiceBuilder().
		WithReader(baseRepo).
		WithWriter(baseRepo).
		WithIncome(incRepo).
		WithObserver(obs).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if got, ok, getErr := svc.GetIncomeBaseline(
		ctx,
		2026,
	); getErr != nil || !ok ||
		got.Year != 2026 {
		t.Fatalf("GetIncomeBaseline = (%+v, %v, %v)", got, ok, getErr)
	}

	if _, upErr := svc.UpsertIncomeBaseline(ctx, incRepo.baseline, "init"); upErr != nil {
		t.Fatalf("UpsertIncomeBaseline: %v", upErr)
	}

	if periods, listErr := svc.ListMonthlyIncomePeriods(
		ctx,
		2026,
	); listErr != nil ||
		len(periods) != 1 {
		t.Fatalf("ListMonthlyIncomePeriods = (%+v, %v)", periods, listErr)
	}

	if _, stErr := svc.SetMonthlyIncomeStatus(
		ctx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"lock",
	); stErr != nil {
		t.Fatalf("SetMonthlyIncomeStatus: %v", stErr)
	}

	if _, edErr := svc.EditMonthlyIncomeField(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldFedCents,
		"50000",
		"adj",
	); edErr != nil {
		t.Fatalf("EditMonthlyIncomeField: %v", edErr)
	}

	if _, rstErr := svc.ResetMonthlyIncomeOverride(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldFedCents,
		"unpin",
	); rstErr != nil {
		t.Fatalf("ResetMonthlyIncomeOverride: %v", rstErr)
	}

	if _, appErr := svc.ApplyBaselineToProjectedMonths(ctx, 2026, "recalc"); appErr != nil {
		t.Fatalf("ApplyBaselineToProjectedMonths: %v", appErr)
	}

	if _, synErr := svc.SyncMonthlyPeriodFromPayStubs(ctx, 2026, 1, "sync"); synErr != nil {
		t.Fatalf("SyncMonthlyPeriodFromPayStubs: %v", synErr)
	}

	if obs.count() != 6 {
		t.Fatalf("expected 6 audit notifications, got %d", obs.count())
	}
}

func buildFailingIncomeService(t *testing.T, boom error) *ledger.Service {
	t.Helper()

	baseRepo := &stubRepo{}
	incRepo := &stubIncomeRepo{
		getErr:    boom,
		upsertErr: boom,
		listErr:   boom,
		statusErr: boom,
		editErr:   boom,
		resetErr:  boom,
		applyErr:  boom,
		syncErr:   boom,
	}

	svc, err := ledger.NewServiceBuilder().
		WithReader(baseRepo).
		WithWriter(baseRepo).
		WithIncome(incRepo).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	return svc
}

func TestServiceIncomeBaselineAndStatusErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("db failure")
	svc := buildFailingIncomeService(t, boom)
	valid := domain.IncomeBaseline{Year: 2026, BonusMonth: 3, PaychecksPerYear: 24}

	if _, _, err := svc.GetIncomeBaseline(ctx, 2026); !errors.Is(err, boom) {
		t.Fatalf("GetIncomeBaseline err = %v", err)
	}

	if _, err := svc.UpsertIncomeBaseline(ctx, domain.IncomeBaseline{}, "bad"); err == nil {
		t.Fatal("expected validation error for empty baseline")
	}

	if _, err := svc.UpsertIncomeBaseline(ctx, valid, "ok"); !errors.Is(err, boom) {
		t.Fatalf("UpsertIncomeBaseline err = %v", err)
	}

	if _, err := svc.ListMonthlyIncomePeriods(ctx, 2026); !errors.Is(err, boom) {
		t.Fatalf("ListMonthlyIncomePeriods err = %v", err)
	}

	if _, err := svc.SetMonthlyIncomeStatus(
		ctx,
		1800,
		1,
		domain.IncomePeriodStatusActual,
		"r",
	); err == nil {
		t.Fatal("expected bad year error")
	}

	if _, err := svc.SetMonthlyIncomeStatus(
		ctx,
		2026,
		1,
		domain.IncomePeriodStatus("bad"),
		"r",
	); err == nil {
		t.Fatal("expected bad status error")
	}

	if _, err := svc.SetMonthlyIncomeStatus(
		ctx,
		2026,
		1,
		domain.IncomePeriodStatusActual,
		"r",
	); !errors.Is(
		err,
		boom,
	) {
		t.Fatalf("SetMonthlyIncomeStatus err = %v", err)
	}
}

func TestServiceIncomeEditApplyAndSyncErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	boom := errors.New("db failure")
	svc := buildFailingIncomeService(t, boom)

	if _, err := svc.EditMonthlyIncomeField(
		ctx,
		1800,
		1,
		ledger.IncomePeriodFieldFedCents,
		"1",
		"r",
	); err == nil {
		t.Fatal("expected bad year error")
	}

	if _, err := svc.EditMonthlyIncomeField(ctx, 2026, 1, "bad", "1", "r"); err == nil {
		t.Fatal("expected bad field error")
	}

	if _, err := svc.EditMonthlyIncomeField(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldFedCents,
		"1",
		"r",
	); !errors.Is(
		err,
		boom,
	) {
		t.Fatalf("EditMonthlyIncomeField err = %v", err)
	}

	if _, err := svc.ResetMonthlyIncomeOverride(
		ctx,
		1800,
		1,
		ledger.IncomePeriodFieldFedCents,
		"r",
	); err == nil {
		t.Fatal("expected bad year error")
	}

	if _, err := svc.ResetMonthlyIncomeOverride(ctx, 2026, 1, "bad", "r"); err == nil {
		t.Fatal("expected bad field error")
	}

	if _, err := svc.ResetMonthlyIncomeOverride(
		ctx,
		2026,
		1,
		ledger.IncomePeriodFieldFedCents,
		"r",
	); !errors.Is(
		err,
		boom,
	) {
		t.Fatalf("ResetMonthlyIncomeOverride err = %v", err)
	}

	if _, err := svc.ApplyBaselineToProjectedMonths(ctx, 1800, "r"); err == nil {
		t.Fatal("expected bad year error")
	}

	if _, err := svc.ApplyBaselineToProjectedMonths(ctx, 2026, "r"); !errors.Is(err, boom) {
		t.Fatalf("ApplyBaselineToProjectedMonths err = %v", err)
	}

	if _, err := svc.SyncMonthlyPeriodFromPayStubs(ctx, 1800, 1, "r"); err == nil {
		t.Fatal("expected bad year error")
	}

	if _, err := svc.SyncMonthlyPeriodFromPayStubs(ctx, 2026, 1, "r"); !errors.Is(err, boom) {
		t.Fatalf("SyncMonthlyPeriodFromPayStubs err = %v", err)
	}
}
