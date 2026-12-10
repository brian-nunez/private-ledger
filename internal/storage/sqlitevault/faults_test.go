package sqlitevault_test

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

type failingReadFS struct {
	base fs.FS
}

func (f failingReadFS) Open(name string) (fs.File, error) {
	if strings.HasSuffix(name, ".sql") {
		return nil, errors.New("read file boom")
	}

	return f.base.Open(name)
}

func (f failingReadFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return fs.ReadDir(f.base, name)
}

func mustBuildVault(t *testing.T, b *sqlitevault.VaultBuilder) *sqlitevault.Vault {
	t.Helper()

	v, err := b.Build()
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}

	return v
}

func TestVaultBuilderEdgeCasesAndUnopenedMethods(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	if _, err := sqlitevault.NewVaultBuilder().
		WithPath(":memory:").
		WithMigrations(nil, "migs").
		Build(); !errors.Is(err, sqlitevault.ErrInvalidConfig) {
		t.Fatalf("nil migrationsFS err = %v, want ErrInvalidConfig", err)
	}

	if _, err := sqlitevault.NewVaultBuilder().
		WithPath(":memory:").
		WithMigrations(fstest.MapFS{}, "   ").
		Build(); !errors.Is(err, sqlitevault.ErrInvalidConfig) {
		t.Fatalf("blank migrationsDir err = %v, want ErrInvalidConfig", err)
	}

	vault := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().WithPath(":memory:").WithBusyTimeoutMs(0),
	)

	if closeErr := vault.Close(); closeErr != nil {
		t.Fatalf("Close on unopened vault failed: %v", closeErr)
	}

	if txErr := vault.WithTx(ctx, func(context.Context, *sql.Tx) error {
		return nil
	}); !errors.Is(txErr, sqlitevault.ErrVaultNotOpen) {
		t.Fatalf("WithTx on unopened vault err = %v, want ErrVaultNotOpen", txErr)
	}
}

func TestVaultOpenFilesystemErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()

	blocker := filepath.Join(tmpDir, "blocker")
	if err := os.WriteFile(blocker, []byte("file"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}

	vMkdir := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().WithPath(filepath.Join(blocker, "sub", "vault.db")),
	)
	if openErr := vMkdir.Open(ctx); openErr == nil {
		t.Fatal("expected mkdir error when parent is a file")
	}

	vDir := mustBuildVault(t, sqlitevault.NewVaultBuilder().WithPath(tmpDir))
	if openErr := vDir.Open(ctx); openErr == nil {
		t.Fatal("expected error opening directory as sqlite db")
	}

	corruptPath := filepath.Join(tmpDir, "corrupt.db")
	if err := os.WriteFile(corruptPath, []byte("not a sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt db: %v", err)
	}

	vCorrupt := mustBuildVault(t, sqlitevault.NewVaultBuilder().WithPath(corruptPath))
	if openErr := vCorrupt.Open(ctx); openErr == nil {
		t.Fatal("expected error opening corrupt sqlite db")
	}
}

func TestVaultOpenCanceledAndReadOnlyErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	tmpDir := t.TempDir()

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	vCancel := mustBuildVault(t, sqlitevault.NewVaultBuilder().WithPath(":memory:"))
	if openErr := vCancel.Open(canceledCtx); openErr == nil {
		t.Fatal("expected error opening vault with canceled context")
	}

	roPath := filepath.Join(tmpDir, "readonly.db")
	if err := os.WriteFile(roPath, nil, 0o400); err != nil {
		t.Fatalf("write readonly db: %v", err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(roPath, 0o600); err != nil {
			t.Errorf("restore readonly db mode: %v", err)
		}
	})

	vReadOnly := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().WithPath("file:"+roPath+"?mode=ro"),
	)
	if openErr := vReadOnly.Open(ctx); openErr == nil {
		t.Fatal("expected error opening read-only sqlite db")
	}
}

func TestVaultWithTxAndCurrentVersionErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vault := openMemoryVault(t)

	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()

	if err := vault.WithTx(canceledCtx, func(context.Context, *sql.Tx) error {
		return nil
	}); err == nil {
		t.Fatal("expected BeginTx error on canceled context")
	}

	sentinelErr := errors.New("fn failed")

	rbErr := vault.WithTx(ctx, func(_ context.Context, tx *sql.Tx) error {
		if err := tx.Rollback(); err != nil {
			return err
		}

		return sentinelErr
	})
	if !errors.Is(rbErr, sentinelErr) || !strings.Contains(rbErr.Error(), "rollback failed") {
		t.Fatalf("expected rollback failed wrapping sentinel, got %v", rbErr)
	}

	commitErr := vault.WithTx(ctx, func(_ context.Context, tx *sql.Tx) error {
		return tx.Rollback()
	})
	if commitErr == nil || !strings.Contains(commitErr.Error(), "commit transaction") {
		t.Fatalf("expected commit transaction error, got %v", commitErr)
	}

	if _, err := vault.DB().ExecContext(ctx, "DROP TABLE schema_migrations"); err != nil {
		t.Fatalf("drop schema_migrations: %v", err)
	}

	if _, err := vault.CurrentVersion(ctx); err == nil {
		t.Fatal("expected CurrentVersion error after dropping schema_migrations")
	}
}

func TestVaultEmptyMigrationsSet(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	emptyMigs := fstest.MapFS{
		"migs/README.txt":  &fstest.MapFile{Data: []byte("ignore me")},
		"migs/subdir/x.go": &fstest.MapFile{Data: []byte("package x")},
	}

	vEmpty := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().WithPath(":memory:").WithMigrations(emptyMigs, "migs"),
	)
	if openErr := vEmpty.Open(ctx); openErr != nil {
		t.Fatalf("Open empty migs failed: %v", openErr)
	}

	t.Cleanup(func() {
		if closeErr := vEmpty.Close(); closeErr != nil {
			t.Errorf("Close empty migs: %v", closeErr)
		}
	})

	if ver, verErr := vEmpty.CurrentVersion(ctx); verErr != nil || ver != 0 {
		t.Fatalf("empty migs CurrentVersion = (%d, %v), want (0, nil)", ver, verErr)
	}
}

