package sqlitevault_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func openMemoryVault(t *testing.T) *sqlitevault.Vault {
	t.Helper()

	vault, err := sqlitevault.NewVaultBuilder().WithPath(":memory:").Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	if openErr := vault.Open(t.Context()); openErr != nil {
		t.Fatalf("Open failed: %v", openErr)
	}

	t.Cleanup(func() {
		if closeErr := vault.Close(); closeErr != nil {
			t.Errorf("Close failed: %v", closeErr)
		}
	})

	return vault
}

func queryInt(t *testing.T, db *sql.DB, query string) int {
	t.Helper()

	var val int
	if err := db.QueryRowContext(t.Context(), query).Scan(&val); err != nil {
		t.Fatalf("query %q: %v", query, err)
	}

	return val
}

func assertOpenIdempotentAndNoInitialBackups(
	t *testing.T,
	vault *sqlitevault.Vault,
	dbPath string,
) {
	t.Helper()

	if openErr := vault.Open(t.Context()); openErr != nil {
		t.Fatalf("second Open failed: %v", openErr)
	}

	if vault.DB().Driver() == nil {
		t.Fatal("Driver() returned nil")
	}

	initialBackups, globErr := filepath.Glob(filepath.Join(filepath.Dir(dbPath), "*.bak.*"))
	if globErr != nil || len(initialBackups) != 0 {
		t.Fatalf("unexpected backups on fresh vault: %v (err=%v)", initialBackups, globErr)
	}
}

func TestVaultBuilderValidation(t *testing.T) {
	t.Parallel()

	if _, err := sqlitevault.NewVaultBuilder().
		Build(); !errors.Is(
		err,
		sqlitevault.ErrInvalidConfig,
	) {
		t.Fatalf("empty path err = %v, want ErrInvalidConfig", err)
	}

	_, err := sqlitevault.NewVaultBuilder().
		WithPath(":memory:").
		WithBusyTimeoutMs(-1).
		Build()
	if !errors.Is(err, sqlitevault.ErrInvalidConfig) {
		t.Fatalf("negative busy timeout err = %v, want ErrInvalidConfig", err)
	}
}

func TestVaultOpenMigrateAndReopen(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "ledger.db")

	vault, err := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithBusyTimeoutMs(2500).
		Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	if vault.Path() != dbPath {
		t.Fatalf("Path() = %q, want %q", vault.Path(), dbPath)
	}

	if _, verErr := vault.CurrentVersion(ctx); !errors.Is(verErr, sqlitevault.ErrVaultNotOpen) {
		t.Fatalf("CurrentVersion before Open = %v, want ErrVaultNotOpen", verErr)
	}

	if openErr := vault.Open(ctx); openErr != nil {
		t.Fatalf("Open failed: %v", openErr)
	}

	assertOpenIdempotentAndNoInitialBackups(t, vault, dbPath)

	ver, verErr := vault.CurrentVersion(ctx)
	if verErr != nil || ver != 5 {
		t.Fatalf("CurrentVersion = (%d, %v), want (5, nil)", ver, verErr)
	}

	flowCount := queryInt(t, vault.DB(), "SELECT COUNT(id) FROM flow_types WHERE is_preset = 1")
	bucketCount := queryInt(t, vault.DB(), "SELECT COUNT(id) FROM buckets WHERE is_preset = 1")

	if flowCount != 4 || bucketCount != 10 {
		t.Fatalf("presets = (%d flow_types, %d buckets), want (4, 10)", flowCount, bucketCount)
	}

	if closeErr := vault.Close(); closeErr != nil {
		t.Fatalf("Close failed: %v", closeErr)
	}

	reopened, err2 := sqlitevault.NewVaultBuilder().WithPath(dbPath).Build()
	if err2 != nil {
		t.Fatalf("Build reopened failed: %v", err2)
	}

	if openErr := reopened.Open(ctx); openErr != nil {
		t.Fatalf("re-open failed: %v", openErr)
	}

	t.Cleanup(func() {
		if closeErr := reopened.Close(); closeErr != nil {
			t.Errorf("Close reopened failed: %v", closeErr)
		}
	})

	ver2, ver2Err := reopened.CurrentVersion(ctx)
	if ver2Err != nil || ver2 != 5 {
		t.Fatalf("re-opened CurrentVersion = (%d, %v), want (5, nil)", ver2, ver2Err)
	}
}

