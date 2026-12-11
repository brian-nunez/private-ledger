package analytics

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

const (
	maxProjectionYears = 50
	maxCalendarYear    = 9999
)

// ProjectedAccount holds one account's ending balance.
type ProjectedAccount struct {
	AccountID string
	Balance   domain.Money
}

// ProjectionYear is a 12-month interval ending in the specified calendar month.
type ProjectionYear struct {
	EndYear  int
	EndMonth int
	Accounts []ProjectedAccount
	Total    domain.Money
}

type scheduleKey struct {
	id    string
	year  int
	month int
}

type projectionState struct {
	account domain.Account
	balance big.Int
}

// ComputeProjections compounds active balances monthly and applies contributions
// after interest. A scheduled month replaces the annualized rate and contribution.
func ComputeProjections(
	accounts []domain.Account,
	schedules []domain.AccountRateSchedule,
	startYear, startMonth, years int,
) ([]ProjectionYear, error) {
	if years < 1 || years > maxProjectionYears || startYear < 1 || startYear > maxCalendarYear ||
		startMonth < 1 || startMonth > monthsPerYear {
		return nil, fmt.Errorf(
			"projection period %d-%02d for %d years: %w",
			startYear,
			startMonth,
			years,
			domain.ErrInvalidDate,
		)
	}

	first := (startYear-1)*monthsPerYear + startMonth - 1
	if first+years*monthsPerYear > maxCalendarYear*monthsPerYear {
		return nil, fmt.Errorf("projection exceeds last supported year: %w", domain.ErrInvalidDate)
	}

	overrides := make(map[scheduleKey]domain.AccountRateSchedule, len(schedules))
	for _, schedule := range schedules {
		overrides[scheduleKey{id: schedule.AccountID, year: schedule.Year, month: schedule.Month}] = schedule
	}

	return projectYears(projectionAccounts(accounts), overrides, first, years)
}

func projectionAccounts(accounts []domain.Account) []projectionState {
	states := make([]projectionState, 0, len(accounts))
	for _, account := range accounts {
		if !account.Archived {
			states = append(
				states,
				projectionState{
					account: account,
					balance: *big.NewInt(int64(account.CurrentBalance)),
				},
			)
		}
	}

	slices.SortFunc(
		states,
		func(a, b projectionState) int { return cmp.Compare(a.account.ID, b.account.ID) },
	)

	return states
}

func projectYears(
	states []projectionState,
	overrides map[scheduleKey]domain.AccountRateSchedule,
	first, years int,
) ([]ProjectionYear, error) {
	out := make([]ProjectionYear, 0, years)
	for offset := range years {
		for month := range monthsPerYear {
			at := first + offset*monthsPerYear + month
			applyProjectionMonth(states, overrides, at/monthsPerYear+1, at%monthsPerYear+1)
		}

		end := first + (offset+1)*monthsPerYear - 1

		row, err := projectionYear(states, end/monthsPerYear+1, end%monthsPerYear+1)
		if err != nil {
			return nil, err
		}

		out = append(out, row)
	}

	return out, nil
}

func applyProjectionMonth(
	states []projectionState,
	overrides map[scheduleKey]domain.AccountRateSchedule,
	year, month int,
) {
	for i := range states {
		state := &states[i]

		rate, contribution := state.account.AnnualRate, state.account.MonthlyContrib
		if schedule, ok := overrides[scheduleKey{id: state.account.ID, year: year, month: month}]; ok {
			rate, contribution = schedule.Rate, schedule.MonthlyContrib
		}

		netRate := new(big.Int).Sub(big.NewInt(int64(rate)), big.NewInt(int64(state.account.Fee)))
		earned := roundedQuotient(
			new(big.Int).Mul(&state.balance, netRate),
			big.NewInt(percentScale*monthsPerYear),
		)
		state.balance.Add(&state.balance, earned)
		state.balance.Add(&state.balance, big.NewInt(int64(contribution)))
	}
}

func projectionYear(states []projectionState, year, month int) (ProjectionYear, error) {
	accounts := make([]ProjectedAccount, 0, len(states))
	total := new(big.Int)

	for _, state := range states {
		if !state.balance.IsInt64() {
			return ProjectionYear{}, fmt.Errorf(
				"projection for account %q exceeds integer range: %w",
				state.account.ID,
				domain.ErrInvalidMoney,
			)
		}

		total.Add(total, &state.balance)
		accounts = append(
			accounts,
			ProjectedAccount{
				AccountID: state.account.ID,
				Balance:   domain.Money(state.balance.Int64()),
			},
		)
	}

	if !total.IsInt64() {
		return ProjectionYear{}, fmt.Errorf(
			"projected portfolio total exceeds integer range: %w",
			domain.ErrInvalidMoney,
		)
	}

	return ProjectionYear{
		EndYear:  year,
		EndMonth: month,
		Accounts: accounts,
		Total:    domain.Money(total.Int64()),
	}, nil
}

func roundedQuotient(num, den *big.Int) *big.Int {
	const halfDivisor = 2

	half := new(big.Int).Quo(den, big.NewInt(halfDivisor))
	abs := new(big.Int).Abs(num)
	abs.Add(abs, half)
	abs.Quo(abs, den)

	if num.Sign() < 0 {
		abs.Neg(abs)
	}

	return abs
}
