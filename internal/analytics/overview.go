package analytics

import (
	"fmt"
	"math/big"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const spendingWindowMonths = 3

// Overview contains the calculations for the portfolio overview.
type Overview struct {
	Portfolio

	NetWorthHistory       []NetWorthPoint
	ContributionsVsGrowth []InvestmentGrowth
}

// BuildOverview computes the overview from one consistent ledger read.
func BuildOverview(
	snap ledger.VaultSnapshot,
	observations []BalanceObservation,
	rangeMonths int,
) (Overview, error) {
	behaviors := make(map[string]domain.FlowBehavior, len(snap.FlowTypes))
	for _, flow := range snap.FlowTypes {
		behaviors[flow.ID] = flow.Behavior
	}

	spending, err := averageSpending(snap.Transactions, behaviors)
	if err != nil {
		return Overview{}, err
	}

	portfolio, err := portfolioForSpending(snap.Accounts, spending)
	if err != nil {
		return Overview{}, err
	}

	history, err := NetWorthHistory(observations, rangeMonths)
	if err != nil {
		return Overview{}, err
	}

	periods, err := investmentPeriods(snap, behaviors)
	if err != nil {
		return Overview{}, err
	}

	growth, err := ContributionsVsGrowth(periods)
	if err != nil {
		return Overview{}, err
	}

	return Overview{
		Portfolio:             portfolio,
		NetWorthHistory:       history,
		ContributionsVsGrowth: growth,
	}, nil
}

func averageSpending(
	transactions []domain.Transaction,
	behavior map[string]domain.FlowBehavior,
) (*big.Rat, error) {
	var latest domain.Date
	for _, tx := range transactions {
		if tx.PostedDate.After(latest) {
			latest = tx.PostedDate
		}
	}

	start := monthNumber(latest) - spendingWindowMonths + 1
	total := new(big.Int)

	for _, tx := range transactions {
		if behavior[tx.FlowTypeID] == domain.FlowBehaviorSpending &&
			monthNumber(tx.PostedDate) >= start {
			total.Sub(total, big.NewInt(int64(tx.Amount)))
		}
	}

	average := new(big.Rat).SetFrac(total, big.NewInt(spendingWindowMonths))

	if !new(big.Int).Quo(average.Num(), average.Denom()).IsInt64() {
		return nil, fmt.Errorf("monthly spending exceeds integer range: %w", domain.ErrInvalidMoney)
	}

	return average, nil
}

func investmentPeriods(
	snap ledger.VaultSnapshot,
	behavior map[string]domain.FlowBehavior,
) ([]InvestmentPeriod, error) {
	groups := make(map[string]domain.AccountGroup, len(snap.Accounts))
	for _, account := range snap.Accounts {
		groups[account.ID] = account.AccountGroup
	}

	contributions := make(map[string]*big.Int)

	for _, tx := range snap.Transactions {
		if behavior[tx.FlowTypeID] == domain.FlowBehaviorInvested {
			addCategoryBalance(contributions, tx.StatementID, big.NewInt(int64(tx.Amount)))
		}
	}

	periods := make([]InvestmentPeriod, 0, len(snap.Statements))
	for _, stmt := range snap.Statements {
		group := groups[stmt.AccountID]
		if (group != domain.AccountGroupBrokerage && group != domain.AccountGroupRetirement) ||
			stmt.OpeningBalance == nil || stmt.ClosingBalance == nil {
			continue
		}

		period, err := investmentPeriod(stmt, contributions[stmt.ID])
		if err != nil {
			return nil, err
		}

		periods = append(periods, period)
	}

	return periods, nil
}

func investmentPeriod(stmt domain.Statement, contribution *big.Int) (InvestmentPeriod, error) {
	var cents domain.Money

	if contribution != nil {
		if !contribution.IsInt64() {
			return InvestmentPeriod{}, fmt.Errorf(
				"statement %q contributions exceed integer range: %w",
				stmt.ID,
				domain.ErrInvalidMoney,
			)
		}

		cents = domain.Money(contribution.Int64())
	}

	return InvestmentPeriod{
		AccountID: stmt.AccountID, End: stmt.PeriodEnd, Opening: *stmt.OpeningBalance,
		Closing: *stmt.ClosingBalance, NetContributions: cents,
	}, nil
}
