package analytics

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

const (
	percentScale   = 1_000_000
	monthsPerYear  = 12
	tenthsPerMonth = 10
)

// BalanceShare reports the exact balance and its share of the active portfolio.
type BalanceShare[K ~string] struct {
	Category K
	Balance  domain.Money
	Share    domain.MicroPct
}

// CashYield reports current cash, weighted APY, and estimated monthly interest.
type CashYield struct {
	Balance         domain.Money
	WeightedAPY     domain.MicroPct
	MonthlyInterest domain.Money
	RunwayTenths    int64
}

// Portfolio summarizes the active ledger balances.
type Portfolio struct {
	Total      domain.Money
	AssetMix   []BalanceShare[domain.AccountGroup]
	TaxBuckets []BalanceShare[domain.TaxBucket]
	Cash       CashYield
}

// CurrentPortfolio summarizes active accounts using the observed average monthly
// spending in cents. Runway is zero when spending or cash is nonpositive.
func CurrentPortfolio(
	accounts []domain.Account,
	averageMonthlySpending domain.Money,
) (Portfolio, error) {
	return portfolioForSpending(accounts, big.NewRat(int64(averageMonthlySpending), 1))
}

func portfolioForSpending(
	accounts []domain.Account,
	averageMonthlySpending *big.Rat,
) (Portfolio, error) {
	groups := make(map[domain.AccountGroup]*big.Int)
	buckets := make(map[domain.TaxBucket]*big.Int)
	total, cash, weightedAPY := new(big.Int), new(big.Int), new(big.Int)

	for _, account := range accounts {
		if account.Archived {
			continue
		}

		balance := big.NewInt(int64(account.CurrentBalance))
		addCategoryBalance(groups, account.AccountGroup, balance)
		addCategoryBalance(buckets, account.TaxBucket, balance)
		total.Add(total, balance)

		if account.AccountGroup == domain.AccountGroupCash {
			cash.Add(cash, balance)
			weightedAPY.Add(
				weightedAPY,
				new(big.Int).Mul(balance, big.NewInt(int64(account.AnnualRate))),
			)
		}
	}

	return portfolioFromTotals(groups, buckets, total, cash, weightedAPY, averageMonthlySpending)
}

func portfolioFromTotals(
	groups map[domain.AccountGroup]*big.Int, buckets map[domain.TaxBucket]*big.Int,
	total, cash, weightedAPY *big.Int, averageMonthlySpending *big.Rat,
) (Portfolio, error) {
	if !total.IsInt64() || !cash.IsInt64() {
		return Portfolio{}, fmt.Errorf(
			"portfolio balance exceeds integer range: %w",
			domain.ErrInvalidMoney,
		)
	}

	assets, err := balanceShares(groups, total)
	if err != nil {
		return Portfolio{}, err
	}

	tax, err := balanceShares(buckets, total)
	if err != nil {
		return Portfolio{}, err
	}

	yield, err := summarizeCash(cash, weightedAPY, averageMonthlySpending)
	if err != nil {
		return Portfolio{}, err
	}

	return Portfolio{
		Total:      domain.Money(total.Int64()),
		AssetMix:   assets,
		TaxBuckets: tax,
		Cash:       yield,
	}, nil
}

func addCategoryBalance[K comparable](totals map[K]*big.Int, key K, balance *big.Int) {
	if totals[key] == nil {
		totals[key] = new(big.Int)
	}

	totals[key].Add(totals[key], balance)
}

func balanceShares[K ~string](totals map[K]*big.Int, total *big.Int) ([]BalanceShare[K], error) {
	rows := make([]BalanceShare[K], 0, len(totals))

	for key, balance := range totals {
		share := scaledRatio(balance, total, percentScale)
		if !balance.IsInt64() || !share.IsInt64() {
			return nil, fmt.Errorf(
				"category %q exceeds integer range: %w",
				key,
				domain.ErrInvalidMoney,
			)
		}

		rows = append(rows, BalanceShare[K]{
			Category: key,
			Balance:  domain.Money(balance.Int64()),
			Share:    domain.MicroPct(share.Int64()),
		})
	}

	slices.SortFunc(rows, func(a, b BalanceShare[K]) int {
		return cmp.Compare(a.Category, b.Category)
	})

	return rows, nil
}

func summarizeCash(cash, weightedAPY *big.Int, spending *big.Rat) (CashYield, error) {
	apy := scaledRatio(weightedAPY, cash, 1)
	interest := scaledRatio(weightedAPY, big.NewInt(monthsPerYear*percentScale), 1)
	runway := new(big.Int)

	if cash.Sign() > 0 && spending.Sign() > 0 {
		runway = scaledRatio(
			new(big.Int).Mul(cash, spending.Denom()),
			spending.Num(),
			tenthsPerMonth,
		)
	}

	if !apy.IsInt64() || !interest.IsInt64() || !runway.IsInt64() {
		return CashYield{}, fmt.Errorf(
			"cash yield exceeds integer range: %w",
			domain.ErrInvalidMoney,
		)
	}

	return CashYield{
		Balance: domain.Money(cash.Int64()), WeightedAPY: domain.MicroPct(apy.Int64()),
		MonthlyInterest: domain.Money(interest.Int64()), RunwayTenths: runway.Int64(),
	}, nil
}

func scaledRatio(numerator, denominator *big.Int, scale int64) *big.Int {
	if denominator.Sign() == 0 {
		return new(big.Int)
	}

	return new(big.Int).Quo(new(big.Int).Mul(numerator, big.NewInt(scale)), denominator)
}
