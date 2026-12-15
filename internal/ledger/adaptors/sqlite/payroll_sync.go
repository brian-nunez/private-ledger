package sqlite

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

type payrollMonth struct{ year, month int }

func batchPayrollMonths(ctx context.Context, tx *sql.Tx, batchID string) ([]payrollMonth, error) {
	const query = `SELECT DISTINCT substr(pay_date,1,4),substr(pay_date,6,2)
 FROM pay_stubs WHERE batch_id=? AND status='actual' ORDER BY 1,2`

	return readRows(ctx, tx, "payroll months", query, func(s rowScanner) (payrollMonth, error) {
		var m payrollMonth
		if err := s.Scan(&m.year, &m.month); err != nil {
			return m, fmt.Errorf("scan payroll month: %w", err)
		}

		return m, nil
	}, batchID)
}

func (r *Repository) finishPayrollImportTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID, now string,
) error {
	months, err := batchPayrollMonths(ctx, tx, batchID)
	if err != nil {
		return err
	}

	if err = r.syncBatchPayrollTx(ctx, tx, months, batchID, domain.AuditSourceImport); err != nil {
		return err
	}

	return markBatchCommittedTx(ctx, tx, batchID, now)
}

func (r *Repository) deleteBatchAndSyncPayrollTx(
	ctx context.Context,
	tx *sql.Tx,
	batchID string,
) error {
	months, err := batchPayrollMonths(ctx, tx, batchID)
	if err != nil {
		return err
	}

	if err = deleteBatchRecordsTx(ctx, tx, batchID); err != nil {
		return err
	}

	return r.syncBatchPayrollTx(ctx, tx, months, batchID, domain.AuditSourceRollback)
}

func (r *Repository) syncBatchPayrollTx(
	ctx context.Context,
	tx *sql.Tx,
	months []payrollMonth,
	batchID string,
	source domain.AuditSource,
) error {
	change := payrollChange{source: source, batchID: batchID, reason: "synchronize batch pay stubs"}
	for _, m := range months {
		if _, err := r.syncPayrollTx(ctx, tx, m.year, m.month, change); err != nil {
			return err
		}
	}

	return nil
}

func (r *Repository) syncEditedStubTx(
	ctx context.Context,
	tx *sql.Tx,
	stub domain.PayStub,
	reason string,
) error {
	_, err := r.syncMonthlyPeriodFromPayStubsTx(
		ctx,
		tx,
		stub.PayDate.Year(),
		stub.PayDate.Month(),
		reason,
	)

	return err
}
