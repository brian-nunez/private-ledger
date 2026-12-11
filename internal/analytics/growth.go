package analytics

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// InvestmentPeriod records balances and net external contributions for a closed statement.
type InvestmentPeriod struct {
	AccountID        string
	End              domain.Date
	Opening          domain.Money
	Closing          domain.Money
	NetContributions domain.Money
}

// InvestmentGrowth separates contributions and market change. Return expresses
// market change as a share of the starting balance plus net contributions.
type InvestmentGrowth struct {
	AccountID        string
	NetContributions domain.Money
	MarketChange     domain.Money
	Return           domain.MicroPct
}

type growthTotal struct {
	opening       domain.Money
	contributions big.Int
	marketChange  big.Int
}

// ContributionsVsGrowth aggregates statement periods in chronological order.
func ContributionsVsGrowth(periods []InvestmentPeriod) ([]InvestmentGrowth, error) {
	ordered := slices.Clone(periods)
	slices.SortStableFunc(ordered, func(a, b InvestmentPeriod) int {
		return cmp.Compare(a.End.String(), b.End.String())
	})

	totals := make(map[string]*growthTotal)
	for _, period := range ordered {
		total, exists := totals[period.AccountID]
		if !exists {
			total = &growthTotal{
				opening:       period.Opening,
				contributions: big.Int{},
				marketChange:  big.Int{},
			}
			totals[period.AccountID] = total
		}

		addInvestmentPeriod(total, period)
	}

	return investmentGrowthRows(totals)
}

func addInvestmentPeriod(total *growthTotal, period InvestmentPeriod) {
	amount := big.NewInt(int64(period.NetContributions))
	change := new(big.Int).Sub(big.NewInt(int64(period.Closing)), big.NewInt(int64(period.Opening)))
	change.Sub(change, amount)
	total.marketChange.Add(&total.marketChange, change)
	total.contributions.Add(&total.contributions, amount)
}

func investmentGrowthRows(totals map[string]*growthTotal) ([]InvestmentGrowth, error) {
	rows := make([]InvestmentGrowth, 0, len(totals))
	for id, total := range totals {
		capital := new(big.Int).Add(big.NewInt(int64(total.opening)), &total.contributions)

		percent := scaledRatio(&total.marketChange, capital, percentScale)
		if !total.contributions.IsInt64() || !total.marketChange.IsInt64() || !percent.IsInt64() {
			return nil, fmt.Errorf(
				"investment growth for %q exceeds integer range: %w",
				id,
				domain.ErrInvalidMoney,
			)
		}

		rows = append(rows, InvestmentGrowth{
			AccountID:        id,
			NetContributions: domain.Money(total.contributions.Int64()),
			MarketChange:     domain.Money(total.marketChange.Int64()),
			Return:           domain.MicroPct(percent.Int64()),
		})
	}

	slices.SortFunc(rows, func(a, b InvestmentGrowth) int {
		return cmp.Compare(a.AccountID, b.AccountID)
	})

	return rows, nil
}
