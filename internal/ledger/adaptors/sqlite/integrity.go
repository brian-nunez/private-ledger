package sqlite

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/big"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const entityPayStub = "pay_stub"

// CheckIntegrity runs read-only storage and canonical ledger integrity checks
// against the vault without mutating any data.
func (r *Repository) CheckIntegrity(ctx context.Context) (ledger.VaultIntegrityReport, error) {
	db, err := r.db()
	if err != nil {
		return ledger.VaultIntegrityReport{}, err
	}

	storageReport, err := r.vault.CheckIntegrity(ctx)
	if err != nil {
		return ledger.VaultIntegrityReport{}, fmt.Errorf("storage integrity check: %w", err)
	}

	report := ledger.VaultIntegrityReport{
		Healthy: false,
		ChecksRun: append(
			storageReport.ChecksRun,
			"raw_artifact_checksums",
			"override_json_validity",
			"batch_lifecycle_invariants",
			"statement_reconciliation_drift",
		),
		Errors:   make([]ledger.IntegrityIssue, 0, len(storageReport.Errors)),
		Warnings: nil,
	}

	for _, issue := range storageReport.Errors {
		report.Errors = append(report.Errors, ledger.IntegrityIssue{
			Code:       issue.Code,
			EntityType: issue.EntityType,
			EntityID:   issue.EntityID,
			Message:    issue.Message,
		})
	}

	checks := []func(context.Context, *sql.DB, *ledger.VaultIntegrityReport) error{
		checkRawArtifactChecksums,
		checkOverrideJSONValidity,
		checkBatchLifecycleInvariants,
		checkStatementPostImportDrift,
	}

	for _, check := range checks {
		if err = check(ctx, db, &report); err != nil {
			return ledger.VaultIntegrityReport{}, err
		}
	}

	report.Healthy = len(report.Errors) == 0

	return report, nil
}

func scanIntegrityRows(
	ctx context.Context,
	db *sql.DB,
	label, query string,
	args []any,
	onRow func(rowScanner) error,
) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("query %s: %w", label, err)
	}

	defer func() {
		_ = rows.Close()
	}()

	for rows.Next() {
		if scanErr := onRow(rows); scanErr != nil {
			return fmt.Errorf("scan %s: %w", label, scanErr)
		}
	}

	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("iterate %s: %w", label, rowsErr)
	}

	return nil
}

func checkRawArtifactChecksums(
	ctx context.Context,
	db *sql.DB,
	report *ledger.VaultIntegrityReport,
) error {
	return scanIntegrityRows(
		ctx,
		db,
		"raw artifacts for integrity",
		`SELECT sha256, raw_bytes FROM raw_artifacts ORDER BY sha256`,
		nil,
		func(s rowScanner) error {
			var (
				recorded string
				rawBytes []byte
			)

			if err := s.Scan(&recorded, &rawBytes); err != nil {
				return fmt.Errorf("scan raw artifact row: %w", err)
			}

			sum := sha256.Sum256(rawBytes)
			actual := hex.EncodeToString(sum[:])

			if actual != recorded {
				report.Errors = append(report.Errors, ledger.IntegrityIssue{
					Code:       ledger.CodeRawArtifactChecksumMismatch,
					EntityType: "raw_artifact",
					EntityID:   recorded,
					Message: fmt.Sprintf(
						"raw_artifact %s sha256 mismatch (computed=%s)",
						recorded,
						actual,
					),
				})
			}

			return nil
		},
	)
}

func checkOverrideJSONValidity(
	ctx context.Context,
	db *sql.DB,
	report *ledger.VaultIntegrityReport,
) error {
	if err := checkEntityOverrides(
		ctx,
		db,
		`SELECT id, overridden_fields_json FROM transactions ORDER BY id`,
		entityTransaction,
		ledger.ValidateEditableField,
		report,
	); err != nil {
		return err
	}

	return checkEntityOverrides(
		ctx,
		db,
		`SELECT id, overridden_fields_json FROM pay_stubs ORDER BY id`,
		entityPayStub,
		ledger.ValidatePayStubEditableField,
		report,
	)
}

func checkEntityOverrides(
	ctx context.Context,
	db *sql.DB,
	query, entityType string,
	validateField func(string) error,
	report *ledger.VaultIntegrityReport,
) error {
	return scanIntegrityRows(
		ctx,
		db,
		entityType+" overrides for integrity",
		query,
		nil,
		func(s rowScanner) error {
			var (
				id           string
				overrideJSON string
			)

			if err := s.Scan(&id, &overrideJSON); err != nil {
				return fmt.Errorf("scan override row: %w", err)
			}

			validateOverrideJSONValue(entityType, id, overrideJSON, validateField, report)

			return nil
		},
	)
}

func validateOverrideJSONValue(
	entityType, id, overrideJSON string,
	validateField func(string) error,
	report *ledger.VaultIntegrityReport,
) {
	var fields []string
	if err := json.Unmarshal([]byte(overrideJSON), &fields); err != nil {
		report.Errors = append(report.Errors, ledger.IntegrityIssue{
			Code:       ledger.CodeInvalidOverrideJSON,
			EntityType: entityType,
			EntityID:   id,
			Message: fmt.Sprintf(
				"invalid overridden_fields_json on %s %s: %v",
				entityType,
				id,
				err,
			),
		})

		return
	}

	for _, field := range fields {
		if err := validateField(field); err != nil {
			report.Errors = append(report.Errors, ledger.IntegrityIssue{
				Code:       ledger.CodeInvalidOverrideJSON,
				EntityType: entityType,
				EntityID:   id,
				Message: fmt.Sprintf(
					"unknown overridden field %q on %s %s",
					field,
					entityType,
					id,
				),
			})
		}
	}
}

