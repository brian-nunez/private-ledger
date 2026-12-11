package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const flagYear = "year"

func runAccounts(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	accts, err := ctrl.ListAccounts(ctx)
	if err != nil {
		return fmt.Errorf("list accounts: %w", err)
	}

	if format == formatJSON {
		items := make([]map[string]any, 0, len(accts))
		for _, a := range accts {
			items = append(items, map[string]any{
				"id":              a.ID,
				"institution":     a.Institution,
				"name":            a.Name,
				"mask_last4":      a.MaskLast4,
				"account_group":   string(a.AccountGroup),
				"tax_bucket":      string(a.TaxBucket),
				"rate_type":       string(a.RateType),
				"annual_rate_pct": a.AnnualRate.Format(),
				"current_balance": a.CurrentBalance.Format(),
				"archived":        a.Archived,
			})
		}

		return writeJSONSuccess(stdout, commandAccounts, items)
	}

	const header = "ID\tINSTITUTION\tNAME\tGROUP\tBALANCE\tARCHIVED"

	return writeTable(stdout, commandAccounts, header, accts, func(a domain.Account) string {
		return fmt.Sprintf(
			"%s\t%s\t%s\t%s\t%s\t%t",
			a.ID, a.Institution, a.Name, a.AccountGroup, a.CurrentBalance.Format(), a.Archived,
		)
	})
}

func runPayStubs(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, flagYear: true, flagMonth: true, flagBatch: true},
		nil,
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	year, err := parseOptionalIntFlag(parsed, flagYear)
	if err != nil {
		return err
	}

	month, err := parseOptionalIntFlag(parsed, flagMonth)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	stubs, err := ctrl.ListPayStubs(ctx, ledger.PayStubFilter{
		Year:     year,
		Month:    month,
		StubType: "",
		Status:   "",
		BatchID:  parsed.optionalValue(flagBatch),
	})
	if err != nil {
		return fmt.Errorf("list pay stubs: %w", err)
	}

	return writePayStubs(stdout, format, stubs)
}

func writePayStubs(stdout io.Writer, format string, stubs []domain.PayStub) error {
	if format == formatJSON {
		items := make([]map[string]any, 0, len(stubs))
		for _, s := range stubs {
			items = append(items, map[string]any{
				"id":        s.ID,
				"pay_date":  s.PayDate.String(),
				"source":    s.Source,
				"stub_type": string(s.StubType),
				"status":    string(s.Status),
				"gross":     s.Gross.Format(),
				"net":       s.Net.Format(),
			})
		}

		return writeJSONSuccess(stdout, "pay-stubs", items)
	}

	const header = "ID\tPAY_DATE\tSOURCE\tTYPE\tSTATUS\tGROSS\tNET"

	return writeTable(stdout, "pay-stubs", header, stubs, func(s domain.PayStub) string {
		return fmt.Sprintf(
			"%s\t%s\t%s\t%s\t%s\t%s\t%s",
			s.ID,
			s.PayDate.String(),
			s.Source,
			s.StubType,
			s.Status,
			s.Gross.Format(),
			s.Net.Format(),
		)
	})
}

func runResetOverride(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{
			flagVault:  true,
			"entity":   true,
			"id":       true,
			"field":    true,
			flagReason: true,
		},
		nil,
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	entity, err := parsed.requireValue("entity")
	if err != nil {
		return err
	}

	id, err := parsed.requireValue("id")
	if err != nil {
		return err
	}

	field, err := parsed.requireValue("field")
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	return resetOverride(
		ctx,
		ctrl,
		stdout,
		format,
		entity,
		id,
		field,
		parsed.optionalValue(flagReason),
	)
}

func resetOverride(
	ctx context.Context,
	ctrl *controller.Controller,
	stdout io.Writer,
	format, entity, id, field, reason string,
) error {
	var ev domain.AuditEvent

	var err error

	switch entity {
	case "transaction":
		ev, err = ctrl.ResetTransactionOverride(ctx, id, field, reason)
	case "pay_stub":
		ev, err = ctrl.ResetPayStubOverride(ctx, id, field, reason)
	default:
		return fmt.Errorf(
			"unsupported --entity %q (expected transaction or pay_stub): %w",
			entity,
			errUsage,
		)
	}

	if err != nil {
		return fmt.Errorf("reset override: %w", err)
	}

	return writeResetOverride(stdout, format, entity, id, field, ev)
}

func writeResetOverride(
	stdout io.Writer,
	format, entity, id, field string,
	ev domain.AuditEvent,
) error {
	if format == formatJSON {
		return writeJSONSuccess(stdout, "reset-override", auditToCLIJSON(ev))
	}

	if _, err := fmt.Fprintf(
		stdout,
		"reset override entity=%s id=%s field=%s audit=%s\n",
		entity,
		id,
		field,
		ev.ID,
	); err != nil {
		return fmt.Errorf("write reset-override output: %w", err)
	}

	return nil
}

func runRules(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true},
		map[string]bool{"apply": true},
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	if parsed.flagBool("apply") {
		return applyRules(ctx, ctrl, stdout, format)
	}

	rules, err := ctrl.ListCategorizationRules(ctx)
	if err != nil {
		return fmt.Errorf("list rules: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "rules", rules)
	}

	const header = "ID\tPRIORITY\tMODE\tPATTERN\tENABLED"

	return writeTable(stdout, "rules", header, rules, func(r domain.CategorizationRule) string {
		return fmt.Sprintf(
			"%s\t%d\t%s\t%s\t%t",
			r.ID,
			r.Priority,
			r.MatchMode,
			r.Pattern,
			r.Enabled,
		)
	})
}

