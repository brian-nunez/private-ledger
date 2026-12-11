package analytics_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestContributionsVsGrowthUsesExactStatementChanges(t *testing.T) {
	t.Parallel()

	periods := []analytics.InvestmentPeriod{
		{
			AccountID:        "retirement",
			End:              analyticsDate(t, "2026-02-28"),
			Opening:          13000,
			Closing:          14500,
			NetContributions: 1000,
		},
		{
			AccountID:        "brokerage",
			End:              analyticsDate(t, "2026-01-31"),
			Opening:          7000,
			Closing:          6000,
			NetContributions: -1000,
		},
		{
			AccountID:        "retirement",
			End:              analyticsDate(t, "2026-01-31"),
			Opening:          10000,
			Closing:          13000,
			NetContributions: 2000,
		},
	}

	want := []analytics.InvestmentGrowth{
		{AccountID: "brokerage", NetContributions: -1000, MarketChange: 0, Return: 0},
		{AccountID: "retirement", NetContributions: 3000, MarketChange: 1500, Return: 115384},
	}

	got, err := analytics.ContributionsVsGrowth(periods)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("growth=%+v (%v), want %+v", got, err, want)
	}

	periods = []analytics.InvestmentPeriod{
		{AccountID: "brokerage", Opening: -1, Closing: math.MaxInt64},
	}
	if _, err = analytics.ContributionsVsGrowth(periods); !errors.Is(err, domain.ErrInvalidMoney) {
		t.Fatalf("overflow error=%v", err)
	}
}
