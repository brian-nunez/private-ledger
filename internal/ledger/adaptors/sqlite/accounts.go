package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const (
	entityAccountRateSchedule = "account_rate_schedule"
	monthsPerYear             = 12
)

// GetAccount returns a single account by ID.
func (r *Repository) GetAccount(ctx context.Context, id string) (domain.Account, error) {
	db, err := r.db()
	if err != nil {
		return domain.Account{}, err
	}

	return getAccountQuery(ctx, db, id)
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func getAccountQuery(ctx context.Context, q rowQuerier, id string) (domain.Account, error) {
	const query = `
SELECT id, institution, name, mask_last4, account_group, tax_bucket, rate_type,
       annual_rate_micro_pct, fee_micro_pct, monthly_contrib_cents,
       current_balance_cents, archived, created_at, updated_at, management
FROM accounts
WHERE id = ?`

	acct, err := scanAccount(q.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Account{}, fmt.Errorf("account %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.Account{}, fmt.Errorf("query account %q: %w", id, err)
	}

	return acct, nil
}

// CreateAccount atomically inserts a new account and records a manual audit event.
func (r *Repository) CreateAccount(
	ctx context.Context,
	acct domain.Account,
	reason string,
) (domain.Account, domain.AuditEvent, error) {
	if err := ledger.ValidateAccount(acct); err != nil {
		return domain.Account{}, domain.AuditEvent{}, fmt.Errorf("validate account: %w", err)
	}

	var (
		created domain.Account
		event   domain.AuditEvent
	)

	err := r.withTx(ctx, "create account", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		created, event, txErr = r.createAccountTx(txCtx, tx, acct, reason)

		return txErr
	})
	if err != nil {
		return domain.Account{}, domain.AuditEvent{}, err
	}

	return created, event, nil
}

func (r *Repository) createAccountTx(
	ctx context.Context,
	tx *sql.Tx,
	acct domain.Account,
	reason string,
) (domain.Account, domain.AuditEvent, error) {
	_, found, err := findAccountIDByKeyTx(ctx, tx, acct.Institution, acct.Name, acct.MaskLast4)
	if err != nil {
		return domain.Account{}, domain.AuditEvent{}, err
	}

	if found {
		return domain.Account{}, domain.AuditEvent{}, fmt.Errorf(
			"account (%s, %s, %s): %w",
			acct.Institution,
			acct.Name,
			acct.MaskLast4,
			domain.ErrConflict,
		)
	}

	now := nowUTC()

	id, err := r.insertAccountTx(ctx, tx, acct, nil, now)
	if err != nil {
		return domain.Account{}, domain.AuditEvent{}, err
	}

	acct.ID = id
	acct.CreatedAt = now
	acct.UpdatedAt = now

	ev, err := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityAccount,
		EntityID:   id,
		FieldName:  "account",
		OldValue:   "",
		NewValue:   acct.Name,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  now,
	})
	if err != nil {
		return domain.Account{}, domain.AuditEvent{}, err
	}

	return acct, ev, nil
}

