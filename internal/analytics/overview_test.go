package analytics_test

import (
	"errors"
	"math"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestBuildOverviewUsesCanonicalFlowBehaviors(t *testing.T) {
	t.Parallel()

	out, err := analytics.BuildOverview(overviewFixture(t), nil, 6)
	if err != nil {
		t.Fatal(err)
	}

	if out.Cash.RunwayTenths != 300 || out.Total != 6100 {
		t.Fatalf("unexpected cash overview: %+v", out)
	}

	if len(out.ContributionsVsGrowth) != 1 {
		t.Fatalf("investment growth=%+v", out.ContributionsVsGrowth)
	}

	got := out.ContributionsVsGrowth[0]
	if got.NetContributions != 800 || got.MarketChange != 300 || got.Return != 166666 {
		t.Fatalf("growth=%+v", got)
	}
}

func overviewFixture(t *testing.T) ledger.VaultSnapshot {
	t.Helper()

	date := analyticsDate(t, "2026-11-30")
	opening := domain.Money(1000)
	closing := domain.Money(2100)

	return ledger.VaultSnapshot{
		Accounts: []domain.Account{
			{
				ID:             "cash",
				AccountGroup:   domain.AccountGroupCash,
				TaxBucket:      domain.TaxBucketTaxable,
				CurrentBalance: 4000,
			},
			{
				ID:             "fund",
				AccountGroup:   domain.AccountGroupBrokerage,
				TaxBucket:      domain.TaxBucketTaxable,
				CurrentBalance: closing,
			},
		},
		FlowTypes: []domain.FlowType{
			{ID: "food", Behavior: domain.FlowBehaviorSpending},
			{ID: "invest", Behavior: domain.FlowBehaviorInvested},
		},
		Transactions: []domain.Transaction{
			{StatementID: "statement", FlowTypeID: "invest", Amount: 800, PostedDate: date},
			{FlowTypeID: "food", Amount: -400, PostedDate: date},
			{FlowTypeID: "food", Amount: -500, PostedDate: analyticsDate(t, "2026-06-30")},
		},
		Statements: []domain.Statement{
			{
				ID:             "statement",
				AccountID:      "fund",
				PeriodEnd:      date,
				OpeningBalance: &opening,
				ClosingBalance: &closing,
			},
			{AccountID: "cash", PeriodEnd: date},
		},
	}
}

func TestBuildOverviewRejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	date := analyticsDate(t, "2026-11-30")

	for _, tc := range []struct {
		name   string
		mutate func(*ledger.VaultSnapshot)
		months int
		want   error
	}{
		{name: "window", months: 1, mutate: func(_ *ledger.VaultSnapshot) {}, want: domain.ErrInvalidDate},
		{name: "spending overflow", mutate: func(s *ledger.VaultSnapshot) {
			for range 4 {
				s.Transactions = append(s.Transactions, domain.Transaction{FlowTypeID: "food", Amount: math.MinInt64, PostedDate: date})
			}
		}, want: domain.ErrInvalidMoney},
		{name: "portfolio overflow", mutate: func(s *ledger.VaultSnapshot) {
			s.Accounts[0].CurrentBalance = math.MaxInt64
		}, want: domain.ErrInvalidMoney},
		{name: "contribution overflow", mutate: func(s *ledger.VaultSnapshot) {
			s.Transactions = append(s.Transactions, domain.Transaction{StatementID: "statement", FlowTypeID: "invest", Amount: math.MaxInt64, PostedDate: date})
		}, want: domain.ErrInvalidMoney},
		{name: "investment return overflow", mutate: func(s *ledger.VaultSnapshot) {
			s.Statements[0].ClosingBalance = new(domain.Money(math.MaxInt64))
		}, want: domain.ErrInvalidMoney},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			fixture := overviewFixture(t)
			tc.mutate(&fixture)

			if _, err := analytics.BuildOverview(
				fixture,
				nil,
				tc.months,
			); !errors.Is(
				err,
				tc.want,
			) {
				t.Fatalf("overview returned %v, want %v", err, tc.want)
			}
		})
	}
}
