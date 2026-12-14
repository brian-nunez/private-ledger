package analytics_test

import (
	"math"
	"math/big"
	"slices"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestRunwayUsesUnroundedThreeMonthSpending(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ cash, spent int64 }{
		{1000, 1}, {1000, 2}, {4000, 401}, {10000, 3001}, {math.MaxInt64 / 2, math.MaxInt64},
	} {
		snap := overviewFixture(t)
		snap.Accounts[0].CurrentBalance = domain.Money(tc.cash)
		snap.Transactions[1].Amount = domain.Money(-tc.spent)

		result, err := analytics.BuildOverview(snap, nil, 6)
		if err != nil {
			t.Fatal(err)
		}

		months := new(big.Rat).Quo(big.NewRat(tc.cash, 1), big.NewRat(tc.spent, 3))
		tenths := new(big.Rat).Mul(months, big.NewRat(10, 1))

		want := new(big.Int).Quo(tenths.Num(), tenths.Denom()).Int64()
		if result.Cash.RunwayTenths != want {
			t.Errorf(
				"cash %d, spend %d: got %d tenths, want %d",
				tc.cash,
				tc.spent,
				result.Cash.RunwayTenths,
				want,
			)
		}
	}
}

func TestHistoryCarriesOpeningPositionsAcrossYearAndLeapDay(t *testing.T) {
	t.Parallel()

	points := []analytics.BalanceObservation{
		{
			AccountID: "fund",
			Group:     domain.AccountGroupBrokerage,
			Date:      analyticsDate(t, "2024-03-31"),
			Balance:   12100,
		},
		{
			AccountID: "cash",
			Group:     domain.AccountGroupCash,
			Date:      analyticsDate(t, "2023-06-30"),
			Balance:   9001,
		},
		{
			AccountID: "fund",
			Group:     domain.AccountGroupBrokerage,
			Date:      analyticsDate(t, "2023-12-31"),
			Balance:   11250,
		},
		{
			AccountID:     "cash",
			Date:          analyticsDate(t, "2024-01-02"),
			ArchiveChange: true,
			Archived:      true,
		},
		{
			AccountID: "cash",
			Group:     domain.AccountGroupCash,
			Date:      analyticsDate(t, "2024-02-29"),
			Balance:   -523,
		},
		{AccountID: "cash", Date: analyticsDate(t, "2024-03-10"), ArchiveChange: true},
	}
	before := slices.Clone(points)

	got, err := analytics.NetWorthHistory(points, 6)
	if err != nil || len(got) != 6 || !slices.Equal(points, before) {
		t.Fatalf("history %v, error %v", got, err)
	}

	for i, want := range []analytics.NetWorthPoint{
		{Year: 2023, Month: 10, Total: 9001, Cash: 9001},
		{Year: 2023, Month: 11, Total: 9001, Cash: 9001},
		{Year: 2023, Month: 12, Total: 20251, Cash: 9001, Brokerage: 11250},
		{Year: 2024, Month: 1, Total: 11250, Brokerage: 11250},
		{Year: 2024, Month: 2, Total: 11250, Brokerage: 11250},
		{Year: 2024, Month: 3, Total: 11577, Cash: -523, Brokerage: 12100},
	} {
		if got[i] != want {
			t.Errorf("month %d: got %+v, want %+v", i, got[i], want)
		}
	}
}

func TestProjectionRoundsSignedHalfCentsBeforeContribution(t *testing.T) {
	t.Parallel()

	accounts := []domain.Account{{ID: "a", CurrentBalance: 50}, {ID: "b", CurrentBalance: 50}}
	overrides := []domain.AccountRateSchedule{
		{AccountID: "a", Year: 2027, Month: 1, Rate: 120000, MonthlyContrib: 100},
		{AccountID: "b", Year: 2027, Month: 1, Rate: -120000, MonthlyContrib: 100},
	}

	got, err := analytics.ComputeProjections(accounts, overrides, 2026, 12, 1)
	if err != nil || len(got) != 1 || len(got[0].Accounts) != 2 {
		t.Fatalf("projections=%v, %v", got, err)
	}

	row := got[0]
	if row.EndYear != 2027 || row.EndMonth != 11 || row.Total != 300 ||
		row.Accounts[0].Balance != 151 ||
		row.Accounts[1].Balance != 149 {
		t.Fatalf("unexpected projection: %+v", row)
	}
}