// EditAccountField atomically validates and updates one editable account field
// and emits a manual audit event.
func (r *Repository) EditAccountField(
	ctx context.Context,
	accountID, field, newValue, reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateAccountEditableField(field); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate account field: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(ctx, "edit account field", func(txCtx context.Context, tx *sql.Tx) error {
		current, err := getAccountQuery(txCtx, tx, accountID)
		if err != nil {
			return err
		}

		oldVal, err := applyAccountFieldUpdateTx(txCtx, tx, current, field, newValue, nowUTC())
		if err != nil {
			return err
		}

		ev, err := r.insertAuditEventTx(txCtx, tx, domain.AuditEvent{
			ID:         "",
			EntityType: entityAccount,
			EntityID:   accountID,
			FieldName:  field,
			OldValue:   oldVal,
			NewValue:   newValue,
			Reason:     reason,
			Source:     domain.AuditSourceManual,
			BatchID:    "",
			CreatedAt:  nowUTC(),
		})
		if err != nil {
			return err
		}

		event = ev

		return nil
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func applyAccountFieldUpdateTx(
	ctx context.Context,
	tx *sql.Tx,
	current domain.Account,
	field, newValue, now string,
) (string, error) {
	oldVal, sqlVal, err := resolveAccountFieldValue(current, field, newValue)
	if err != nil {
		return "", err
	}

	if err = checkAccountKeyConflictOnEditTx(ctx, tx, current, field, newValue); err != nil {
		return "", err
	}

	query := accountUpdateQuery(field)
	if _, err = tx.ExecContext(ctx, query, sqlVal, now, current.ID); err != nil {
		return "", fmt.Errorf("update account %s: %w", field, err)
	}

	return oldVal, nil
}

func resolveAccountFieldValue(
	current domain.Account,
	field, newValue string,
) (string, any, error) {
	switch field {
	case ledger.AccountFieldInstitution:
		if strings.TrimSpace(newValue) == "" {
			return "", nil, fmt.Errorf("institution: %w", domain.ErrEmptyField)
		}

		return current.Institution, newValue, nil
	case ledger.AccountFieldName:
		if strings.TrimSpace(newValue) == "" {
			return "", nil, fmt.Errorf("name: %w", domain.ErrEmptyField)
		}

		return current.Name, newValue, nil
	case ledger.AccountFieldMaskLast4:
		if err := ledger.ValidateMaskLast4(newValue); err != nil {
			return "", nil, fmt.Errorf("validate mask_last4: %w", err)
		}

		return current.MaskLast4, newValue, nil
	case ledger.AccountFieldAccountGroup:
		grp := domain.AccountGroup(newValue)
		if !grp.Valid() {
			return "", nil, fmt.Errorf("account_group %q: %w", newValue, domain.ErrInvalidEnum)
		}

		return string(current.AccountGroup), newValue, nil
	case ledger.AccountFieldManagement:
		return resolveManagementValue(current.Management, newValue)
	case ledger.AccountFieldTaxBucket:
		tb := domain.TaxBucket(newValue)
		if !tb.Valid() {
			return "", nil, fmt.Errorf("tax_bucket %q: %w", newValue, domain.ErrInvalidEnum)
		}

		return string(current.TaxBucket), newValue, nil
	case ledger.AccountFieldRateType:
		rt := domain.RateType(newValue)
		if !rt.Valid() {
			return "", nil, fmt.Errorf("rate_type %q: %w", newValue, domain.ErrInvalidEnum)
		}

		return string(current.RateType), newValue, nil
	default:
		return resolveAccountNumericField(current, field, newValue)
	}
}

func resolveManagementValue(
	current domain.AccountManagement,
	newValue string,
) (string, any, error) {
	management := domain.AccountManagement(newValue)
	if !management.Valid() {
		return "", nil, fmt.Errorf("management %q: %w", newValue, domain.ErrInvalidEnum)
	}

	return string(current), newValue, nil
}

func resolveAccountNumericField(
	current domain.Account,
	field, newValue string,
) (string, any, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(newValue), decimalBase, bitSize64)
	if err != nil {
		return "", nil, fmt.Errorf("parse %s %q: %w", field, newValue, domain.ErrInvalidMoney)
	}

	switch field {
	case ledger.AccountFieldAnnualRateMicroPct:
		return strconv.FormatInt(int64(current.AnnualRate), decimalBase), parsed, nil
	case ledger.AccountFieldFeeMicroPct:
		if parsed < 0 {
			return "", nil, fmt.Errorf(
				"fee %d must be non-negative: %w",
				parsed,
				domain.ErrInvalidRate,
			)
		}

		return strconv.FormatInt(int64(current.Fee), decimalBase), parsed, nil
	case ledger.AccountFieldMonthlyContribCents:
		return strconv.FormatInt(int64(current.MonthlyContrib), decimalBase), parsed, nil
	default:
		return strconv.FormatInt(int64(current.CurrentBalance), decimalBase), parsed, nil
	}
}

func checkAccountKeyConflictOnEditTx(
	ctx context.Context,
	tx *sql.Tx,
	current domain.Account,
	field, newValue string,
) error {
	inst, name, mask := current.Institution, current.Name, current.MaskLast4

	switch field {
	case ledger.AccountFieldInstitution:
		inst = newValue
	case ledger.AccountFieldName:
		name = newValue
	case ledger.AccountFieldMaskLast4:
		mask = newValue
	default:
		return nil
	}

	existingID, found, err := findAccountIDByKeyTx(ctx, tx, inst, name, mask)
	if err != nil {
		return err
	}

	if found && existingID != current.ID {
		return fmt.Errorf("account key (%s, %s, %s): %w", inst, name, mask, domain.ErrConflict)
	}

	return nil
}

func accountUpdateQuery(field string) string {
	switch field {
	case ledger.AccountFieldInstitution:
		return `UPDATE accounts SET institution = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldName:
		return `UPDATE accounts SET name = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldMaskLast4:
		return `UPDATE accounts SET mask_last4 = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldAccountGroup:
		return `UPDATE accounts SET account_group = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldManagement:
		return `UPDATE accounts SET management = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldTaxBucket:
		return `UPDATE accounts SET tax_bucket = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldRateType:
		return `UPDATE accounts SET rate_type = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldAnnualRateMicroPct:
		return `UPDATE accounts SET annual_rate_micro_pct = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldFeeMicroPct:
		return `UPDATE accounts SET fee_micro_pct = ?, updated_at = ? WHERE id = ?`
	case ledger.AccountFieldMonthlyContribCents:
		return `UPDATE accounts SET monthly_contrib_cents = ?, updated_at = ? WHERE id = ?`
	default:
		return `UPDATE accounts SET current_balance_cents = ?, updated_at = ? WHERE id = ?`
	}
}

// SetAccountArchived atomically updates an account's archived flag and records
// a manual audit event.
func (r *Repository) SetAccountArchived(
	ctx context.Context,
	accountID string,
	archived bool,
	reason string,
) (domain.AuditEvent, error) {
	var event domain.AuditEvent

	err := r.withTx(ctx, "set account archived", func(txCtx context.Context, tx *sql.Tx) error {
		current, err := getAccountQuery(txCtx, tx, accountID)
		if err != nil {
			return err
		}

		now := nowUTC()
		if _, err = tx.ExecContext(
			txCtx,
			`UPDATE accounts SET archived = ?, updated_at = ? WHERE id = ?`,
			boolToSQLInt(archived),
			now,
			accountID,
		); err != nil {
			return fmt.Errorf("update account archived: %w", err)
		}

		ev, err := r.insertAuditEventTx(txCtx, tx, domain.AuditEvent{
			ID:         "",
			EntityType: entityAccount,
			EntityID:   accountID,
			FieldName:  "archived",
			OldValue:   strconv.FormatBool(current.Archived),
			NewValue:   strconv.FormatBool(archived),
			Reason:     reason,
			Source:     domain.AuditSourceManual,
			BatchID:    "",
			CreatedAt:  now,
		})
		if err != nil {
			return err
		}

		event = ev

		return nil
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

// ListAccountRateSchedules returns monthly rate schedule overrides for
// accountID, optionally filtered by year when year > 0.
func (r *Repository) ListAccountRateSchedules(
	ctx context.Context,
	accountID string,
	year int,
) ([]domain.AccountRateSchedule, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	query := `
SELECT account_id, year, month, rate_micro_pct, monthly_contrib_cents
FROM account_rate_schedules
WHERE account_id = ?`
	args := []any{accountID}

	if year > 0 {
		query += ` AND year = ?`

		args = append(args, year)
	}

	query += ` ORDER BY year ASC, month ASC`

	return readRows(ctx, db, "account rate schedules", query, scanAccountRateSchedule, args...)
}

func scanAccountRateSchedule(s rowScanner) (domain.AccountRateSchedule, error) {
	var (
		item    domain.AccountRateSchedule
		rate    int64
		contrib int64
	)

	if err := s.Scan(
		&item.AccountID,
		&item.Year,
		&item.Month,
		&rate,
		&contrib,
	); err != nil {
		return domain.AccountRateSchedule{}, fmt.Errorf("scan account rate schedule: %w", err)
	}

	item.Rate = domain.MicroPct(rate)
	item.MonthlyContrib = domain.Money(contrib)

	return item, nil
}

// UpsertAccountRateSchedule atomically inserts or updates one monthly rate
// override for an existing account and records a manual audit event.
func (r *Repository) UpsertAccountRateSchedule(
	ctx context.Context,
	sched domain.AccountRateSchedule,
	reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(sched.Year, sched.Month); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate rate schedule period: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(
		ctx,
		"upsert account rate schedule",
		func(txCtx context.Context, tx *sql.Tx) error {
			if _, err := getAccountQuery(txCtx, tx, sched.AccountID); err != nil {
				return err
			}

			ev, err := r.upsertSingleRateScheduleTx(txCtx, tx, sched, reason, nowUTC())
			if err != nil {
				return err
			}

			event = ev

			return nil
		},
	)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

// FillForwardAccountRate atomically upserts rate schedules for fromMonth..12
// for an existing account in a single transaction.
func (r *Repository) FillForwardAccountRate(
	ctx context.Context,
	accountID string,
	year, fromMonth int,
	rate domain.MicroPct,
	monthlyContrib domain.Money,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(year, fromMonth); err != nil {
		return nil, fmt.Errorf("validate fill-forward period: %w", err)
	}

	var events []domain.AuditEvent

	err := r.withTx(
		ctx,
		"fill forward account rate",
		func(txCtx context.Context, tx *sql.Tx) error {
			if _, err := getAccountQuery(txCtx, tx, accountID); err != nil {
				return err
			}

			now := nowUTC()
			events = make([]domain.AuditEvent, 0, monthsPerYear-fromMonth+1)

			for m := fromMonth; m <= monthsPerYear; m++ {
				sched := domain.AccountRateSchedule{
					AccountID:      accountID,
					Year:           year,
					Month:          m,
					Rate:           rate,
					MonthlyContrib: monthlyContrib,
				}

				ev, err := r.upsertSingleRateScheduleTx(txCtx, tx, sched, reason, now)
				if err != nil {
					return err
				}

				events = append(events, ev)
			}

			return nil
		},
	)
	if err != nil {
		return nil, err
	}

	return events, nil
}

func (r *Repository) upsertSingleRateScheduleTx(
	ctx context.Context,
	tx *sql.Tx,
	sched domain.AccountRateSchedule,
	reason, now string,
) (domain.AuditEvent, error) {
	const query = `
INSERT INTO account_rate_schedules (
	account_id, year, month, rate_micro_pct, monthly_contrib_cents
) VALUES (?, ?, ?, ?, ?)
ON CONFLICT(account_id, year, month) DO UPDATE SET
	rate_micro_pct = excluded.rate_micro_pct,
	monthly_contrib_cents = excluded.monthly_contrib_cents`

	if _, err := tx.ExecContext(
		ctx,
		query,
		sched.AccountID,
		sched.Year,
		sched.Month,
		int64(sched.Rate),
		int64(sched.MonthlyContrib),
	); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("upsert account rate schedule: %w", err)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityAccountRateSchedule,
		EntityID:   fmt.Sprintf("%s:%04d-%02d", sched.AccountID, sched.Year, sched.Month),
		FieldName:  "rate_schedule",
		OldValue:   "",
		NewValue:   fmt.Sprintf("rate=%d,contrib=%d", sched.Rate, sched.MonthlyContrib),
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  now,
	})
}

// DeleteAccountRateSchedule atomically deletes a monthly rate override for an
// existing account and records a manual audit event.
func (r *Repository) DeleteAccountRateSchedule(
	ctx context.Context,
	accountID string,
	year, month int,
	reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate delete schedule period: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(
		ctx,
		"delete account rate schedule",
		func(txCtx context.Context, tx *sql.Tx) error {
			var txErr error

			event, txErr = r.deleteAccountRateScheduleTx(txCtx, tx, accountID, year, month, reason)

			return txErr
		},
	)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) deleteAccountRateScheduleTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID string,
	year, month int,
	reason string,
) (domain.AuditEvent, error) {
	if _, err := getAccountQuery(ctx, tx, accountID); err != nil {
		return domain.AuditEvent{}, err
	}

	var deletedID string

	err := tx.QueryRowContext(
		ctx,
		`DELETE FROM account_rate_schedules
		 WHERE account_id = ? AND year = ? AND month = ?
		 RETURNING account_id`,
		accountID,
		year,
		month,
	).Scan(&deletedID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AuditEvent{}, fmt.Errorf(
			"rate schedule %s:%04d-%02d: %w",
			accountID,
			year,
			month,
			domain.ErrNotFound,
		)
	}

	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete account rate schedule: %w", err)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityAccountRateSchedule,
		EntityID:   fmt.Sprintf("%s:%04d-%02d", accountID, year, month),
		FieldName:  "rate_schedule",
		OldValue:   "present",
		NewValue:   auditValueDeleted,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}
