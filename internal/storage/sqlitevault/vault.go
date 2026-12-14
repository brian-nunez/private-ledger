// Package sqlitevault manages the local SQLite database connection, PRAGMA
// configuration, forward-only checksum-verified migrations, and pre-migration
// vault backups.
package sqlitevault

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"modernc.org/sqlite"
)

// VaultBuilder constructs a configured Vault using the Builder pattern.
type VaultBuilder struct {
	path          string
	backupDir     string
	busyTimeoutMs int
	migrationsFS  fs.FS
	migrationsDir string
}

// Vault encapsulates a single local SQLite database file and its migration
// lifecycle.
type Vault struct {
	path          string
	backupDir     string
	busyTimeoutMs int
	migrationsFS  fs.FS
	migrationsDir string
	lock          *os.File
	db            *sql.DB
}

type pragmaConnector struct {
	base          driver.Connector
	busyTimeoutMs int
}

const (
	defaultBusyTimeoutMs = 5000
	defaultMigrationsDir = "migrations"
	memoryPath           = ":memory:"
	dirPerms             = 0o750
	filePerms            = 0o600
)

var (
	// ErrInvalidConfig indicates an invalid VaultBuilder configuration.
	ErrInvalidConfig = errors.New("invalid vault configuration")
	// ErrVaultNotOpen indicates an operation requires an open Vault.
	ErrVaultNotOpen = errors.New("vault is not open")
	// ErrMigrationChecksumMismatch indicates an applied migration's SQL changed.
	ErrMigrationChecksumMismatch = errors.New("migration checksum mismatch")
	// ErrInvalidMigration indicates a malformed migration filename or version.
	ErrInvalidMigration = errors.New("invalid migration")
	// ErrSchemaVersionAhead indicates the database was migrated by a newer binary.
	ErrSchemaVersionAhead = errors.New("database schema version is ahead of binary")
	// ErrDestinationExists indicates a backup destination file already exists.
	ErrDestinationExists = errors.New("backup destination already exists")
	// ErrCorruptVault indicates a vault failed SQLite integrity or foreign-key checks.
	ErrCorruptVault = errors.New("vault integrity check failed")

	//go:embed migrations/*.sql
	embeddedMigrations embed.FS
)

// NewVaultBuilder returns a VaultBuilder initialized with safe defaults.
func NewVaultBuilder() *VaultBuilder {
	return &VaultBuilder{
		path:          "",
		backupDir:     "",
		busyTimeoutMs: defaultBusyTimeoutMs,
		migrationsFS:  embeddedMigrations,
		migrationsDir: defaultMigrationsDir,
	}
}

// WithPath sets the SQLite database file path or ":memory:".
func (b *VaultBuilder) WithPath(path string) *VaultBuilder {
	b.path = strings.TrimSpace(path)

	return b
}

// WithBackupDir sets the directory where pre-migration backups are written.
func (b *VaultBuilder) WithBackupDir(dir string) *VaultBuilder {
	b.backupDir = strings.TrimSpace(dir)

	return b
}

// WithBusyTimeoutMs sets SQLite's busy_timeout pragma in milliseconds.
func (b *VaultBuilder) WithBusyTimeoutMs(ms int) *VaultBuilder {
	b.busyTimeoutMs = ms

	return b
}

// WithMigrations overrides the migration filesystem and directory used during
// Open. Callers normally rely on the embedded migrations.
func (b *VaultBuilder) WithMigrations(migrationsFS fs.FS, dir string) *VaultBuilder {
	b.migrationsFS = migrationsFS
	b.migrationsDir = dir

	return b
}

// Build validates the builder settings and returns an unopened Vault.
func (b *VaultBuilder) Build() (*Vault, error) {
	if b.path == "" {
		return nil, fmt.Errorf("vault path is required: %w", ErrInvalidConfig)
	}

	if b.busyTimeoutMs < 0 {
		return nil, fmt.Errorf("busy timeout must be non-negative: %w", ErrInvalidConfig)
	}

	if b.migrationsFS == nil || strings.TrimSpace(b.migrationsDir) == "" {
		return nil, fmt.Errorf("migrations source is required: %w", ErrInvalidConfig)
	}

	return &Vault{
		path:          b.path,
		backupDir:     b.backupDir,
		busyTimeoutMs: b.busyTimeoutMs,
		migrationsFS:  b.migrationsFS,
		migrationsDir: b.migrationsDir,
		lock:          nil,
		db:            nil,
	}, nil
}