func TestVaultMigrationLoadingErrors(t *testing.T) {
	t.Parallel()

	badCases := []struct {
		name    string
		fsys    fs.FS
		dir     string
		wantErr error
	}{
		{
			name: "missing dir",
			fsys: fstest.MapFS{},
			dir:  "missing",
		},
		{
			name: "missing underscore prefix",
			fsys: fstest.MapFS{
				"migs/0001.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			dir:     "migs",
			wantErr: sqlitevault.ErrInvalidMigration,
		},
		{
			name: "empty version prefix",
			fsys: fstest.MapFS{
				"migs/_init.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			dir:     "migs",
			wantErr: sqlitevault.ErrInvalidMigration,
		},
		{
			name: "non-numeric version",
			fsys: fstest.MapFS{
				"migs/abc_init.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			dir:     "migs",
			wantErr: sqlitevault.ErrInvalidMigration,
		},
		{
			name: "zero version",
			fsys: fstest.MapFS{
				"migs/0000_zero.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			dir:     "migs",
			wantErr: sqlitevault.ErrInvalidMigration,
		},
		{
			name: "duplicate version",
			fsys: fstest.MapFS{
				"migs/0001_a.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
				"migs/1_b.sql":    &fstest.MapFile{Data: []byte("SELECT 1;")},
			},
			dir:     "migs",
			wantErr: sqlitevault.ErrInvalidMigration,
		},
		{
			name: "unreadable migration file",
			fsys: failingReadFS{
				base: fstest.MapFS{
					"migs/0001_init.sql": &fstest.MapFile{Data: []byte("SELECT 1;")},
				},
			},
			dir: "migs",
		},
	}

	for _, tc := range badCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			v := mustBuildVault(
				t,
				sqlitevault.NewVaultBuilder().WithPath(":memory:").WithMigrations(tc.fsys, tc.dir),
			)

			openErr := v.Open(t.Context())
			if openErr == nil {
				t.Fatal("expected Open error, got nil")
			}

			if tc.wantErr != nil && !errors.Is(openErr, tc.wantErr) {
				t.Fatalf("Open err = %v, want %v", openErr, tc.wantErr)
			}
		})
	}
}

func TestVaultUnappliedEarlierMigrationFails(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	dbPath := filepath.Join(t.TempDir(), "gap.db")
	migsV2Only := fstest.MapFS{
		"migs/0002_init.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY);"),
		},
	}

	v := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().WithPath(dbPath).WithMigrations(migsV2Only, "migs"),
	)
	if openErr := v.Open(ctx); openErr != nil {
		t.Fatalf("Open v2 only: %v", openErr)
	}

	if closeErr := v.Close(); closeErr != nil {
		t.Fatalf("Close: %v", closeErr)
	}

	migsWithGap := fstest.MapFS{
		"migs/0001_early.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY);"),
		},
		"migs/0002_init.sql": migsV2Only["migs/0002_init.sql"],
	}

	vGap := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().WithPath(dbPath).WithMigrations(migsWithGap, "migs"),
	)
	if openErr := vGap.Open(ctx); !errors.Is(openErr, sqlitevault.ErrInvalidMigration) {
		t.Fatalf("gap Open err = %v, want ErrInvalidMigration", openErr)
	}
}

func TestVaultDefaultBackupDirAndBackupFailures(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "default_bak.db")

	migsV1 := fstest.MapFS{
		"migs/0001_init.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE notes (id TEXT PRIMARY KEY, body TEXT NOT NULL);"),
		},
	}

	seedV1Vault(t, dbPath, "", migsV1)

	migsV2 := fstest.MapFS{
		"migs/0001_init.sql": migsV1["migs/0001_init.sql"],
		"migs/0002_two.sql": &fstest.MapFile{
			Data: []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY);"),
		},
	}

	blockerFile := filepath.Join(dir, "not_a_dir")
	if err := os.WriteFile(blockerFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("write blocker: %v", err)
	}

	vBadDir := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().
			WithPath(dbPath).
			WithBackupDir(blockerFile).
			WithMigrations(migsV2, "migs"),
	)
	if openErr := vBadDir.Open(t.Context()); openErr == nil {
		t.Fatal("expected error creating backup dir over regular file")
	}

	roDir := filepath.Join(dir, "ro_backups")
	if err := os.MkdirAll(roDir, 0o500); err != nil {
		t.Fatalf("mkdir roDir: %v", err)
	}

	t.Cleanup(func() {
		if err := os.Chmod(roDir, 0o700); err != nil {
			t.Errorf("restore roDir mode: %v", err)
		}
	})

	vRoDir := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().
			WithPath(dbPath).
			WithBackupDir(roDir).
			WithMigrations(migsV2, "migs"),
	)
	if openErr := vRoDir.Open(t.Context()); openErr == nil {
		t.Fatal("expected VACUUM INTO error on read-only backup dir")
	}

	vDefault := mustBuildVault(
		t,
		sqlitevault.NewVaultBuilder().WithPath(dbPath).WithMigrations(migsV2, "migs"),
	)
	if openErr := vDefault.Open(t.Context()); openErr != nil {
		t.Fatalf("Open default backup dir: %v", openErr)
	}

	t.Cleanup(func() {
		if closeErr := vDefault.Close(); closeErr != nil {
			t.Errorf("Close default backup: %v", closeErr)
		}
	})

	matches, globErr := filepath.Glob(filepath.Join(dir, "default_bak.bak.v1.*.db"))
	if globErr != nil || len(matches) != 1 {
		t.Fatalf("expected 1 backup in db dir, got %v (err=%v)", matches, globErr)
	}
}

