package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const (
	entityTypeIncomeBaseline = "income_baseline"
	entityTypeMonthlyIncome  = "monthly_income_period"
	monthsInYear             = 12
)

// GetIncomeBaseline returns the annual IncomeBaseline for year if present.
func (r *Repository) GetIncomeBaseline(
	ctx context.Context,
	year int,
) (domain.IncomeBaseline, bool, error) {
	db, err := r.db()
	if err != nil {
		return domain.IncomeBaseline{}, false, err
	}

	return getIncomeBaselineQuery(ctx, db, year)
}

func getIncomeBaselineQuery(
	ctx context.Context,
	q rowQuerier,
	year int,
) (domain.IncomeBaseline, bool, error) {
	const query = `
SELECT year, base_salary_cents, annual_bonus_cents, bonus_month, paychecks_per_year,
       fed_rate_micro_pct, state_rate_micro_pct, ss_rate_micro_pct,
       ss_wage_cap_cents, med_rate_micro_pct, pre_tax_annual_cents
FROM income_baselines
WHERE year = ?`

	b, err := scanIncomeBaseline(q.QueryRowContext(ctx, query, year))
	if errors.Is(err, sql.ErrNoRows) {
		var zero domain.IncomeBaseline

		return zero, false, nil
	}

	if err != nil {
		return domain.IncomeBaseline{}, false, fmt.Errorf("query income baseline %d: %w", year, err)
	}

	return b, true, nil
}

func scanIncomeBaseline(s rowScanner) (domain.IncomeBaseline, error) {
	var b domain.IncomeBaseline

	if err := s.Scan(
		&b.Year,
		&b.BaseSalary,
		&b.AnnualBonus,
		&b.BonusMonth,
		&b.PaychecksPerYear,
		&b.FedRate,
		&b.StateRate,
		&b.SSRate,
		&b.SSWageCap,
		&b.MedRate,
		&b.PreTaxAnnual,
	); err != nil {
		return domain.IncomeBaseline{}, fmt.Errorf("scan income baseline: %w", err)
	}

	return b, nil
}

// YTDActualPayStubGross returns the sum of gross_cents across actual earned
// (non-passive) pay stubs in year for OASDI wage-cap verification.
func (r *Repository) YTDActualPayStubGross(
	ctx context.Context,
	year int,
) (domain.Money, error) {
	db, err := r.db()
	if err != nil {
		return 0, err
	}

	const query = `
SELECT COALESCE(SUM(gross_cents), 0)
FROM pay_stubs
WHERE substr(pay_date, 1, 4) = ? AND status = 'actual' AND stub_type != 'passive'`

	var total domain.Money
	if scanErr := db.QueryRowContext(ctx, query, fmt.Sprintf("%04d", year)).
		Scan(&total); scanErr != nil {
		return 0, fmt.Errorf("sum ytd pay stub gross %d: %w", year, scanErr)
	}

	return total, nil
}

