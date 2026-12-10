package sqlitevault

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type migration struct {
	version  int
	name     string
	sql      string
	checksum string
}

const (
	backupTimeLayout = "20060102T150405.000000000Z"
	createMigTable   = `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    INTEGER PRIMARY KEY,
		checksum   TEXT NOT NULL,
		applied_at TEXT NOT NULL
	)`
)

var backupSeq atomic.Uint64

func (v *Vault) applyMigrations(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, createMigTable); err != nil {
		return fmt.Errorf("ensure schema_migrations table: %w", err)
	}

	migs, err := loadMigrations(v.migrationsFS, v.migrationsDir)
	if err != nil {
		return err
	}

	applied, err := loadAppliedChecksums(ctx, db)
	if err != nil {
		return err
	}

	currentVersion, pending, err := planMigrations(migs, applied)
	if err != nil {
		return err
	}

	if len(pending) == 0 {
		return nil
	}

	if currentVersion > 0 && !isMemoryPath(v.path) {
		if backupErr := v.createPreMigrationBackup(ctx, db, currentVersion); backupErr != nil {
			return backupErr
		}
	}

	for _, mig := range pending {
		if migErr := applySingleMigration(ctx, db, mig); migErr != nil {
			return migErr
		}
	}

	return nil
}

func (v *Vault) createPreMigrationBackup(
	ctx context.Context,
	db *sql.DB,
	fromVersion int,
) error {
	if _, err := db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("checkpoint WAL before backup: %w", err)
	}

	backupDir := v.backupDir
	if backupDir == "" {
		backupDir = filepath.Dir(v.path)
	}

	if err := os.MkdirAll(backupDir, dirPerms); err != nil {
		return fmt.Errorf("create backup directory: %w", err)
	}

	ext := filepath.Ext(v.path)
	base := strings.TrimSuffix(filepath.Base(v.path), ext)
	stamp := time.Now().UTC().Format(backupTimeLayout)
	seq := backupSeq.Add(1)
	backupName := fmt.Sprintf("%s.bak.v%d.%s-%d.db", base, fromVersion, stamp, seq)
	backupPath := filepath.Join(backupDir, backupName)

	if _, err := db.ExecContext(ctx, "VACUUM INTO ?", backupPath); err != nil {
		return fmt.Errorf("vacuum vault backup to %s: %w", backupPath, err)
	}

	if err := os.Chmod(backupPath, filePerms); err != nil {
		return fmt.Errorf("chmod vault backup: %w", err)
	}

	return nil
}

func loadMigrations(migrationsFS fs.FS, dir string) ([]migration, error) {
	entries, err := fs.ReadDir(migrationsFS, dir)
	if err != nil {
		return nil, fmt.Errorf("read migrations directory %q: %w", dir, err)
	}

	migs := make([]migration, 0, len(entries))
	seen := make(map[int]string, len(entries))

	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}

		version, parseErr := parseMigrationVersion(entry.Name())
		if parseErr != nil {
			return nil, parseErr
		}

		if prev, exists := seen[version]; exists {
			return nil, fmt.Errorf(
				"duplicate migration version %d (%s and %s): %w",
				version,
				prev,
				entry.Name(),
				ErrInvalidMigration,
			)
		}

		seen[version] = entry.Name()

		raw, readErr := fs.ReadFile(migrationsFS, path.Join(dir, entry.Name()))
		if readErr != nil {
			return nil, fmt.Errorf("read migration %s: %w", entry.Name(), readErr)
		}

		sum := sha256.Sum256(raw)
		migs = append(migs, migration{
			version:  version,
			name:     entry.Name(),
			sql:      string(raw),
			checksum: hex.EncodeToString(sum[:]),
		})
	}

	slices.SortFunc(migs, func(a, b migration) int {
		return cmp.Compare(a.version, b.version)
	})

	return migs, nil
}

