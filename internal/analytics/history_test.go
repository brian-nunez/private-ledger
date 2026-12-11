package analytics_test

import (
	"errors"
	"math"
	"slices"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestNetWorthHistoryCarriesBalancesUntilArchive(t *testing.T) {
	t.Parallel()

	input := []analytics.BalanceObservation{
		{
			AccountID: "cash",
			Date:      analyticsDate(t, "2026-03-01"),
			Group:     domain.AccountGroupCash,
			Balance:   250,
			Archived:  true,
		},
		{
			AccountID: "investment",
			Date:      analyticsDate(t, "2026-01-31"),
			Group:     domain.AccountGroupBrokerage,
			Balance:   600,
		},
		{
			AccountID: "cash",
			Date:      analyticsDate(t, "2026-01-10"),
			Group:     domain.AccountGroupCash,
			Balance:   250,
		},
		{
			AccountID: "investment",
			Date:      analyticsDate(t, "2026-04-15"),
			Group:     domain.AccountGroupBrokerage,
			Balance:   725,
		},
	}

	want := []analytics.NetWorthPoint{
		{Year: 2026, Month: 1, Total: 850, Cash: 250, Brokerage: 600, Retirement: 0},
		{Year: 2026, Month: 2, Total: 850, Cash: 250, Brokerage: 600, Retirement: 0},
		{Year: 2026, Month: 3, Total: 600, Cash: 0, Brokerage: 600, Retirement: 0},
		{Year: 2026, Month: 4, Total: 725, Cash: 0, Brokerage: 725, Retirement: 0},
	}

	got, err := analytics.NetWorthHistory(input, 0)
	if err != nil || !slices.Equal(got, want) {
		t.Fatalf("history=%+v (%v), want %+v", got, err, want)
	}

	window, err := analytics.NetWorthHistory(input, 6)
	if err != nil || len(window) != 6 || !slices.Equal(window[2:], want) {
		t.Fatalf("six-month history=%+v (%v)", window, err)
	}
}

func analyticsDate(t *testing.T, raw string) domain.Date {
	t.Helper()

	date, err := domain.ParseDate(raw)
	if err != nil {
		t.Fatal(err)
	}

	return date
}

func TestNetWorthHistoryRejectsInvalidInput(t *testing.T) {
	t.Parallel()

	if _, err := analytics.NetWorthHistory(nil, 5); !errors.Is(err, domain.ErrInvalidDate) {
		t.Fatalf("invalid range returned %v", err)
	}

	if _, err := analytics.NetWorthHistory(
		[]analytics.BalanceObservation{{AccountID: "cash"}},
		0,
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("missing date returned %v", err)
	}

	empty, err := analytics.NetWorthHistory(nil, 12)
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty history=%+v, %v", empty, err)
	}

	date := analyticsDate(t, "2026-01-01")

	observations := []analytics.BalanceObservation{
		{AccountID: "a", Date: date, Group: domain.AccountGroupCash, Balance: math.MaxInt64},
		{AccountID: "b", Date: date, Group: domain.AccountGroupCash, Balance: 1},
	}
	if _, err = analytics.NetWorthHistory(
		observations,
		0,
	); !errors.Is(
		err,
		domain.ErrInvalidMoney,
	) {
		t.Fatalf("overflow returned %v", err)
	}
}

func TestNetWorthCarriesArchiveStatusUntilUnarchived(t *testing.T) {
	t.Parallel()

	observations := []analytics.BalanceObservation{
		{
			Date:      analyticsDate(t, "2026-01-10"),
			AccountID: "cash",
			Group:     domain.AccountGroupCash,
			Balance:   250,
		},
		{
			Date:          analyticsDate(t, "2026-02-01"),
			AccountID:     "cash",
			ArchiveChange: true,
			Archived:      true,
		},
		{
			Date:      analyticsDate(t, "2026-03-01"),
			AccountID: "cash",
			Group:     domain.AccountGroupCash,
			Balance:   375,
		},
		{
			Date:          analyticsDate(t, "2026-04-01"),
			AccountID:     "cash",
			ArchiveChange: true,
			Archived:      false,
		},
	}

	points, err := analytics.NetWorthHistory(observations, 0)
	if err != nil || len(points) != 4 || points[0].Cash != 250 || points[1].Cash != 0 ||
		points[2].Cash != 0 ||
		points[3].Cash != 375 {
		t.Fatalf("history=%+v (%v)", points, err)
	}
}