func TestIncomeYearSeparatesActualWagesFromProjectedAndPassive(t *testing.T) {
	t.Parallel()

	periods := []domain.MonthlyIncomePeriod{
		{Year: 2025, Month: 12, Status: domain.IncomePeriodStatusActual, Pay: 999999},
	}

	for month := 12; month >= 1; month-- {
		status := domain.IncomePeriodStatusProjected
		if month <= 3 {
			status = domain.IncomePeriodStatusActual
		}

		periods = append(periods, domain.MonthlyIncomePeriod{
			Year:    2026,
			Month:   month,
			Status:  status,
			Pay:     100000,
			Bonus:   10000,
			Passive: 20000,
			PreTax:  5000,
			Fed:     11000,
			State:   4000,
			SS:      5000,
			Med:     1000,
		})
	}

	got, err := analytics.SummarizeIncome(
		2026,
		periods,
		domain.IncomeBaseline{Year: 2026, SSWageCap: 230000},
	)
	if err != nil {
		t.Fatal(err)
	}

	ytd := analytics.IncomeTotals{
		PaycheckGross: 300000, BonusGross: 30000, PassiveGross: 60000, PreTax: 15000,
		FederalTax: 33000, StateTax: 12000, SocialSecurity: 15000, Medicare: 3000, TotalFICA: 18000,
		TotalTaxes: 63000, Net: 312000, EffectiveTaxRate: 161538,
	}

	full := analytics.IncomeTotals{
		PaycheckGross:    1200000,
		BonusGross:       120000,
		PassiveGross:     240000,
		PreTax:           60000,
		FederalTax:       132000,
		StateTax:         48000,
		SocialSecurity:   60000,
		Medicare:         12000,
		TotalFICA:        72000,
		TotalTaxes:       252000,
		Net:              1248000,
		EffectiveTaxRate: 161538,
	}
	if got.YTDActual != ytd || got.EstFullYear != full || got.OASDICapStatus.CapHitMonth != 3 {
		t.Fatalf("income: %+v", got)
	}
}

func TestRefundsAndWithdrawalsAcrossCalendarYears(t *testing.T) {
	t.Parallel()
	snap := cashFlowFixture(t)
	snap.Transactions = append(
		snap.Transactions,
		domain.Transaction{
			PostedDate: analyticsDate(t, "2025-12-30"),
			FlowTypeID: "invest",
			AccountID:  "hsa",
			Amount:     2000,
		},
		domain.Transaction{
			PostedDate: analyticsDate(t, "2026-02-05"),
			FlowTypeID: "invest",
			AccountID:  "hsa",
			Amount:     -250,
		},
		domain.Transaction{
			PostedDate:      analyticsDate(t, "2026-02-07"),
			FlowTypeID:      "spend",
			Amount:          125,
			BucketID:        "food",
			MerchantGroupID: "grocery",
		},
	)

	report, err := analytics.BuildCashFlow(snap, 1)
	if err != nil || len(report.Months) != 1 || len(report.ContributionCapProgress) != 2 {
		t.Fatalf("cashflow: %v, %v", report, err)
	}

	feb := report.Months[0]

	limit := report.ContributionCapProgress[0]
	if feb.Spending != 375 || feb.NetSavings != 1625 || feb.SavingsRate != 812500 ||
		feb.SpendingTrends[0].Drift != 375000 ||
		limit.YTD != 750 ||
		limit.Remaining != 3250 ||
		limit.PctUsed != 187500 {
		t.Fatalf("cashflow: %+v", report)
	}
}
