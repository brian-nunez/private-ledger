package sqlite

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// SaveContributionCap persists a contribution cap and its audit event together.
func (r *Repository) SaveContributionCap(
	ctx context.Context, limitConfig domain.ContributionCap, reason string,
) (domain.AuditEvent, error) {
	var event domain.AuditEvent

	err := r.withTx(ctx, "save contribution cap", func(ctx context.Context, tx *sql.Tx) error {
		if _, err := getAccountQuery(ctx, tx, limitConfig.AccountID); err != nil {
			return err
		}

		oldValue, err := upsertContributionCap(ctx, tx, limitConfig)
		if err != nil {
			return err
		}

		event, err = r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
			ID:         "",
			EntityType: "contribution_cap",
			EntityID: fmt.Sprintf(
				"%d/%s/%s",
				limitConfig.Year,
				url.PathEscape(limitConfig.Label),
				url.PathEscape(limitConfig.AccountID),
			),
			FieldName: "annual_cap",
			OldValue:  oldValue,
			NewValue:  limitConfig.AnnualCap.Format(),
			Reason:    reason,
			Source:    domain.AuditSourceManual,
			BatchID:   "",
			CreatedAt: nowUTC(),
		})

		return err
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func upsertContributionCap(
	ctx context.Context,
	tx *sql.Tx,
	limitConfig domain.ContributionCap,
) (string, error) {
	var old sql.NullInt64

	err := tx.QueryRowContext(ctx, `
SELECT (SELECT annual_cap_cents FROM contribution_caps WHERE year = ? AND label = ? AND account_id = ?)`,
		limitConfig.Year, limitConfig.Label, limitConfig.AccountID).Scan(&old)
	if err != nil {
		return "", fmt.Errorf("read previous contribution cap: %w", err)
	}

	if _, err = tx.ExecContext(
		ctx,
		`
INSERT INTO contribution_caps (year, label, account_id, annual_cap_cents)
VALUES (?, ?, ?, ?)
ON CONFLICT(year, label, account_id) DO UPDATE SET annual_cap_cents = excluded.annual_cap_cents`,
		limitConfig.Year,
		limitConfig.Label,
		limitConfig.AccountID,
		int64(limitConfig.AnnualCap),
	); err != nil {
		return "", fmt.Errorf("write contribution cap: %w", err)
	}

	if !old.Valid {
		return "", nil
	}

	return domain.Money(old.Int64).Format(), nil
}

func scanContributionCap(row rowScanner) (domain.ContributionCap, error) {
	var out domain.ContributionCap
	if err := row.Scan(&out.Year, &out.Label, &out.AccountID, &out.AnnualCap); err != nil {
		return domain.ContributionCap{}, fmt.Errorf("scan contribution cap: %w", err)
	}

	return out, nil
}