func checkBatchLifecycleInvariants(
	ctx context.Context,
	db *sql.DB,
	report *ledger.VaultIntegrityReport,
) error {
	const query = `
SELECT
	b.id,
	b.state,
	COALESCE(b.committed_at, ''),
	COALESCE(b.rolled_back_at, ''),
	(SELECT COUNT(1) FROM transactions WHERE batch_id = b.id) +
	(SELECT COUNT(1) FROM statements WHERE batch_id = b.id) +
	(SELECT COUNT(1) FROM pay_stubs WHERE batch_id = b.id) AS child_rows
FROM import_batches b
ORDER BY b.id`

	return scanIntegrityRows(
		ctx,
		db,
		"batches for integrity",
		query,
		nil,
		func(s rowScanner) error {
			var (
				id           string
				state        string
				committedAt  string
				rolledBackAt string
				childRows    int
			)

			if err := s.Scan(&id, &state, &committedAt, &rolledBackAt, &childRows); err != nil {
				return fmt.Errorf("scan batch row: %w", err)
			}

			inspectBatchRow(
				id,
				domain.BatchStateName(state),
				committedAt,
				rolledBackAt,
				childRows,
				report,
			)

			return nil
		},
	)
}

func inspectBatchRow(
	id string,
	state domain.BatchStateName,
	committedAt, rolledBackAt string,
	childRows int,
	report *ledger.VaultIntegrityReport,
) {
	if state == domain.BatchStateCommitted && committedAt == "" {
		report.Errors = append(report.Errors, ledger.IntegrityIssue{
			Code:       ledger.CodeBatchTimestampMissing,
			EntityType: entityImportBatch,
			EntityID:   id,
			Message:    fmt.Sprintf("committed batch %s is missing committed_at", id),
		})
	}

	if state == domain.BatchStateRolledBack {
		if rolledBackAt == "" {
			report.Errors = append(report.Errors, ledger.IntegrityIssue{
				Code:       ledger.CodeBatchTimestampMissing,
				EntityType: entityImportBatch,
				EntityID:   id,
				Message:    fmt.Sprintf("rolled_back batch %s is missing rolled_back_at", id),
			})
		}

		if childRows > 0 {
			report.Errors = append(report.Errors, ledger.IntegrityIssue{
				Code:       ledger.CodeRolledBackBatchHasRows,
				EntityType: entityImportBatch,
				EntityID:   id,
				Message: fmt.Sprintf(
					"rolled_back batch %s still has %d canonical rows",
					id,
					childRows,
				),
			})
		}
	}
}

const statementDriftQuery = `
SELECT
	s.id,
	s.opening_balance_cents,
	s.closing_balance_cents,
	COALESCE(SUM(t.amount_cents), 0),
 CASE WHEN b.source_format = 'json_v1' AND json_valid(CAST(a.raw_bytes AS TEXT))
 THEN json_extract(CAST(a.raw_bytes AS TEXT), '$.payload.market_change_amount') END
FROM statements s
JOIN import_batches b ON b.id = s.batch_id
LEFT JOIN raw_artifacts a ON a.sha256 = b.artifact_sha256
LEFT JOIN transactions t ON t.statement_id = s.id
WHERE b.state = ?
  AND s.opening_balance_cents IS NOT NULL
  AND s.closing_balance_cents IS NOT NULL
GROUP BY s.id, s.opening_balance_cents, s.closing_balance_cents
ORDER BY s.id`

func checkStatementPostImportDrift(
	ctx context.Context,
	db *sql.DB,
	report *ledger.VaultIntegrityReport,
) error {
	return scanIntegrityRows(
		ctx,
		db,
		"statements for drift integrity",
		statementDriftQuery,
		[]any{string(domain.BatchStateCommitted)},
		func(s rowScanner) error {
			var (
				id         string
				opening    int64
				closing    int64
				txSum      int64
				marketText sql.NullString
			)

			if err := s.Scan(&id, &opening, &closing, &txSum, &marketText); err != nil {
				return fmt.Errorf("scan statement row: %w", err)
			}

			var market domain.Money

			if marketText.Valid {
				parsed, err := domain.ParseMoney(marketText.String)
				if err != nil {
					return fmt.Errorf("statement %s market change: %w", id, err)
				}

				market = parsed
			}

			expected := big.NewInt(opening)
			expected.Add(expected, big.NewInt(txSum))
			expected.Add(expected, big.NewInt(int64(market)))

			if expected.Cmp(big.NewInt(closing)) != 0 {
				report.Warnings = append(report.Warnings, ledger.IntegrityIssue{
					Code:       ledger.CodeStatementPostImportDrift,
					EntityType: "statement",
					EntityID:   id,
					Message: fmt.Sprintf(
						"statement %s opening(%d) + sum(tx)(%d) + market(%d) != closing(%d)",
						id,
						opening,
						txSum,
						market,
						closing,
					),
				})
			}

			return nil
		},
	)
}
