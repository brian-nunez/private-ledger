package analytics_test

import (
	"errors"
	"math"
	"math/big"
	"strconv"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestProjectionMatchesIndependentRationalCalculation(t *testing.T) {
	t.Parallel()

	accounts := []domain.Account{
		{
			ID:             "large",
			CurrentBalance: 10_000_000_000,
			AnnualRate:     120_000,
			Fee:            5000,
			MonthlyContrib: 10_000,
		},
		{ID: "archived", CurrentBalance: 5000, Archived: true},
		{ID: "negative-rate", CurrentBalance: 60_000, Fee: 1200},
	}
	schedules := []domain.AccountRateSchedule{
		{AccountID: "large", Year: 2026, Month: 2, Rate: 80_000, MonthlyContrib: 0},
	}

	result, err := analytics.ComputeProjections(accounts, schedules, 2026, 2, 50)
	if err != nil || len(result) != 50 {
		t.Fatalf("projected periods=%d, %v", len(result), err)
	}

	last := result[49]
	large := rationalProjection(t, 10_000_000_000, 600, 75_000, 115_000, 10_000)
	negative := rationalProjection(t, 60_000, 600, -1200, -1200, 0)

	if last.EndYear != 2076 || last.EndMonth != 1 || len(last.Accounts) != 2 ||
		last.Accounts[0].Balance != large || last.Accounts[1].Balance != negative || last.Total != large+negative {
		t.Fatalf("last projection=%+v, want balances %d and %d", last, large, negative)
	}
}

func rationalProjection(
	t *testing.T,
	opening, months, firstRate, laterRate, contribution int64,
) domain.Money {
	t.Helper()

	balance := opening

	for month := range months {
		rate, added := laterRate, contribution
		if month == 0 {
			rate, added = firstRate, 0
		}

		change := new(big.Rat).Mul(big.NewRat(balance, 1), big.NewRat(rate, 12_000_000))

		earned, err := strconv.ParseInt(change.FloatString(0), 10, 64)
		if err != nil {
			t.Fatal(err)
		}

		balance += earned + added
	}

	return domain.Money(balance)
}

func TestProjectionsRejectInvalidDatesAndOverflow(t *testing.T) {
	t.Parallel()

	for _, date := range [][3]int{{2026, 1, 0}, {2026, 1, 51}, {2026, 0, 1}, {9999, 12, 2}} {
		if _, err := analytics.ComputeProjections(
			nil,
			nil,
			date[0],
			date[1],
			date[2],
		); !errors.Is(
			err,
			domain.ErrInvalidDate,
		) {
			t.Fatalf("date=%v, error=%v", date, err)
		}
	}

	for _, accounts := range [][]domain.Account{
		{{ID: "large", CurrentBalance: math.MaxInt64, AnnualRate: 100}},
		{{ID: "large", CurrentBalance: math.MaxInt64}, {ID: "extra", CurrentBalance: 1}},
	} {
		if _, err := analytics.ComputeProjections(
			accounts,
			nil,
			2026,
			1,
			1,
		); !errors.Is(
			err,
			domain.ErrInvalidMoney,
		) {
			t.Fatalf("projection overflow error=%v", err)
		}
	}
}
