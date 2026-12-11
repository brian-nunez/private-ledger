package sqlitevault

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// StorageIntegrityIssue describes a single storage-layer integrity problem.
type StorageIntegrityIssue struct {
	Code       string
	EntityType string
	EntityID   string
	Message    string
}

// StorageIntegrityReport summarizes read-only SQLite storage integrity checks.
type StorageIntegrityReport struct {
	ChecksRun []string
	Errors    []StorageIntegrityIssue
}

const (
	// CodeSQLiteIntegrity indicates PRAGMA integrity_check did not return "ok".
	CodeSQLiteIntegrity = "sqlite_integrity"
	// CodeForeignKeyViolation indicates PRAGMA foreign_key_check found a violation.
	CodeForeignKeyViolation = "foreign_key_violation"
	// CodeMigrationChecksumMismatch indicates schema_migrations differs from embedded SQL.
	CodeMigrationChecksumMismatch = "migration_checksum_mismatch"
)

// CheckIntegrity runs read-only SQLite integrity, foreign-key, and migration
// checksum checks against the open vault without mutating data.
func (v *Vault) CheckIntegrity(ctx context.Context) (StorageIntegrityReport, error) {
	if v.db == nil {
		return StorageIntegrityReport{}, ErrVaultNotOpen
	}

	report := StorageIntegrityReport{
		ChecksRun: []string{"sqlite_integrity", "foreign_key_check", "migration_checksums"},
		Errors:    nil,
	}

	if err := collectSQLiteIntegrityIssues(ctx, v.db, &report); err != nil {
		return StorageIntegrityReport{}, err
	}

	if err := collectForeignKeyIssues(ctx, v.db, &report); err != nil {
		return StorageIntegrityReport{}, err
	}

	if err := v.collectMigrationChecksumIssues(ctx, &report); err != nil {
		return StorageIntegrityReport{}, err
	}

	return report, nil
}

func collectSQLiteIntegrityIssues(
	ctx context.Context,
	db *sql.DB,
	report *StorageIntegrityReport,
) error {
	rows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("query integrity_check: %w", err)
	}

	defer func() {
		_ = rows.Close()
	}()

	var messages []string

	for rows.Next() {
		var msg string
		if scanErr := rows.Scan(&msg); scanErr != nil {
			return fmt.Errorf("scan integrity_check: %w", scanErr)
		}

		messages = append(messages, msg)
	}

	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("iterate integrity_check: %w", rowsErr)
	}

	if len(messages) != 1 || messages[0] != sqliteOKResult {
		report.Errors = append(report.Errors, StorageIntegrityIssue{
			Code:       CodeSQLiteIntegrity,
			EntityType: "sqlite",
			EntityID:   "database",
			Message:    strings.Join(messages, "; "),
		})
	}

	return nil
}

func collectForeignKeyIssues(
	ctx context.Context,
	db *sql.DB,
	report *StorageIntegrityReport,
) error {
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("query foreign_key_check: %w", err)
	}

	defer func() {
		_ = rows.Close()
	}()

	for rows.Next() {
		var (
			table  string
			rowid  sql.NullInt64
			parent string
			fkid   int
		)

		if scanErr := rows.Scan(&table, &rowid, &parent, &fkid); scanErr != nil {
			return fmt.Errorf("scan foreign_key_check: %w", scanErr)
		}

		report.Errors = append(report.Errors, StorageIntegrityIssue{
			Code:       CodeForeignKeyViolation,
			EntityType: table,
			EntityID:   fmt.Sprintf("rowid:%d", rowid.Int64),
			Message: fmt.Sprintf(
				"foreign key violation in %s (rowid=%d, parent=%s, fkid=%d)",
				table,
				rowid.Int64,
				parent,
				fkid,
			),
		})
	}

	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("iterate foreign_key_check: %w", rowsErr)
	}

	return nil
}

func (v *Vault) collectMigrationChecksumIssues(
	ctx context.Context,
	report *StorageIntegrityReport,
) error {
	migs, err := loadMigrations(v.migrationsFS, v.migrationsDir)
	if err != nil {
		return err
	}

	applied, err := loadAppliedChecksums(ctx, v.db)
	if err != nil {
		return err
	}

	known := make(map[int]string, len(migs))
	for _, mig := range migs {
		known[mig.version] = mig.checksum
	}

	for version, recorded := range applied {
		expected, ok := known[version]
		if !ok || expected != recorded {
			report.Errors = append(report.Errors, StorageIntegrityIssue{
				Code:       CodeMigrationChecksumMismatch,
				EntityType: "schema_migrations",
				EntityID:   fmt.Sprintf("v%d", version),
				Message: fmt.Sprintf(
					"migration v%d checksum mismatch (recorded=%s expected=%s)",
					version,
					recorded,
					expected,
				),
			})
		}
	}

	return nil
}
