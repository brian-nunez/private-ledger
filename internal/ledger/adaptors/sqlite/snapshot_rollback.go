package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

const (
	entityAccount         = "account"
	snapshotActionCreated = "created"
	snapshotActionUpdated = "updated"
)

type snapshotChangeRow struct {
	id               string
	accountID        string
	action           string
	prevBalance      sql.NullInt64
	prevAnnualRate   sql.NullInt64
	prevFee          sql.NullInt64
	prevMonthlyCont  sql.NullInt64
	prevRateType     sql.NullString
	prevAccountGroup sql.NullString
	prevTaxBucket    sql.NullString
	newBalance       int64
	currentUpdatedAt string
}

type priorAccountState struct {
	group      string
	taxBucket  string
	rateType   string
	annualRate int64
	fee        int64
	monthly    int64
	balance    int64
}

func (r *Repository) recordSnapshotCreatedTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID, accountID string,
	newBalance domain.Money,
	now string,
) error {
	changeID, err := r.newID()
	if err != nil {
		return fmt.Errorf("generate snapshot change id: %w", err)
	}

	const query = `
INSERT INTO account_snapshot_changes (
	id, batch_id, account_id, action, new_balance_cents, created_at
) VALUES (?, ?, ?, ?, ?, ?)`

	if _, err = tx.ExecContext(
		ctx,
		query,
		changeID,
		batchID,
		accountID,
		snapshotActionCreated,
		int64(newBalance),
		now,
	); err != nil {
		return fmt.Errorf("insert snapshot created change: %w", err)
	}

	return nil
}

func queryPriorAccountStateTx(
	ctx context.Context,
	tx *sql.Tx,
	accountID string,
) (priorAccountState, error) {
	const selectQuery = `
SELECT account_group, tax_bucket, rate_type, annual_rate_micro_pct,
       fee_micro_pct, monthly_contrib_cents, current_balance_cents
FROM accounts
WHERE id = ?`

	var prev priorAccountState
	if err := tx.QueryRowContext(ctx, selectQuery, accountID).Scan(
		&prev.group,
		&prev.taxBucket,
		&prev.rateType,
		&prev.annualRate,
		&prev.fee,
		&prev.monthly,
		&prev.balance,
	); err != nil {
		return priorAccountState{}, fmt.Errorf("query prior account state: %w", err)
	}

	return prev, nil
}

func (r *Repository) recordSnapshotUpdatedTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID, accountID string,
	newBalance domain.Money,
	now string,
) error {
	prev, err := queryPriorAccountStateTx(ctx, tx, accountID)
	if err != nil {
		return err
	}

	changeID, err := r.newID()
	if err != nil {
		return fmt.Errorf("generate snapshot change id: %w", err)
	}

	const insertQuery = `
INSERT INTO account_snapshot_changes (
	id, batch_id, account_id, action,
	prev_balance_cents, prev_annual_rate_micro_pct, prev_fee_micro_pct,
	prev_monthly_contrib_cents, prev_rate_type, prev_account_group,
	prev_tax_bucket, new_balance_cents, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	if _, err = tx.ExecContext(
		ctx,
		insertQuery,
		changeID,
		batchID,
		accountID,
		snapshotActionUpdated,
		prev.balance,
		prev.annualRate,
		prev.fee,
		prev.monthly,
		prev.rateType,
		prev.group,
		prev.taxBucket,
		int64(newBalance),
		now,
	); err != nil {
		return fmt.Errorf("insert snapshot updated change: %w", err)
	}

	return nil
}

func (r *Repository) rollbackAccountSnapshotTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
	force bool,
) (domain.AuditEvent, error) {
	var committedAt string
	if err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(committed_at, '') FROM import_batches WHERE id = ?`,
		batchID,
	).Scan(&committedAt); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("query snapshot batch committed_at: %w", err)
	}

	changes, err := loadSnapshotChangesTx(ctx, tx, batchID)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	if err = validateSnapshotRollbackTx(ctx, tx, batchID, committedAt, changes, force); err != nil {
		return domain.AuditEvent{}, err
	}

	if _, err = tx.ExecContext(
		ctx,
		`DELETE FROM account_snapshot_changes WHERE batch_id = ?`,
		batchID,
	); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete snapshot changes: %w", err)
	}

	now := nowUTC()
	for _, ch := range changes {
		if err = r.revertSingleSnapshotChangeTx(ctx, tx, batchID, ch, now); err != nil {
			return domain.AuditEvent{}, err
		}
	}

	return r.finalizeBatchRollbackTx(ctx, tx, batchID, force, now)
}

func loadSnapshotChangesTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
) ([]snapshotChangeRow, error) {
	const query = `
SELECT
	c.id, c.account_id, c.action,
	c.prev_balance_cents, c.prev_annual_rate_micro_pct, c.prev_fee_micro_pct,
	c.prev_monthly_contrib_cents, c.prev_rate_type, c.prev_account_group,
	c.prev_tax_bucket, c.new_balance_cents, a.updated_at
FROM account_snapshot_changes c
JOIN accounts a ON a.id = c.account_id
WHERE c.batch_id = ?
ORDER BY c.rowid DESC`

	rows, err := tx.QueryContext(ctx, query, batchID)
	if err != nil {
		return nil, fmt.Errorf("query snapshot changes: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var out []snapshotChangeRow

	for rows.Next() {
		var row snapshotChangeRow
		if scanErr := rows.Scan(
			&row.id,
			&row.accountID,
			&row.action,
			&row.prevBalance,
			&row.prevAnnualRate,
			&row.prevFee,
			&row.prevMonthlyCont,
			&row.prevRateType,
			&row.prevAccountGroup,
			&row.prevTaxBucket,
			&row.newBalance,
			&row.currentUpdatedAt,
		); scanErr != nil {
			return nil, fmt.Errorf("scan snapshot change: %w", scanErr)
		}

		out = append(out, row)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate snapshot changes: %w", err)
	}

	return out, nil
}

func validateSnapshotRollbackTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID, committedAt string,
	changes []snapshotChangeRow,
	force bool,
) error {
	for _, ch := range changes {
		if !force && committedAt != "" && ch.currentUpdatedAt > committedAt {
			return fmt.Errorf(
				"account %q was modified after snapshot batch %q: %w",
				ch.accountID,
				batchID,
				domain.ErrManualOverrideConflict,
			)
		}

		if ch.action == snapshotActionCreated {
			deps, err := countAccountDependentsTx(ctx, tx, ch.accountID)
			if err != nil {
				return err
			}

			if deps > 0 {
				return fmt.Errorf(
					"account %q created by batch %q has %d dependent record(s): %w",
					ch.accountID,
					batchID,
					deps,
					domain.ErrManualOverrideConflict,
				)
			}
		}
	}

	return nil
}

func countAccountDependentsTx(ctx context.Context, tx *sql.Tx, accountID string) (int, error) {
	const query = `
SELECT
	(SELECT COUNT(1) FROM statements WHERE account_id = ?) +
	(SELECT COUNT(1) FROM transactions WHERE account_id = ?) +
	(SELECT COUNT(1) FROM account_rate_schedules WHERE account_id = ?)`

	var count int
	if err := tx.QueryRowContext(ctx, query, accountID, accountID, accountID).
		Scan(&count); err != nil {
		return 0, fmt.Errorf("count account dependents: %w", err)
	}

	return count, nil
}

func (r *Repository) revertSingleSnapshotChangeTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
	ch snapshotChangeRow,
	now string,
) error {
	if ch.action == snapshotActionCreated {
		return r.deleteSnapshotCreatedAccountTx(ctx, tx, batchID, ch, now)
	}

	const updateQuery = `
UPDATE accounts
SET account_group = ?, tax_bucket = ?, rate_type = ?,
    annual_rate_micro_pct = ?, fee_micro_pct = ?,
    monthly_contrib_cents = ?, current_balance_cents = ?, updated_at = ?
WHERE id = ?`

	if _, err := tx.ExecContext(
		ctx,
		updateQuery,
		ch.prevAccountGroup.String,
		ch.prevTaxBucket.String,
		ch.prevRateType.String,
		ch.prevAnnualRate.Int64,
		ch.prevFee.Int64,
		ch.prevMonthlyCont.Int64,
		ch.prevBalance.Int64,
		now,
		ch.accountID,
	); err != nil {
		return fmt.Errorf("restore account from snapshot change: %w", err)
	}

	_, err := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityAccount,
		EntityID:   ch.accountID,
		FieldName:  "current_balance_cents",
		OldValue:   domain.Money(ch.newBalance).Format(),
		NewValue:   domain.Money(ch.prevBalance.Int64).Format(),
		Reason:     "snapshot batch rollback",
		Source:     domain.AuditSourceRollback,
		BatchID:    batchID,
		CreatedAt:  now,
	})

	return err
}

func (r *Repository) deleteSnapshotCreatedAccountTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
	ch snapshotChangeRow,
	now string,
) error {
	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM accounts WHERE id = ?`,
		ch.accountID,
	); err != nil {
		return fmt.Errorf("delete snapshot-created account: %w", err)
	}

	_, err := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityAccount,
		EntityID:   ch.accountID,
		FieldName:  "account",
		OldValue:   domain.Money(ch.newBalance).Format(),
		NewValue:   auditValueDeleted,
		Reason:     "snapshot batch rollback",
		Source:     domain.AuditSourceRollback,
		BatchID:    batchID,
		CreatedAt:  now,
	})

	return err
}