func TestVaultMigrationExecutionAndRollbackFaults(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		sql         string
		wantContain string
		notContain  string
	}{
		{
			name:        "bad sql normal rollback",
			sql:         "INVALID SQL;",
			wantContain: "execute migration 1",
			notContain:  "rollback migration",
		},
		{
			name:        "bad sql with failed rollback",
			sql:         "ROLLBACK; INVALID SQL;",
			wantContain: "rollback migration 1",
		},
		{
			name: "record migration blocked with normal rollback",
			sql: `CREATE TRIGGER block_mig BEFORE INSERT ON schema_migrations
			      BEGIN SELECT RAISE(ABORT, 'blocked'); END;`,
			wantContain: "record migration 1",
			notContain:  "rollback migration",
		},
		{
			name: "record migration blocked with failed rollback",
			sql: `CREATE TRIGGER block_mig BEFORE INSERT ON schema_migrations
			      BEGIN SELECT RAISE(ABORT, 'blocked'); END;
			      COMMIT;`,
			wantContain: "rollback migration 1",
		},
		{
			name:        "commit fails after migration rolls back tx",
			sql:         "ROLLBACK;",
			wantContain: "commit migration 1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			migs := fstest.MapFS{
				"migs/0001_fault.sql": &fstest.MapFile{Data: []byte(tc.sql)},
			}

			v := mustBuildVault(
				t,
				sqlitevault.NewVaultBuilder().WithPath(":memory:").WithMigrations(migs, "migs"),
			)

			openErr := v.Open(t.Context())
			if openErr == nil {
				t.Fatal("expected Open error, got nil")
			}

			if !strings.Contains(openErr.Error(), tc.wantContain) {
				t.Fatalf("Open err = %q, want substring %q", openErr.Error(), tc.wantContain)
			}

			if tc.notContain != "" && strings.Contains(openErr.Error(), tc.notContain) {
				t.Fatalf("Open err = %q, must not contain %q", openErr.Error(), tc.notContain)
			}
		})
	}
}

func TestVaultCorruptedSchemaMigrationsTable(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	dbPath := filepath.Join(t.TempDir(), "bad_schema_migs.db")
	execRawSQL(
		t,
		dbPath,
		"CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, checksum TEXT NOT NULL)",
		"INSERT INTO schema_migrations (version, checksum) VALUES ('not-an-int', 'abc')",
	)

	v := mustBuildVault(t, sqlitevault.NewVaultBuilder().WithPath(dbPath))
	if openErr := v.Open(ctx); openErr == nil ||
		!strings.Contains(openErr.Error(), "scan applied migration") {
		t.Fatalf("expected scan applied migration error, got %v", openErr)
	}

	dbPath2 := filepath.Join(t.TempDir(), "bad_schema_migs2.db")
	execRawSQL(t, dbPath2, "CREATE TABLE schema_migrations (id INTEGER PRIMARY KEY)")

	v2 := mustBuildVault(t, sqlitevault.NewVaultBuilder().WithPath(dbPath2))
	if openErr := v2.Open(ctx); openErr == nil ||
		!strings.Contains(openErr.Error(), "query applied migrations") {
		t.Fatalf("expected query applied migrations error, got %v", openErr)
	}
}

func execRawSQL(t *testing.T, dbPath string, stmts ...string) {
	t.Helper()

	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}

	for _, stmt := range stmts {
		if _, execErr := rawDB.ExecContext(t.Context(), stmt); execErr != nil {
			t.Fatalf("exec %q: %v", stmt, execErr)
		}
	}

	if closeErr := rawDB.Close(); closeErr != nil {
		t.Fatalf("close rawDB: %v", closeErr)
	}
}