func TestVaultForeignKeysEnforced(t *testing.T) {
	t.Parallel()

	vault := openMemoryVault(t)

	_, fkErr := vault.DB().ExecContext(
		t.Context(),
		`INSERT INTO statements (id, account_id, batch_id, period_start, period_end, created_at)
		 VALUES ('st1', 'missing-account', 'missing-batch', '2026-11-01', '2026-11-30', '2026-12-01T00:00:00Z')`,
	)
	if fkErr == nil {
		t.Fatal("expected foreign key violation error, got nil")
	}
}

func TestVaultTransactionRollbackAndCommit(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vault := openMemoryVault(t)
	sentinelErr := errors.New("abort tx")

	txErr := vault.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			txCtx,
			`INSERT INTO buckets (id, name, is_preset) VALUES ('bkt_custom', 'Custom', 0)`,
		)
		if execErr != nil {
			return execErr
		}

		return sentinelErr
	})
	if !errors.Is(txErr, sentinelErr) || strings.Contains(txErr.Error(), "rollback failed") {
		t.Fatalf("WithTx err = %v, want bare sentinelErr", txErr)
	}

	if got := queryInt(
		t,
		vault.DB(),
		"SELECT COUNT(id) FROM buckets WHERE id = 'bkt_custom'",
	); got != 0 {
		t.Fatalf("expected rolled-back row count 0, got %d", got)
	}

	if commitErr := vault.WithTx(ctx, func(txCtx context.Context, tx *sql.Tx) error {
		_, execErr := tx.ExecContext(
			txCtx,
			`INSERT INTO buckets (id, name, is_preset) VALUES ('bkt_custom', 'Custom', 0)`,
		)

		return execErr
	}); commitErr != nil {
		t.Fatalf("commit WithTx failed: %v", commitErr)
	}

	if got := queryInt(
		t,
		vault.DB(),
		"SELECT COUNT(id) FROM buckets WHERE id = 'bkt_custom'",
	); got != 1 {
		t.Fatalf("expected committed row count 1, got %d", got)
	}
}

func TestVaultChecksumMismatchFails(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "checksum.db")

	migsV1 := fstest.MapFS{
		"migs/0001_init.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE notes (id TEXT PRIMARY KEY, body TEXT NOT NULL);"),
		},
	}

	v1, err := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithMigrations(migsV1, "migs").
		Build()
	if err != nil {
		t.Fatalf("Build v1 failed: %v", err)
	}

	if openErr := v1.Open(ctx); openErr != nil {
		t.Fatalf("Open v1 failed: %v", openErr)
	}

	if closeErr := v1.Close(); closeErr != nil {
		t.Fatalf("Close v1 failed: %v", closeErr)
	}

	migsTampered := fstest.MapFS{
		"migs/0001_init.sql": &fstest.MapFile{
			Data: []byte(
				"CREATE TABLE notes (id TEXT PRIMARY KEY, body TEXT NOT NULL, extra TEXT);",
			),
		},
	}

	vTampered, err2 := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithMigrations(migsTampered, "migs").
		Build()
	if err2 != nil {
		t.Fatalf("Build tampered failed: %v", err2)
	}

	if openErr := vTampered.Open(
		ctx,
	); !errors.Is(
		openErr,
		sqlitevault.ErrMigrationChecksumMismatch,
	) {
		t.Fatalf("tampered Open err = %v, want ErrMigrationChecksumMismatch", openErr)
	}
}