// Open opens the SQLite vault, applies required PRAGMAs, and runs pending
// forward-only migrations.
func (v *Vault) Open(ctx context.Context) error {
	if v.db != nil {
		return nil
	}

	if !isMemoryPath(v.path) {
		parent := filepath.Dir(v.path)
		if err := os.MkdirAll(parent, dirPerms); err != nil {
			return fmt.Errorf("create vault directory: %w", err)
		}
	}

	baseConnector, err := sqlite.NewConnector(v.path)
	if err != nil {
		return fmt.Errorf("create sqlite connector: %w", err)
	}

	if !isMemoryPath(v.path) {
		v.lock, err = acquireVaultLock(v.path, false)
		if err != nil {
			return err
		}

		defer func() {
			if v.db == nil {
				releaseVaultLock(v.lock)
				v.lock = nil
			}
		}()
	}

	connector := &pragmaConnector{
		base:          baseConnector,
		busyTimeoutMs: v.busyTimeoutMs,
	}

	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)

	if err = v.configureDatabasePragmas(ctx, db); err != nil {
		_ = db.Close()

		return err
	}

	if err = v.applyMigrations(ctx, db); err != nil {
		_ = db.Close()

		return err
	}

	v.db = db

	return nil
}

// Close closes the underlying SQLite database connection.
func (v *Vault) Close() error {
	if v.db == nil {
		return nil
	}

	err := v.db.Close()
	releaseVaultLock(v.lock)
	v.lock = nil
	v.db = nil

	if err != nil {
		return fmt.Errorf("close sqlite vault: %w", err)
	}

	return nil
}

// DB returns the underlying *sql.DB handle, or nil if the vault is closed.
func (v *Vault) DB() *sql.DB {
	return v.db
}

// Path returns the configured database path.
func (v *Vault) Path() string {
	return v.path
}

// BackupDir returns the configured backup directory path.
func (v *Vault) BackupDir() string {
	return v.backupDir
}

// CurrentVersion returns the highest applied migration version, or 0 if none.
func (v *Vault) CurrentVersion(ctx context.Context) (int, error) {
	if v.db == nil {
		return 0, ErrVaultNotOpen
	}

	return queryCurrentVersion(ctx, v.db)
}

// WithTx executes fn inside a single SQLite transaction, committing on nil
// error and rolling back otherwise.
func (v *Vault) WithTx(
	ctx context.Context,
	fn func(ctx context.Context, tx *sql.Tx) error,
) error {
	if v.db == nil {
		return ErrVaultNotOpen
	}

	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin transaction: %w", err)
	}

	if err = fn(ctx, tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("rollback failed (%w) after: %w", rbErr, err)
		}

		return err
	}

	if err = tx.Commit(); err != nil {
		return fmt.Errorf("commit transaction: %w", err)
	}

	return nil
}

func (c *pragmaConnector) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.base.Connect(ctx)
	if err != nil {
		return nil, fmt.Errorf("open sqlite connection: %w", err)
	}

	execer, ok := conn.(driver.ExecerContext)
	if !ok {
		_ = conn.Close()

		return nil, fmt.Errorf("sqlite connection lacks ExecerContext: %w", ErrInvalidConfig)
	}

	if _, err = execer.ExecContext(ctx, "PRAGMA foreign_keys = ON", nil); err != nil {
		_ = conn.Close()

		return nil, fmt.Errorf("enable foreign_keys pragma: %w", err)
	}

	busyPragma := fmt.Sprintf("PRAGMA busy_timeout = %d", c.busyTimeoutMs)
	if _, err = execer.ExecContext(ctx, busyPragma, nil); err != nil {
		_ = conn.Close()

		return nil, fmt.Errorf("set busy_timeout pragma: %w", err)
	}

	return conn, nil
}

func (c *pragmaConnector) Driver() driver.Driver {
	return c.base.Driver()
}

func (v *Vault) configureDatabasePragmas(ctx context.Context, db *sql.DB) error {
	if err := db.PingContext(ctx); err != nil {
		return fmt.Errorf("ping sqlite vault: %w", err)
	}

	if !isMemoryPath(v.path) {
		if _, err := db.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
			return fmt.Errorf("enable WAL journal mode: %w", err)
		}
	}

	return nil
}

func isMemoryPath(path string) bool {
	return path == memoryPath || strings.HasPrefix(path, "file::memory:")
}