// UpsertIncomeBaseline validates and persists an annual IncomeBaseline and
// records a manual audit event.
func (r *Repository) UpsertIncomeBaseline(
	ctx context.Context,
	baseline domain.IncomeBaseline,
	reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateIncomeBaseline(baseline); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate income baseline: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(ctx, "upsert income baseline", func(ctx context.Context, tx *sql.Tx) error {
		ev, txErr := r.upsertIncomeBaselineTx(ctx, tx, baseline, reason)
		event = ev

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) upsertIncomeBaselineTx(
	ctx context.Context,
	tx *sql.Tx,
	b domain.IncomeBaseline,
	reason string,
) (domain.AuditEvent, error) {
	oldBaseline, existed, err := getIncomeBaselineQuery(ctx, tx, b.Year)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	const stmt = `
INSERT INTO income_baselines (
    year, base_salary_cents, annual_bonus_cents, bonus_month, paychecks_per_year,
    fed_rate_micro_pct, state_rate_micro_pct, ss_rate_micro_pct,
    ss_wage_cap_cents, med_rate_micro_pct, pre_tax_annual_cents
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(year) DO UPDATE SET
    base_salary_cents = excluded.base_salary_cents,
    annual_bonus_cents = excluded.annual_bonus_cents,
    bonus_month = excluded.bonus_month,
    paychecks_per_year = excluded.paychecks_per_year,
    fed_rate_micro_pct = excluded.fed_rate_micro_pct,
    state_rate_micro_pct = excluded.state_rate_micro_pct,
    ss_rate_micro_pct = excluded.ss_rate_micro_pct,
    ss_wage_cap_cents = excluded.ss_wage_cap_cents,
    med_rate_micro_pct = excluded.med_rate_micro_pct,
    pre_tax_annual_cents = excluded.pre_tax_annual_cents`

	if _, execErr := tx.ExecContext(
		ctx, stmt,
		b.Year, b.BaseSalary, b.AnnualBonus, b.BonusMonth, b.PaychecksPerYear,
		b.FedRate, b.StateRate, b.SSRate, b.SSWageCap, b.MedRate, b.PreTaxAnnual,
	); execErr != nil {
		return domain.AuditEvent{}, fmt.Errorf("upsert income baseline %d: %w", b.Year, execErr)
	}

	oldVal := ""
	if existed {
		oldVal = formatBaselineSummary(oldBaseline)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityTypeIncomeBaseline,
		EntityID:   strconv.Itoa(b.Year),
		FieldName:  "baseline",
		OldValue:   oldVal,
		NewValue:   formatBaselineSummary(b),
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

func formatBaselineSummary(b domain.IncomeBaseline) string {
	return fmt.Sprintf(
		"base=%d,bonus=%d@m%d,pp=%d,fed=%d,state=%d,ss=%d/%d,med=%d,pretax=%d",
		b.BaseSalary, b.AnnualBonus, b.BonusMonth, b.PaychecksPerYear,
		b.FedRate, b.StateRate, b.SSRate, b.SSWageCap, b.MedRate, b.PreTaxAnnual,
	)
}

// ListMonthlyIncomePeriods returns all monthly income periods for year ordered by month ASC.
func (r *Repository) ListMonthlyIncomePeriods(
	ctx context.Context,
	year int,
) ([]domain.MonthlyIncomePeriod, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `
SELECT year, month, status, paychecks_count, pay_cents, bonus_cents, passive_cents,
       pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, overridden_fields_json
FROM monthly_income_periods
WHERE year = ?
ORDER BY month ASC`

	return readRows(ctx, db, "monthly income periods", query, scanMonthlyIncomePeriod, year)
}

func getMonthlyIncomePeriodQuery(
	ctx context.Context,
	q rowQuerier,
	year, month int,
) (domain.MonthlyIncomePeriod, bool, error) {
	const query = `
SELECT year, month, status, paychecks_count, pay_cents, bonus_cents, passive_cents,
       pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, overridden_fields_json
FROM monthly_income_periods
WHERE year = ? AND month = ?`

	p, err := scanMonthlyIncomePeriod(q.QueryRowContext(ctx, query, year, month))
	if errors.Is(err, sql.ErrNoRows) {
		var zero domain.MonthlyIncomePeriod

		return zero, false, nil
	}

	if err != nil {
		return domain.MonthlyIncomePeriod{}, false, fmt.Errorf(
			"query monthly income period %04d-%02d: %w",
			year,
			month,
			err,
		)
	}

	return p, true, nil
}

func scanMonthlyIncomePeriod(s rowScanner) (domain.MonthlyIncomePeriod, error) {
	var (
		p            domain.MonthlyIncomePeriod
		statusStr    string
		overrideJSON string
	)

	if err := s.Scan(
		&p.Year,
		&p.Month,
		&statusStr,
		&p.PaychecksCount,
		&p.Pay,
		&p.Bonus,
		&p.Passive,
		&p.PreTax,
		&p.Fed,
		&p.State,
		&p.SS,
		&p.Med,
		&overrideJSON,
	); err != nil {
		return domain.MonthlyIncomePeriod{}, fmt.Errorf("scan monthly income period: %w", err)
	}

	overrides, err := decodeOverriddenFields(overrideJSON)
	if err != nil {
		return domain.MonthlyIncomePeriod{}, err
	}

	p.Status = domain.IncomePeriodStatus(statusStr)
	p.OverriddenFields = overrides

	return p, nil
}

// SetMonthlyIncomeStatus transitions a monthly_income_periods row between
// Projected and Actual states using the MonthlyIncomeMachine state machine.
func (r *Repository) SetMonthlyIncomeStatus(
	ctx context.Context,
	year, month int,
	status domain.IncomePeriodStatus,
	reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate monthly income period: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(ctx, "set monthly income status", func(ctx context.Context, tx *sql.Tx) error {
		ev, txErr := r.setMonthlyIncomeStatusTx(ctx, tx, year, month, status, reason)
		event = ev

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) setMonthlyIncomeStatusTx(
	ctx context.Context,
	tx *sql.Tx,
	year, month int,
	target domain.IncomePeriodStatus,
	reason string,
) (domain.AuditEvent, error) {
	existing, found, err := getMonthlyIncomePeriodQuery(ctx, tx, year, month)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	if !found {
		return domain.AuditEvent{}, fmt.Errorf(
			"monthly income period %04d-%02d: %w",
			year,
			month,
			domain.ErrNotFound,
		)
	}

	machine, err := ledger.NewMonthlyIncomeMachine(existing)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("init monthly income state: %w", err)
	}

	if trErr := machine.TransitionTo(target); trErr != nil {
		return domain.AuditEvent{}, fmt.Errorf("transition monthly income status: %w", trErr)
	}

	const stmt = `UPDATE monthly_income_periods SET status = ? WHERE year = ? AND month = ?`
	if _, execErr := tx.ExecContext(ctx, stmt, string(target), year, month); execErr != nil {
		return domain.AuditEvent{}, fmt.Errorf(
			"update monthly income status %04d-%02d: %w",
			year,
			month,
			execErr,
		)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityTypeMonthlyIncome,
		EntityID:   formatMonthlyIncomeID(year, month),
		FieldName:  "status",
		OldValue:   string(existing.Status),
		NewValue:   string(target),
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

// EditMonthlyIncomeField updates a single editable field on a monthly income
// period, pins it in overridden_fields_json, and records a manual audit event.
func (r *Repository) EditMonthlyIncomeField(
	ctx context.Context,
	year, month int,
	field, newValue, reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate monthly income period: %w", err)
	}

	if err := ledger.ValidateIncomePeriodEditableField(field); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate monthly income field: %w", err)
	}

	parsed, err := parseNonNegativeInt64(field, newValue)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	var event domain.AuditEvent

	err = r.withTx(ctx, "edit monthly income field", func(ctx context.Context, tx *sql.Tx) error {
		ev, txErr := r.editMonthlyIncomeFieldTx(ctx, tx, year, month, field, parsed, reason)
		event = ev

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) editMonthlyIncomeFieldTx(
	ctx context.Context,
	tx *sql.Tx,
	year, month int,
	field string,
	parsed int64,
	reason string,
) (domain.AuditEvent, error) {
	existing, found, err := getMonthlyIncomePeriodQuery(ctx, tx, year, month)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	if !found {
		return domain.AuditEvent{}, fmt.Errorf(
			"monthly income period %04d-%02d: %w",
			year,
			month,
			domain.ErrNotFound,
		)
	}

	oldVal := applyMonthlyIncomeField(&existing, field, parsed)
	existing.OverriddenFields = ledger.PinField(existing.OverriddenFields, field)

	if upErr := upsertMonthlyIncomePeriodTx(ctx, tx, existing); upErr != nil {
		return domain.AuditEvent{}, upErr
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityTypeMonthlyIncome,
		EntityID:   formatMonthlyIncomeID(year, month),
		FieldName:  field,
		OldValue:   strconv.FormatInt(oldVal, 10),
		NewValue:   strconv.FormatInt(parsed, 10),
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

func parseNonNegativeInt64(field, raw string) (int64, error) {
	val, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || val < 0 {
		return 0, fmt.Errorf(
			"monthly income %s value %q must be a non-negative integer: %w",
			field,
			raw,
			domain.ErrInvalidMoney,
		)
	}

	return val, nil
}

func applyMonthlyIncomeField(p *domain.MonthlyIncomePeriod, field string, val int64) int64 {
	switch field {
	case ledger.IncomePeriodFieldPaychecksCount:
		old := int64(p.PaychecksCount)
		p.PaychecksCount = int(val)

		return old
	case ledger.IncomePeriodFieldPayCents:
		old := int64(p.Pay)
		p.Pay = domain.Money(val)

		return old
	case ledger.IncomePeriodFieldBonusCents:
		old := int64(p.Bonus)
		p.Bonus = domain.Money(val)

		return old
	case ledger.IncomePeriodFieldPassiveCents:
		old := int64(p.Passive)
		p.Passive = domain.Money(val)

		return old
	case ledger.IncomePeriodFieldPreTaxCents:
		old := int64(p.PreTax)
		p.PreTax = domain.Money(val)

		return old
	case ledger.IncomePeriodFieldFedCents:
		old := int64(p.Fed)
		p.Fed = domain.Money(val)

		return old
	case ledger.IncomePeriodFieldStateCents:
		old := int64(p.State)
		p.State = domain.Money(val)

		return old
	case ledger.IncomePeriodFieldSSCents:
		old := int64(p.SS)
		p.SS = domain.Money(val)

		return old
	default:
		old := int64(p.Med)
		p.Med = domain.Money(val)

		return old
	}
}

// ResetMonthlyIncomeOverride unpins a manually overridden field on a monthly
// income period and records a manual audit event.
func (r *Repository) ResetMonthlyIncomeOverride(
	ctx context.Context,
	year, month int,
	field, reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate monthly income period: %w", err)
	}

	if err := ledger.ValidateIncomePeriodEditableField(field); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate monthly income field: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(
		ctx,
		"reset monthly income override",
		func(ctx context.Context, tx *sql.Tx) error {
			ev, txErr := r.resetMonthlyIncomeOverrideTx(ctx, tx, year, month, field, reason)
			event = ev

			return txErr
		},
	)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) resetMonthlyIncomeOverrideTx(
	ctx context.Context,
	tx *sql.Tx,
	year, month int,
	field, reason string,
) (domain.AuditEvent, error) {
	existing, found, err := getMonthlyIncomePeriodQuery(ctx, tx, year, month)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	if !found {
		return domain.AuditEvent{}, fmt.Errorf(
			"monthly income period %04d-%02d: %w",
			year,
			month,
			domain.ErrNotFound,
		)
	}

	updated, _ := ledger.UnpinField(existing.OverriddenFields, field)

	const stmt = `
UPDATE monthly_income_periods
SET overridden_fields_json = ?
WHERE year = ? AND month = ?`

	if _, execErr := tx.ExecContext(
		ctx,
		stmt,
		storedOverrideFields(updated),
		year,
		month,
	); execErr != nil {
		return domain.AuditEvent{}, fmt.Errorf(
			"reset monthly income override %04d-%02d: %w",
			year,
			month,
			execErr,
		)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityTypeMonthlyIncome,
		EntityID:   formatMonthlyIncomeID(year, month),
		FieldName:  "override:" + field,
		OldValue:   "pinned",
		NewValue:   "unpinned",
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

// ApplyBaselineToProjectedMonths recalculates all unpinned fields of projected
// months for year from the saved IncomeBaseline without touching actual months.
func (r *Repository) ApplyBaselineToProjectedMonths(
	ctx context.Context,
	year int,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(year, 1); err != nil {
		return nil, fmt.Errorf("validate income baseline year: %w", err)
	}

	var events []domain.AuditEvent

	err := r.withTx(ctx, "apply income baseline", func(ctx context.Context, tx *sql.Tx) error {
		evs, txErr := r.applyBaselineToProjectedMonthsTx(ctx, tx, year, reason)
		events = evs

		return txErr
	})
	if err != nil {
		return nil, err
	}

	return events, nil
}

func (r *Repository) applyBaselineToProjectedMonthsTx(
	ctx context.Context,
	tx *sql.Tx,
	year int,
	reason string,
) ([]domain.AuditEvent, error) {
	baseline, found, err := getIncomeBaselineQuery(ctx, tx, year)
	if err != nil {
		return nil, err
	}

	if !found {
		return nil, fmt.Errorf("income baseline %d: %w", year, domain.ErrNotFound)
	}

	byMonth, err := loadMonthlyPeriodsMapTx(ctx, tx, year)
	if err != nil {
		return nil, err
	}

	var (
		ytdWages domain.Money
		events   []domain.AuditEvent
	)

	for month := 1; month <= monthsInYear; month++ {
		existing, exists := byMonth[month]
		if exists && existing.Status == domain.IncomePeriodStatusActual {
			ytdWages += existing.Pay + existing.Bonus

			continue
		}

		if !exists {
			existing = emptyMonthlyIncomePeriod(year, month, domain.IncomePeriodStatusProjected)
		}

		projected := ledger.ProjectMonthlyIncomePeriod(existing, baseline, ytdWages)
		ytdWages += projected.Pay + projected.Bonus

		ev, saveErr := r.saveProjectedMonthTx(ctx, tx, existing, projected, reason)
		if saveErr != nil {
			return nil, saveErr
		}

		events = append(events, ev)
	}

	return events, nil
}

func (r *Repository) saveProjectedMonthTx(
	ctx context.Context,
	tx *sql.Tx,
	existing, projected domain.MonthlyIncomePeriod,
	reason string,
) (domain.AuditEvent, error) {
	if err := upsertMonthlyIncomePeriodTx(ctx, tx, projected); err != nil {
		return domain.AuditEvent{}, err
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityTypeMonthlyIncome,
		EntityID:   formatMonthlyIncomeID(projected.Year, projected.Month),
		FieldName:  "baseline_projection",
		OldValue:   formatMonthlySummary(existing),
		NewValue:   formatMonthlySummary(projected),
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

func loadMonthlyPeriodsMapTx(
	ctx context.Context,
	tx *sql.Tx,
	year int,
) (map[int]domain.MonthlyIncomePeriod, error) {
	const query = `
SELECT year, month, status, paychecks_count, pay_cents, bonus_cents, passive_cents,
       pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, overridden_fields_json
FROM monthly_income_periods
WHERE year = ?
ORDER BY month ASC`

	list, err := readRows(ctx, tx, "monthly income periods", query, scanMonthlyIncomePeriod, year)
	if err != nil {
		return nil, err
	}

	byMonth := make(map[int]domain.MonthlyIncomePeriod, len(list))
	for _, p := range list {
		byMonth[p.Month] = p
	}

	return byMonth, nil
}

// SyncMonthlyPeriodFromPayStubs recomputes unpinned fields of a monthly income
// period from actual pay_stubs rows in (year, month).
func (r *Repository) SyncMonthlyPeriodFromPayStubs(
	ctx context.Context,
	year, month int,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(year, month); err != nil {
		return nil, fmt.Errorf("validate monthly income period: %w", err)
	}

	var events []domain.AuditEvent

	err := r.withTx(ctx, "sync monthly income period", func(ctx context.Context, tx *sql.Tx) error {
		evs, txErr := r.syncMonthlyPeriodFromPayStubsTx(ctx, tx, year, month, reason)
		events = evs

		return txErr
	})
	if err != nil {
		return nil, err
	}

	return events, nil
}

func (r *Repository) syncMonthlyPeriodFromPayStubsTx(
	ctx context.Context,
	tx *sql.Tx,
	year, month int,
	reason string,
) ([]domain.AuditEvent, error) {
	return r.syncPayrollTx(
		ctx,
		tx,
		year,
		month,
		payrollChange{source: domain.AuditSourceManual, batchID: "", reason: reason},
	)
}

type payrollChange struct {
	source  domain.AuditSource
	batchID string
	reason  string
}

func (r *Repository) syncPayrollTx(
	ctx context.Context,
	tx *sql.Tx,
	year, month int,
	change payrollChange,
) ([]domain.AuditEvent, error) {
	sums, err := aggregateActualPayStubsTx(ctx, tx, year, month)
	if err != nil {
		return nil, err
	}

	existing, found, err := getMonthlyIncomePeriodQuery(ctx, tx, year, month)
	if err != nil {
		return nil, err
	}

	if !found {
		existing = emptyMonthlyIncomePeriod(year, month, domain.IncomePeriodStatusActual)
	}

	synced := applyPayStubSums(existing, sums)

	synced.Status = domain.IncomePeriodStatusActual
	if sums.actualCount == 0 {
		synced.Status = domain.IncomePeriodStatusProjected
	}

	if upErr := upsertMonthlyIncomePeriodTx(ctx, tx, synced); upErr != nil {
		return nil, upErr
	}

	ev, err := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityTypeMonthlyIncome,
		EntityID:   formatMonthlyIncomeID(year, month),
		FieldName:  "pay_stub_sync",
		OldValue:   formatMonthlySummary(existing),
		NewValue:   formatMonthlySummary(synced),
		Reason:     change.reason,
		Source:     change.source,
		BatchID:    change.batchID,
		CreatedAt:  nowUTC(),
	})
	if err != nil {
		return nil, err
	}

	return []domain.AuditEvent{ev}, nil
}

type payStubMonthAggregate struct {
	actualCount    int
	paychecksCount int
	pay            domain.Money
	bonus          domain.Money
	passive        domain.Money
	preTax         domain.Money
	fed            domain.Money
	state          domain.Money
	ss             domain.Money
	med            domain.Money
}

func aggregateActualPayStubsTx(
	ctx context.Context,
	tx *sql.Tx,
	year, month int,
) (payStubMonthAggregate, error) {
	const query = `
SELECT COUNT(*),
    COALESCE(SUM(CASE WHEN stub_type = 'paycheck' THEN 1 ELSE 0 END), 0),
    COALESCE(SUM(CASE WHEN stub_type = 'paycheck' THEN gross_cents ELSE 0 END), 0),
    COALESCE(SUM(CASE WHEN stub_type = 'bonus' THEN gross_cents ELSE 0 END), 0),
    COALESCE(SUM(CASE WHEN stub_type = 'passive' THEN gross_cents ELSE 0 END), 0),
    COALESCE(SUM(pre_tax_cents), 0),
    COALESCE(SUM(fed_cents), 0),
    COALESCE(SUM(state_cents), 0),
    COALESCE(SUM(ss_cents), 0),
    COALESCE(SUM(med_cents), 0)
FROM pay_stubs
WHERE substr(pay_date, 1, 4) = ? AND substr(pay_date, 6, 2) = ? AND status = 'actual'`

	var agg payStubMonthAggregate

	err := tx.QueryRowContext(
		ctx,
		query,
		fmt.Sprintf("%04d", year),
		fmt.Sprintf("%02d", month),
	).Scan(
		&agg.actualCount,
		&agg.paychecksCount,
		&agg.pay,
		&agg.bonus,
		&agg.passive,
		&agg.preTax,
		&agg.fed,
		&agg.state,
		&agg.ss,
		&agg.med,
	)
	if err != nil {
		return payStubMonthAggregate{}, fmt.Errorf(
			"aggregate actual pay stubs %04d-%02d: %w",
			year,
			month,
			err,
		)
	}

	return agg, nil
}

func applyPayStubSums(
	existing domain.MonthlyIncomePeriod,
	sums payStubMonthAggregate,
) domain.MonthlyIncomePeriod {
	out := existing

	if !ledger.IsFieldOverridden(
		existing.OverriddenFields,
		ledger.IncomePeriodFieldPaychecksCount,
	) {
		out.PaychecksCount = sums.paychecksCount
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldPayCents) {
		out.Pay = sums.pay
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldBonusCents) {
		out.Bonus = sums.bonus
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldPassiveCents) {
		out.Passive = sums.passive
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldPreTaxCents) {
		out.PreTax = sums.preTax
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldFedCents) {
		out.Fed = sums.fed
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldStateCents) {
		out.State = sums.state
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldSSCents) {
		out.SS = sums.ss
	}

	if !ledger.IsFieldOverridden(existing.OverriddenFields, ledger.IncomePeriodFieldMedCents) {
		out.Med = sums.med
	}

	return out
}

func upsertMonthlyIncomePeriodTx(
	ctx context.Context,
	tx *sql.Tx,
	p domain.MonthlyIncomePeriod,
) error {
	const stmt = `
INSERT INTO monthly_income_periods (
    year, month, status, paychecks_count, pay_cents, bonus_cents, passive_cents,
    pre_tax_cents, fed_cents, state_cents, ss_cents, med_cents, overridden_fields_json
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(year, month) DO UPDATE SET
    status = excluded.status,
    paychecks_count = excluded.paychecks_count,
    pay_cents = excluded.pay_cents,
    bonus_cents = excluded.bonus_cents,
    passive_cents = excluded.passive_cents,
    pre_tax_cents = excluded.pre_tax_cents,
    fed_cents = excluded.fed_cents,
    state_cents = excluded.state_cents,
    ss_cents = excluded.ss_cents,
    med_cents = excluded.med_cents,
    overridden_fields_json = excluded.overridden_fields_json`

	if _, err := tx.ExecContext(
		ctx, stmt,
		p.Year, p.Month, string(p.Status), p.PaychecksCount,
		p.Pay, p.Bonus, p.Passive, p.PreTax,
		p.Fed, p.State, p.SS, p.Med,
		storedOverrideFields(p.OverriddenFields),
	); err != nil {
		return fmt.Errorf("upsert monthly income period %04d-%02d: %w", p.Year, p.Month, err)
	}

	return nil
}

func emptyMonthlyIncomePeriod(
	year, month int,
	status domain.IncomePeriodStatus,
) domain.MonthlyIncomePeriod {
	return domain.MonthlyIncomePeriod{
		Year:             year,
		Month:            month,
		Status:           status,
		PaychecksCount:   0,
		Pay:              0,
		Bonus:            0,
		Passive:          0,
		PreTax:           0,
		Fed:              0,
		State:            0,
		SS:               0,
		Med:              0,
		OverriddenFields: nil,
	}
}

func formatMonthlyIncomeID(year, month int) string {
	return fmt.Sprintf("%04d-%02d", year, month)
}

func formatMonthlySummary(p domain.MonthlyIncomePeriod) string {
	return fmt.Sprintf(
		"status=%s,pp=%d,pay=%d,bonus=%d,passive=%d,pretax=%d,fed=%d,state=%d,ss=%d,med=%d",
		p.Status, p.PaychecksCount, p.Pay, p.Bonus, p.Passive,
		p.PreTax, p.Fed, p.State, p.SS, p.Med,
	)
}