func TestVaultUpgradeCreatesPreMigrationBackup(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "personal.db")
	backupDir := filepath.Join(dir, "backups")

	migsV1 := fstest.MapFS{
		"migs/0001_init.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE notes (id TEXT PRIMARY KEY, body TEXT NOT NULL);"),
		},
	}

	seedV1Vault(t, dbPath, backupDir, migsV1)

	migsV2 := fstest.MapFS{
		"migs/0001_init.sql": migsV1["migs/0001_init.sql"],
		"migs/0002_add_tags.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE tags (id TEXT PRIMARY KEY, name TEXT NOT NULL);"),
		},
	}

	v2, err := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithBackupDir(backupDir).
		WithMigrations(migsV2, "migs").
		Build()
	if err != nil {
		t.Fatalf("Build v2 failed: %v", err)
	}

	if openErr := v2.Open(ctx); openErr != nil {
		t.Fatalf("Open v2 failed: %v", openErr)
	}

	t.Cleanup(func() {
		if closeErr := v2.Close(); closeErr != nil {
			t.Errorf("Close v2 failed: %v", closeErr)
		}
	})

	ver, verErr := v2.CurrentVersion(ctx)
	if verErr != nil || ver != 2 {
		t.Fatalf("upgraded CurrentVersion = (%d, %v), want (2, nil)", ver, verErr)
	}

	verifyBackupAtV1(t, backupDir, migsV1)
}

func seedV1Vault(t *testing.T, dbPath, backupDir string, migsV1 fstest.MapFS) {
	t.Helper()

	ctx := t.Context()

	v1, err := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithBackupDir(backupDir).
		WithMigrations(migsV1, "migs").
		Build()
	if err != nil {
		t.Fatalf("Build v1 failed: %v", err)
	}

	if openErr := v1.Open(ctx); openErr != nil {
		t.Fatalf("Open v1 failed: %v", openErr)
	}

	if _, execErr := v1.DB().ExecContext(
		ctx,
		"INSERT INTO notes (id, body) VALUES ('n1', 'hello')",
	); execErr != nil {
		t.Fatalf("insert v1 row: %v", execErr)
	}

	if closeErr := v1.Close(); closeErr != nil {
		t.Fatalf("Close v1 failed: %v", closeErr)
	}
}

func verifyBackupAtV1(t *testing.T, backupDir string, migsV1 fstest.MapFS) {
	t.Helper()

	ctx := t.Context()

	matches, err := filepath.Glob(filepath.Join(backupDir, "personal.bak.v1.*.db"))
	if err != nil {
		t.Fatalf("glob backups: %v", err)
	}

	if len(matches) != 1 || !strings.HasSuffix(matches[0], ".db") {
		t.Fatalf("expected 1 pre-migration backup file, got %v", matches)
	}

	backupVault, buildErr := sqlitevault.NewVaultBuilder().
		WithPath(matches[0]).
		WithMigrations(migsV1, "migs").
		Build()
	if buildErr != nil {
		t.Fatalf("Build backup vault failed: %v", buildErr)
	}

	if openErr := backupVault.Open(ctx); openErr != nil {
		t.Fatalf("Open backup vault failed: %v", openErr)
	}

	t.Cleanup(func() {
		if closeErr := backupVault.Close(); closeErr != nil {
			t.Errorf("Close backup vault failed: %v", closeErr)
		}
	})

	backupVer, verErr := backupVault.CurrentVersion(ctx)
	if verErr != nil || backupVer != 1 {
		t.Fatalf("backup CurrentVersion = (%d, %v), want (1, nil)", backupVer, verErr)
	}

	var body string
	if scanErr := backupVault.DB().QueryRowContext(
		ctx,
		"SELECT body FROM notes WHERE id = 'n1'",
	).Scan(&body); scanErr != nil {
		t.Fatalf("query backup row: %v", scanErr)
	}

	if body != "hello" {
		t.Fatalf("backup row body = %q, want %q", body, "hello")
	}
}

func TestVaultPragmasPersistAcrossReconnections(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "pragmas.db")

	const expectedTimeout = 3456

	vault, err := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithBusyTimeoutMs(expectedTimeout).
		Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	if openErr := vault.Open(ctx); openErr != nil {
		t.Fatalf("Open failed: %v", openErr)
	}

	assertOpenIdempotentAndNoInitialBackups(t, vault, dbPath)

	t.Cleanup(func() {
		if closeErr := vault.Close(); closeErr != nil {
			t.Errorf("Close failed: %v", closeErr)
		}
	})

	// Force database/sql to discard and open fresh connections.
	vault.DB().SetMaxIdleConns(0)
	vault.DB().SetMaxOpenConns(2)

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	if scanErr := vault.DB().
		QueryRowContext(canceledCtx, "SELECT 1").
		Scan(new(int)); scanErr == nil {
		t.Fatal("expected canceled query error")
	}

	conn1, err := vault.DB().Conn(ctx)
	if err != nil {
		t.Fatalf("Conn 1 failed: %v", err)
	}

	defer func() { _ = conn1.Close() }()

	conn2, err := vault.DB().Conn(ctx)
	if err != nil {
		t.Fatalf("Conn 2 failed: %v", err)
	}

	defer func() { _ = conn2.Close() }()

	for idx, conn := range []*sql.Conn{conn1, conn2} {
		assertConnPragmas(t, conn, idx, expectedTimeout)
	}
}

