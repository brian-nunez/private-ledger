package controller

import (
	"context"
	"fmt"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/analytics"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

const maxContributionCapYear = 9999

// GetCashFlowAnalytics computes cash flow and limitConfig progress from a consistent vault read.
func (c *Controller) GetCashFlowAnalytics(
	ctx context.Context,
	rangeMonths int,
) (analytics.CashFlowReport, error) {
	snap, err := c.ledger.ReadVaultSnapshot(ctx, false)
	if err != nil {
		return analytics.CashFlowReport{}, fmt.Errorf("read cash flow analytics: %w", err)
	}

	report, err := analytics.BuildCashFlow(snap, rangeMonths)
	if err != nil {
		return analytics.CashFlowReport{}, fmt.Errorf("build cash flow analytics: %w", err)
	}

	return report, nil
}

// SaveContributionCap saves an annual limitConfig and notifies observers after commit.
func (c *Controller) SaveContributionCap(
	ctx context.Context,
	limitConfig domain.ContributionCap,
	reason string,
) (domain.AuditEvent, error) {
	if limitConfig.Year < 1 || limitConfig.Year > maxContributionCapYear {
		return domain.AuditEvent{}, fmt.Errorf(
			"cap year %d: %w",
			limitConfig.Year,
			domain.ErrInvalidDate,
		)
	}

	limitConfig.Label = strings.TrimSpace(limitConfig.Label)
	if limitConfig.Label == "" || strings.TrimSpace(limitConfig.AccountID) == "" {
		return domain.AuditEvent{}, fmt.Errorf("cap account or label: %w", domain.ErrEmptyField)
	}

	if limitConfig.AnnualCap < 0 {
		return domain.AuditEvent{}, fmt.Errorf("cap amount is negative: %w", domain.ErrInvalidMoney)
	}

	ev, err := c.capWriter.SaveContributionCap(ctx, limitConfig, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("save contribution cap: %w", err)
	}

	c.notifyAuditEvents(ev)

	return ev, nil
}