func parseMigrationVersion(filename string) (int, error) {
	prefix, _, ok := strings.Cut(filename, "_")
	if !ok || prefix == "" {
		return 0, fmt.Errorf(
			"migration %q missing version prefix: %w",
			filename,
			ErrInvalidMigration,
		)
	}

	version, err := strconv.Atoi(prefix)
	if err != nil || version <= 0 {
		return 0, fmt.Errorf("migration %q invalid version: %w", filename, ErrInvalidMigration)
	}

	return version, nil
}

func loadAppliedChecksums(ctx context.Context, db *sql.DB) (map[int]string, error) {
	rows, err := db.QueryContext(
		ctx,
		"SELECT version, checksum FROM schema_migrations ORDER BY version",
	)
	if err != nil {
		return nil, fmt.Errorf("query applied migrations: %w", err)
	}
	defer func() {
		_ = rows.Close()
	}()

	applied := make(map[int]string)

	for rows.Next() {
		var (
			version  int
			checksum string
		)

		if scanErr := rows.Scan(&version, &checksum); scanErr != nil {
			return nil, fmt.Errorf("scan applied migration: %w", scanErr)
		}

		applied[version] = checksum
	}

	if rowsErr := rows.Err(); rowsErr != nil {
		return nil, fmt.Errorf("iterate applied migrations: %w", rowsErr)
	}

	return applied, nil
}

func planMigrations(migs []migration, applied map[int]string) (int, []migration, error) {
	currentVersion := 0
	for ver := range applied {
		currentVersion = max(currentVersion, ver)
	}

	maxKnownVersion := 0
	if len(migs) > 0 {
		maxKnownVersion = migs[len(migs)-1].version
	}

	if currentVersion > maxKnownVersion {
		return 0, nil, fmt.Errorf(
			"database schema version %d exceeds supported version %d: %w",
			currentVersion,
			maxKnownVersion,
			ErrSchemaVersionAhead,
		)
	}

	var pending []migration

	for _, mig := range migs {
		if recorded, ok := applied[mig.version]; ok {
			if recorded != mig.checksum {
				return 0, nil, fmt.Errorf(
					"migration %d (%s) checksum %s != recorded %s: %w",
					mig.version,
					mig.name,
					mig.checksum,
					recorded,
					ErrMigrationChecksumMismatch,
				)
			}

			continue
		}

		if cmp.Compare(mig.version, currentVersion) == -1 {
			return 0, nil, fmt.Errorf(
				"unapplied migration %d precedes current version %d: %w",
				mig.version,
				currentVersion,
				ErrInvalidMigration,
			)
		}

		pending = append(pending, mig)
	}

	return currentVersion, pending, nil
}

func applySingleMigration(ctx context.Context, db *sql.DB, mig migration) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin migration %d tx: %w", mig.version, err)
	}

	if _, execErr := tx.ExecContext(ctx, mig.sql); execErr != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("rollback migration %d (%w) after: %w", mig.version, rbErr, execErr)
		}

		return fmt.Errorf("execute migration %d (%s): %w", mig.version, mig.name, execErr)
	}

	appliedAt := time.Now().UTC().Format(time.RFC3339)

	const insertSQL = "INSERT INTO schema_migrations (version, checksum, applied_at) VALUES (?, ?, ?)"
	if _, execErr := tx.ExecContext(
		ctx,
		insertSQL,
		mig.version,
		mig.checksum,
		appliedAt,
	); execErr != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("rollback migration %d (%w) after: %w", mig.version, rbErr, execErr)
		}

		return fmt.Errorf("record migration %d: %w", mig.version, execErr)
	}

	if commitErr := tx.Commit(); commitErr != nil {
		return fmt.Errorf("commit migration %d: %w", mig.version, commitErr)
	}

	return nil
}

func queryCurrentVersion(ctx context.Context, db *sql.DB) (int, error) {
	var version int

	row := db.QueryRowContext(ctx, "SELECT COALESCE(MAX(version), 0) FROM schema_migrations")
	if err := row.Scan(&version); err != nil {
		return 0, fmt.Errorf("query current schema version: %w", err)
	}

	return version, nil
}