func assertConnPragmas(t *testing.T, conn *sql.Conn, idx, expectedTimeout int) {
	t.Helper()

	ctx := t.Context()

	var fk, timeout int
	if err := conn.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil {
		t.Fatalf("conn %d PRAGMA foreign_keys: %v", idx, err)
	}

	if err := conn.QueryRowContext(ctx, "PRAGMA busy_timeout").Scan(&timeout); err != nil {
		t.Fatalf("conn %d PRAGMA busy_timeout: %v", idx, err)
	}

	if fk != 1 {
		t.Fatalf("conn %d foreign_keys = %d, want 1", idx, fk)
	}

	if timeout != expectedTimeout {
		t.Fatalf("conn %d busy_timeout = %d, want %d", idx, timeout, expectedTimeout)
	}
}

func TestVaultSchemaVersionAheadFails(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "ahead.db")

	migsV1 := fstest.MapFS{
		"migs/0001_init.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE notes (id TEXT PRIMARY KEY);"),
		},
	}
	migsV2 := fstest.MapFS{
		"migs/0001_init.sql": migsV1["migs/0001_init.sql"],
		"migs/0002_tags.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE tags (id TEXT PRIMARY KEY);"),
		},
	}

	v2, err := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithMigrations(migsV2, "migs").
		Build()
	if err != nil {
		t.Fatalf("Build v2: %v", err)
	}

	if openErr := v2.Open(ctx); openErr != nil {
		t.Fatalf("Open v2: %v", openErr)
	}

	if closeErr := v2.Close(); closeErr != nil {
		t.Fatalf("Close v2: %v", closeErr)
	}

	v1, err := sqlitevault.NewVaultBuilder().
		WithPath(dbPath).
		WithMigrations(migsV1, "migs").
		Build()
	if err != nil {
		t.Fatalf("Build v1: %v", err)
	}

	if openErr := v1.Open(ctx); !errors.Is(openErr, sqlitevault.ErrSchemaVersionAhead) {
		t.Fatalf("Open older binary err = %v, want ErrSchemaVersionAhead", openErr)
	}
}

func TestVaultRapidPreMigrationBackupsDoNotCollide(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "rapid.db")
	backupDir := filepath.Join(dir, "backups")

	migsV1 := fstest.MapFS{
		"migs/0001_init.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE notes (id TEXT PRIMARY KEY, body TEXT NOT NULL);"),
		},
	}

	seedV1Vault(t, dbPath, backupDir, migsV1)

	badV2 := fstest.MapFS{
		"migs/0001_init.sql": migsV1["migs/0001_init.sql"],
		"migs/0002_bad.sql": &fstest.MapFile{
			Data: []byte("THIS IS INVALID SQL;"),
		},
	}

	for attempt := range 2 {
		v, buildErr := sqlitevault.NewVaultBuilder().
			WithPath(dbPath).
			WithBackupDir(backupDir).
			WithMigrations(badV2, "migs").
			Build()
		if buildErr != nil {
			t.Fatalf("attempt %d Build: %v", attempt, buildErr)
		}

		if openErr := v.Open(ctx); openErr == nil {
			t.Fatalf("attempt %d expected migration SQL error, got nil", attempt)
		}
	}

	matches, err := filepath.Glob(filepath.Join(backupDir, "rapid.bak.v1.*.db"))
	if err != nil {
		t.Fatalf("glob backups: %v", err)
	}

	if len(matches) != 2 {
		t.Fatalf("expected 2 distinct backup files, got %d (%v)", len(matches), matches)
	}
}
