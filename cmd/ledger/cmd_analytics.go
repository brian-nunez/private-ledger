package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/brian-nunez/private-ledger/internal/controller"
)

const (
	flagMonth            = "month"
	analyticsOverview    = "overview"
	analyticsCashFlow    = "cashflow"
	analyticsIncome      = "income"
	analyticsProjections = "projections"
)

type analyticsRequest struct {
	kind   string
	vault  string
	months int
	year   int
	month  int
	years  int
}

func runAnalytics(ctx context.Context, format string, args []string, stdout io.Writer) error {
	req, err := parseAnalyticsRequest(args, time.Now().UTC())
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, req.vault)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	result, summary, err := computeAnalytics(ctx, ctrl, req)
	if err != nil {
		return err
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "analytics", result)
	}

	if _, err = io.WriteString(stdout, summary); err != nil {
		return fmt.Errorf("write analytics summary: %w", err)
	}

	return nil
}

func parseAnalyticsRequest(args []string, now time.Time) (analyticsRequest, error) {
	if len(args) == 0 {
		return analyticsRequest{}, fmt.Errorf("analytics requires a subcommand: %w", errMissingArg)
	}

	flags := map[string]bool{flagVault: true}

	switch args[0] {
	case analyticsOverview, analyticsCashFlow:
		flags["months"] = true
	case analyticsIncome:
		flags[flagYear] = true
	case analyticsProjections:
		flags[flagYear], flags[flagMonth], flags["years"] = true, true, true
	default:
		return analyticsRequest{}, fmt.Errorf("analytics subcommand %q: %w", args[0], errUsage)
	}

	parsed, err := parseCommandArgs(args[1:], flags, nil)
	if err != nil {
		return analyticsRequest{}, err
	}

	vault, err := requireVaultOnly(parsed)
	if err != nil {
		return analyticsRequest{}, err
	}

	return parsedAnalyticsOptions(parsed, args[0], vault, now)
}

func parsedAnalyticsOptions(
	parsed *parsedArgs,
	kind, vault string,
	now time.Time,
) (analyticsRequest, error) {
	req := analyticsRequest{
		kind:   kind,
		vault:  vault,
		months: 0,
		year:   now.Year(),
		month:  int(now.Month()),
		years:  1,
	}

	for _, option := range []struct {
		flag  string
		value *int
	}{
		{flag: "months", value: &req.months},
		{flag: flagYear, value: &req.year},
		{flag: flagMonth, value: &req.month},
		{flag: "years", value: &req.years},
	} {
		if parsed.optionalValue(option.flag) == "" {
			continue
		}

		n, err := parseOptionalIntFlag(parsed, option.flag)
		if err != nil {
			return analyticsRequest{}, err
		}

		*option.value = n
	}

	return req, nil
}

func computeAnalytics(
	ctx context.Context,
	ctrl *controller.Controller,
	req analyticsRequest,
) (any, string, error) {
	switch req.kind {
	case analyticsOverview:
		out, err := ctrl.GetOverviewAnalytics(ctx, req.months)

		return out, fmt.Sprintf(
			"net_worth=%s cash=%s months=%d\n",
			out.Total.Format(),
			out.Cash.Balance.Format(),
			len(out.NetWorthHistory),
		), err
	case analyticsCashFlow:
		out, err := ctrl.GetCashFlowAnalytics(ctx, req.months)

		return out, fmt.Sprintf(
			"months=%d contribution_caps=%d\n",
			len(out.Months),
			len(out.ContributionCapProgress),
		), err
	case analyticsIncome:
		out, err := ctrl.GetIncomeSummary(ctx, req.year)

		return out, fmt.Sprintf(
			"year=%d actual_net=%s estimated_net=%s\n",
			out.Year,
			out.YTDActual.Net.Format(),
			out.EstFullYear.Net.Format(),
		), err
	default:
		out, err := ctrl.ComputeProjections(ctx, req.year, req.month, req.years)

		return out, fmt.Sprintf("projection_years=%d\n", len(out)), err
	}
}
