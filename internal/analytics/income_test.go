package analytics_test

import (
	"errors"
	"math"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestIncomeSummarySeparatesActualsAndProjectsFullYear(t *testing.T) {
	t.Parallel()

	periods := []domain.MonthlyIncomePeriod{
		{
			Year:   2026,
			Month:  2,
			Status: domain.IncomePeriodStatusActual,
			Pay:    1200,
			Bonus:  300,
			SS:     90,
			Med:    20,
		},
		{
			Year:    2026,
			Month:   1,
			Status:  domain.IncomePeriodStatusActual,
			Pay:     1000,
			Passive: 50,
			PreTax:  100,
			Fed:     100,
			State:   50,
			SS:      60,
			Med:     15,
		},
		{Year: 2026, Month: 3, Status: domain.IncomePeriodStatusProjected, Pay: 2000, Fed: 200},
		{Year: 2025, Month: 12, Status: domain.IncomePeriodStatusActual, Pay: 900},
	}

	got, err := analytics.SummarizeIncome(2026, periods, domain.IncomeBaseline{SSWageCap: 2400})
	if err != nil {
		t.Fatal(err)
	}

	assertActualIncome(t, got.YTDActual)

	if got.EstFullYear.Net != 3915 || got.EstFullYear.FederalTax != 300 {
		t.Fatalf("full-year income=%+v", got.EstFullYear)
	}

	capStatus := got.OASDICapStatus
	if !capStatus.CapReached || capStatus.CapHitMonth != 2 || capStatus.YTDTaxableWages != 2400 ||
		capStatus.RemainingToCap != 0 {
		t.Fatalf("cap status=%+v", capStatus)
	}
}

func TestIncomeSummaryHandlesEmptyAndBelowCap(t *testing.T) {
	t.Parallel()

	empty, err := analytics.SummarizeIncome(2026, nil, domain.IncomeBaseline{})
	if err != nil || empty.YTDActual.Net != 0 || empty.OASDICapStatus.CapReached {
		t.Fatalf("empty income=%+v, %v", empty, err)
	}

	for _, pay := range []domain.Money{10, -10} {
		periods := []domain.MonthlyIncomePeriod{
			{Year: 2026, Month: 1, Status: domain.IncomePeriodStatusActual, Pay: pay},
		}

		out, incomeErr := analytics.SummarizeIncome(
			2026,
			periods,
			domain.IncomeBaseline{SSWageCap: 100},
		)
		if incomeErr != nil || out.OASDICapStatus.CapReached ||
			out.OASDICapStatus.RemainingToCap != 100-max(0, pay) {
			t.Fatalf("below cap status=%+v, %v", out.OASDICapStatus, incomeErr)
		}
	}
}

func TestIncomeSummaryRejectsInvalidYearAndOverflow(t *testing.T) {
	t.Parallel()

	if _, err := analytics.SummarizeIncome(
		0,
		nil,
		domain.IncomeBaseline{},
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("invalid year error=%v", err)
	}

	for _, status := range []domain.IncomePeriodStatus{domain.IncomePeriodStatusActual, domain.IncomePeriodStatusProjected} {
		period := domain.MonthlyIncomePeriod{
			Year:   2026,
			Month:  1,
			Status: status,
			Pay:    math.MaxInt64,
		}
		if _, err := analytics.SummarizeIncome(
			2026,
			[]domain.MonthlyIncomePeriod{period, period},
			domain.IncomeBaseline{},
		); !errors.Is(
			err,
			domain.ErrInvalidMoney,
		) {
			t.Fatalf("income overflow error=%v", err)
		}
	}

	oversizedRate := domain.MonthlyIncomePeriod{
		Year:   2026,
		Month:  1,
		Status: domain.IncomePeriodStatusActual,
		Pay:    1,
		Fed:    math.MaxInt64,
	}
	if _, err := analytics.SummarizeIncome(
		2026,
		[]domain.MonthlyIncomePeriod{oversizedRate},
		domain.IncomeBaseline{},
	); !errors.Is(
		err,
		domain.ErrInvalidMoney,
	) {
		t.Fatalf("income rate overflow error=%v", err)
	}
}

func assertActualIncome(t *testing.T, ytd analytics.IncomeTotals) {
	t.Helper()

	if ytd.PaycheckGross != 2200 || ytd.BonusGross != 300 || ytd.PassiveGross != 50 ||
		ytd.PreTax != 100 ||
		ytd.TotalFICA != 185 ||
		ytd.TotalTaxes != 335 ||
		ytd.Net != 2115 ||
		ytd.EffectiveTaxRate != 131373 {
		t.Fatalf("actual income=%+v", ytd)
	}
}