func applyRules(
	ctx context.Context,
	ctrl *controller.Controller,
	stdout io.Writer,
	format string,
) error {
	res, applyErr := ctrl.ApplyRules(ctx)
	if applyErr != nil {
		return fmt.Errorf("apply rules: %w", applyErr)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "rules", map[string]any{
			"updated_count": res.UpdatedCount,
			"events_count":  len(res.Events),
		})
	}

	if _, err := fmt.Fprintf(
		stdout,
		"applied rules updated=%d events=%d\n",
		res.UpdatedCount,
		len(res.Events),
	); err != nil {
		return fmt.Errorf("write rules apply output: %w", err)
	}

	return nil
}

func runTaxonomy(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	flowTypes, err := ctrl.ListFlowTypes(ctx)
	if err != nil {
		return fmt.Errorf("list flow types: %w", err)
	}

	buckets, err := ctrl.ListBuckets(ctx)
	if err != nil {
		return fmt.Errorf("list buckets: %w", err)
	}

	groups, err := ctrl.ListMerchantGroups(ctx)
	if err != nil {
		return fmt.Errorf("list merchant groups: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "taxonomy", map[string]any{
			"flow_types":      flowTypes,
			"buckets":         buckets,
			"merchant_groups": groups,
		})
	}

	if _, err = fmt.Fprintf(
		stdout,
		"flow_types=%d buckets=%d merchant_groups=%d\n",
		len(flowTypes),
		len(buckets),
		len(groups),
	); err != nil {
		return fmt.Errorf("write taxonomy output: %w", err)
	}

	return nil
}

func runIncome(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, flagYear: true},
		map[string]bool{"apply-baseline": true},
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	yearStr, err := parsed.requireValue(flagYear)
	if err != nil {
		return err
	}

	year, err := strconv.Atoi(yearStr)
	if err != nil {
		return fmt.Errorf("--year %q: %w: %w", yearStr, errUsage, err)
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	if parsed.flagBool("apply-baseline") {
		return applyIncomeBaseline(ctx, ctrl, stdout, format, year)
	}

	periods, err := ctrl.ListMonthlyIncomePeriods(ctx, year)
	if err != nil {
		return fmt.Errorf("list monthly income periods: %w", err)
	}

	return writeIncomePeriods(stdout, format, periods)
}

func writeIncomePeriods(
	stdout io.Writer,
	format string,
	periods []domain.MonthlyIncomePeriod,
) error {
	if format == formatJSON {
		items := make([]map[string]any, 0, len(periods))
		for _, p := range periods {
			items = append(items, map[string]any{
				flagYear:  p.Year,
				flagMonth: p.Month,
				"status":  string(p.Status),
				"pay":     p.Pay.Format(),
				"bonus":   p.Bonus.Format(),
				"ss":      p.SS.Format(),
			})
		}

		return writeJSONSuccess(stdout, "income", items)
	}

	const header = "YEAR\tMONTH\tSTATUS\tPAY\tBONUS\tSS"

	return writeTable(stdout, "income", header, periods, func(p domain.MonthlyIncomePeriod) string {
		return fmt.Sprintf(
			"%d\t%02d\t%s\t%s\t%s\t%s",
			p.Year,
			p.Month,
			p.Status,
			p.Pay.Format(),
			p.Bonus.Format(),
			p.SS.Format(),
		)
	})
}

func applyIncomeBaseline(
	ctx context.Context,
	ctrl *controller.Controller,
	stdout io.Writer,
	format string,
	year int,
) error {
	events, applyErr := ctrl.ApplyBaselineToProjectedMonths(ctx, year, "cli apply-baseline")
	if applyErr != nil {
		return fmt.Errorf("apply income baseline: %w", applyErr)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "income", map[string]any{
			flagYear:         year,
			"months_updated": len(events),
		})
	}

	if _, err := fmt.Fprintf(
		stdout,
		"applied baseline year=%d months_updated=%d\n",
		year,
		len(events),
	); err != nil {
		return fmt.Errorf("write income apply output: %w", err)
	}

	return nil
}

func runAudit(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, "entity-type": true, "entity-id": true},
		nil,
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	events, err := ctrl.ListAuditEvents(
		ctx,
		parsed.optionalValue("entity-type"),
		parsed.optionalValue("entity-id"),
	)
	if err != nil {
		return fmt.Errorf("list audit events: %w", err)
	}

	if format == formatJSON {
		items := make([]cliAuditJSON, 0, len(events))
		for _, ev := range events {
			items = append(items, auditToCLIJSON(ev))
		}

		return writeJSONSuccess(stdout, commandAudit, items)
	}

	const header = "ID\tENTITY\tENTITY_ID\tFIELD\tSOURCE\tCREATED_AT"

	return writeTable(stdout, commandAudit, header, events, func(ev domain.AuditEvent) string {
		return fmt.Sprintf(
			"%s\t%s\t%s\t%s\t%s\t%s",
			ev.ID,
			ev.EntityType,
			ev.EntityID,
			ev.FieldName,
			ev.Source,
			ev.CreatedAt,
		)
	})
}

func parseOptionalIntFlag(parsed *parsedArgs, name string) (int, error) {
	raw := strings.TrimSpace(parsed.optionalValue(name))
	if raw == "" {
		return 0, nil
	}

	val, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("--%s %q: %w: %w", name, raw, errUsage, err)
	}

	return val, nil
}
