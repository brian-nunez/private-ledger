// Package analytics computes financial summaries from canonical ledger values.
package analytics

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// BalanceObservation is an effective-dated account balance or archive transition.
type BalanceObservation struct {
	AccountID     string
	Date          domain.Date
	Group         domain.AccountGroup
	Balance       domain.Money
	Archived      bool
	ArchiveChange bool
}

// NetWorthPoint records balances at the end of a calendar month.
type NetWorthPoint struct {
	Year       int
	Month      int
	Total      domain.Money
	Cash       domain.Money
	Brokerage  domain.Money
	Retirement domain.Money
}

const (
	recentHistoryMonths   = 6
	extendedHistoryMonths = 24
)

// NetWorthHistory carries reported balances forward between observations. The
// window ends in the latest observed month. A zero range includes all history.
func NetWorthHistory(input []BalanceObservation, rangeMonths int) ([]NetWorthPoint, error) {
	switch rangeMonths {
	case 0, recentHistoryMonths, monthsPerYear, extendedHistoryMonths:
	default:
		return nil, fmt.Errorf("invalid history window %d: %w", rangeMonths, domain.ErrInvalidDate)
	}

	ordered, err := orderObservations(input)
	if err != nil {
		return nil, err
	}

	if len(ordered) == 0 {
		return []NetWorthPoint{}, nil
	}

	start := monthNumber(ordered[0].Date)
	end := monthNumber(ordered[len(ordered)-1].Date)

	if rangeMonths > 0 {
		start = max(0, end-rangeMonths+1)
	}

	return buildNetWorthPoints(ordered, start, end)
}

func orderObservations(input []BalanceObservation) ([]BalanceObservation, error) {
	ordered := slices.Clone(input)
	for _, point := range ordered {
		if point.Date.IsZero() {
			return nil, fmt.Errorf(
				"account %q has no observation date: %w",
				point.AccountID,
				domain.ErrInvalidDate,
			)
		}
	}

	slices.SortStableFunc(ordered, func(a, b BalanceObservation) int {
		return cmp.Compare(a.Date.String(), b.Date.String())
	})

	return ordered, nil
}

func buildNetWorthPoints(ordered []BalanceObservation, start, end int) ([]NetWorthPoint, error) {
	latest := make(map[string]BalanceObservation)
	points := make([]NetWorthPoint, 0, end-start+1)

	for offset := range end - start + 1 {
		month := start + offset
		for len(ordered) > 0 && monthNumber(ordered[0].Date) <= month {
			point := ordered[0]
			latest[point.AccountID] = applyObservation(latest[point.AccountID], point)
			ordered = ordered[1:]
		}

		point, err := sumNetWorth(month, latest)
		if err != nil {
			return nil, err
		}

		points = append(points, point)
	}

	return points, nil
}

func applyObservation(previous, point BalanceObservation) BalanceObservation {
	if point.ArchiveChange {
		previous.Archived = point.Archived

		return previous
	}

	point.Archived = point.Archived || previous.Archived

	return point
}

func monthNumber(date domain.Date) int {
	return (date.Year()-1)*monthsPerYear + date.Month() - 1
}

func sumNetWorth(month int, observations map[string]BalanceObservation) (NetWorthPoint, error) {
	groups := make(map[domain.AccountGroup]*big.Int)
	total := new(big.Int)

	for _, obs := range observations {
		if obs.Archived {
			continue
		}

		value := big.NewInt(int64(obs.Balance))
		addCategoryBalance(groups, obs.Group, value)
		total.Add(total, value)
	}

	point := NetWorthPoint{
		Year:       month/monthsPerYear + 1,
		Month:      month%monthsPerYear + 1,
		Total:      0,
		Cash:       0,
		Brokerage:  0,
		Retirement: 0,
	}

	return fillNetWorthBalances(point, total, groups)
}

func fillNetWorthBalances(
	point NetWorthPoint,
	total *big.Int,
	groups map[domain.AccountGroup]*big.Int,
) (NetWorthPoint, error) {
	for _, value := range append([]*big.Int{total}, groups[domain.AccountGroupCash], groups[domain.AccountGroupBrokerage], groups[domain.AccountGroupRetirement]) {
		if value != nil && !value.IsInt64() {
			return NetWorthPoint{}, fmt.Errorf(
				"historical balance exceeds integer range: %w",
				domain.ErrInvalidMoney,
			)
		}
	}

	point.Total = domain.Money(total.Int64())
	point.Cash = netWorthCategory(groups, domain.AccountGroupCash)
	point.Brokerage = netWorthCategory(groups, domain.AccountGroupBrokerage)
	point.Retirement = netWorthCategory(groups, domain.AccountGroupRetirement)

	return point, nil
}

func netWorthCategory(
	groups map[domain.AccountGroup]*big.Int,
	category domain.AccountGroup,
) domain.Money {
	if balance := groups[category]; balance != nil {
		return domain.Money(balance.Int64())
	}

	return 0
}
