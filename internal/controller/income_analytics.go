package controller

import (
	"context"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

// GetIncomeSummary reports actual and projected income from the same vault snapshot.
func (c *Controller) GetIncomeSummary(
	ctx context.Context,
	year int,
) (analytics.IncomeSummary, error) {
	snapshot, err := c.ledger.ReadVaultSnapshot(ctx, false)
	if err != nil {
		return analytics.IncomeSummary{}, fmt.Errorf("read income analytics: %w", err)
	}

	var baseline domain.IncomeBaseline

	for _, candidate := range snapshot.IncomeBaselines {
		if candidate.Year == year {
			baseline = candidate

			break
		}
	}

	out, err := analytics.SummarizeIncome(year, snapshot.MonthlyIncomePeriods, baseline)
	if err != nil {
		return analytics.IncomeSummary{}, fmt.Errorf("summarize income: %w", err)
	}

	return out, nil
}

// ComputeProjections compounds account balances using the vault's rate schedules.
func (c *Controller) ComputeProjections(
	ctx context.Context,
	startYear, startMonth, years int,
) ([]analytics.ProjectionYear, error) {
	snapshot, err := c.ledger.ReadVaultSnapshot(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("read account projections: %w", err)
	}

	out, err := analytics.ComputeProjections(
		snapshot.Accounts,
		snapshot.AccountRateSchedules,
		startYear,
		startMonth,
		years,
	)
	if err != nil {
		return nil, fmt.Errorf("compute account projections: %w", err)
	}

	return out, nil
}
