package sqlitevault

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

type backupQueryConn struct {
	*vaultTestConn

	failExec   string
	failQuery  string
	rowsBySQL  map[string]driver.Rows
	execAction func(path string) error
}

func (c *backupQueryConn) ExecContext(
	_ context.Context,
	query string,
	args []driver.NamedValue,
) (driver.Result, error) {
	if c.execAction != nil {
		path, ok := args[0].Value.(string)
		if !ok {
			return nil, errVaultDriver
		}

		if err := c.execAction(path); err != nil {
			return nil, err
		}
	}

	if query == c.failExec {
		return nil, errVaultDriver
	}

	return driver.RowsAffected(0), nil
}

func (c *backupQueryConn) QueryContext(
	_ context.Context,
	query string,
	_ []driver.NamedValue,
) (driver.Rows, error) {
	if query == c.failQuery {
		return nil, errVaultDriver
	}

	if rows, ok := c.rowsBySQL[query]; ok {
		return rows, nil
	}

	return &staticRows{}, nil
}

type staticRows struct {
	cols   []string
	data   [][]driver.Value
	idx    int
	endErr error
}

func (r *staticRows) Columns() []string {
	if len(r.cols) == 0 {
		return []string{"col"}
	}

	return r.cols
}

func (r *staticRows) Close() error {
	return nil
}

func (r *staticRows) Next(dest []driver.Value) error {
	if r.idx >= len(r.data) {
		if r.endErr != nil {
			return r.endErr
		}

		return io.EOF
	}

	copy(dest, r.data[r.idx])
	r.idx++

	return nil
}

func openMockBackupDB(t *testing.T, conn *backupQueryConn) *sql.DB {
	t.Helper()

	db := sql.OpenDB(vaultTestConnector{conn: conn})

	t.Cleanup(func() {
		_ = db.Close()
	})

	return db
}

func restorePermCleanup(t *testing.T, path string, perm os.FileMode) {
	t.Helper()

	t.Cleanup(func() {
		if err := os.Chmod(path, perm); err != nil {
			t.Errorf("restore perms on %s: %v", path, err)
		}
	})
}

func TestBackupDirAccessor(t *testing.T) {
	t.Parallel()

	v, err := NewVaultBuilder().WithPath(":memory:").WithBackupDir("/tmp/baks").Build()
	if err != nil {
		t.Fatal(err)
	}

	if got := v.BackupDir(); got != "/tmp/baks" {
		t.Fatalf("BackupDir() = %q, want /tmp/baks", got)
	}
}

func TestBackupToErrorBranches(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")

	if err := os.WriteFile(blocker, []byte("file"), filePerms); err != nil {
		t.Fatal(err)
	}

	if err := ensureDestinationAbsent(filepath.Join(blocker, "child.db")); err == nil {
		t.Fatal("expected error when statting under regular file")
	}

	mockDB := openMockBackupDB(t, &backupQueryConn{vaultTestConn: &vaultTestConn{}})
	v := &Vault{
		path:          filepath.Join(dir, "live.db"),
		migrationsFS:  embeddedMigrations,
		migrationsDir: defaultMigrationsDir,
		db:            mockDB,
	}

	if _, err := v.BackupTo(t.Context(), filepath.Join(blocker, "sub", "out.db")); err == nil {
		t.Fatal("expected error when parent path is a file")
	}

	roDir := filepath.Join(dir, "ro")
	if err := os.MkdirAll(roDir, 0o500); err != nil {
		t.Fatal(err)
	}

	restorePermCleanup(t, roDir, dirPerms)

	if _, err := v.BackupTo(t.Context(), filepath.Join(roDir, "sub", "out.db")); err == nil {
		t.Fatal("expected MkdirAll error in read-only parent")
	}

	if _, err := v.BackupTo(t.Context(), filepath.Join(roDir, "out.db")); err == nil {
		t.Fatal("expected private staging directory creation to fail")
	}

	v.db = openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failExec:      "VACUUM INTO ?",
	})

	if _, err := v.BackupTo(t.Context(), filepath.Join(dir, "vac_fail.db")); err == nil {
		t.Fatal("expected VACUUM INTO error")
	}

	v.db = mockDB

	if _, err := v.BackupTo(t.Context(), filepath.Join(dir, "no_file.db")); err == nil {
		t.Fatal("expected Chmod error when file was not created")
	}

	corruptDest := filepath.Join(dir, "corrupt_out.db")
	v.db = openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		execAction: func(path string) error {
			return os.WriteFile(path, []byte("bad-bytes"), filePerms)
		},
	})

	if _, err := v.BackupTo(t.Context(), corruptDest); !errors.Is(err, ErrCorruptVault) {
		t.Fatalf("expected ErrCorruptVault on corrupt backup, got %v", err)
	}

	if _, statErr := os.Stat(corruptDest); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("corrupt backup was not cleaned up: %v", statErr)
	}
}

func TestVerifyBackupFileOpenerAndReadErrors(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()

	if _, err := openVerifyDB("file:vault.db?invalid=%ZZ"); err == nil {
		t.Fatal("expected openVerifyDB error on invalid URI")
	}

	readableFile := filepath.Join(dir, "readable.db")
	if err := os.WriteFile(readableFile, []byte("x"), filePerms); err != nil {
		t.Fatal(err)
	}

	if _, _, err := verifySQLiteBackupFileWithOpener(
		t.Context(),
		readableFile,
		embeddedMigrations,
		defaultMigrationsDir,
		func(string) (*sql.DB, error) { return nil, errVaultDriver },
	); !errors.Is(err, errVaultDriver) {
		t.Fatalf("expected errVaultDriver from opener, got %v", err)
	}

	unreadable := filepath.Join(dir, "unreadable.db")
	if err := os.WriteFile(unreadable, []byte("x"), 0o000); err != nil {
		t.Fatal(err)
	}

	restorePermCleanup(t, unreadable, filePerms)

	if _, _, err := verifySQLiteBackupFile(
		t.Context(),
		unreadable,
		embeddedMigrations,
		defaultMigrationsDir,
	); err == nil {
		t.Fatal("expected read error on unreadable file")
	}
}

func TestVerifyBackupDBErrorBranches(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	db1 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failExec:      "PRAGMA query_only = ON",
	})
	if _, err := verifyBackupDB(ctx, db1, embeddedMigrations, defaultMigrationsDir); err == nil {
		t.Fatal("expected query_only error")
	}

	db2 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failQuery:     "PRAGMA integrity_check",
	})
	if err := checkSQLiteIntegrity(ctx, db2); !errors.Is(err, ErrCorruptVault) {
		t.Fatalf("expected ErrCorruptVault on integrity_check query error, got %v", err)
	}

	db3 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols: []string{"integrity_check"},
				data: [][]driver.Value{{nil}},
			},
		},
	})
	if err := checkSQLiteIntegrity(ctx, db3); err == nil {
		t.Fatal("expected scan error on nil integrity_check row")
	}

	db4 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols:   []string{"integrity_check"},
				endErr: errVaultDriver,
			},
		},
	})
	if err := checkSQLiteIntegrity(ctx, db4); err == nil {
		t.Fatal("expected rows.Err error on integrity_check")
	}

	db5 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA integrity_check": &staticRows{
				cols: []string{"integrity_check"},
				data: [][]driver.Value{{"malformed page 2"}},
			},
		},
	})
	if err := checkSQLiteIntegrity(ctx, db5); !errors.Is(err, ErrCorruptVault) {
		t.Fatalf("expected ErrCorruptVault on non-ok integrity_check, got %v", err)
	}

	db6 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failQuery:     "PRAGMA foreign_key_check",
	})
	if err := checkSQLiteForeignKeys(ctx, db6); !errors.Is(err, ErrCorruptVault) {
		t.Fatalf("expected ErrCorruptVault on foreign_key_check query error, got %v", err)
	}

	db7 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA foreign_key_check": &staticRows{
				cols: []string{"table", "rowid", "parent", "fkid"},
				data: [][]driver.Value{{nil, nil, nil, "bad-int"}},
			},
		},
	})
	if err := checkSQLiteForeignKeys(ctx, db7); err == nil {
		t.Fatal("expected scan error on foreign_key_check")
	}

	db8 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		rowsBySQL: map[string]driver.Rows{
			"PRAGMA foreign_key_check": &staticRows{
				cols:   []string{"table", "rowid", "parent", "fkid"},
				endErr: errVaultDriver,
			},
		},
	})
	if err := checkSQLiteForeignKeys(ctx, db8); err == nil {
		t.Fatal("expected rows.Err error on foreign_key_check")
	}

	if _, err := verifyBackupMigrations(ctx, db1, fstest.MapFS{}, "missing"); err == nil {
		t.Fatal("expected loadMigrations error")
	}

	db9 := openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		failQuery:     "SELECT version, checksum FROM schema_migrations ORDER BY version",
	})
	if _, err := verifyBackupMigrations(
		ctx,
		db9,
		embeddedMigrations,
		defaultMigrationsDir,
	); !errors.Is(
		err,
		ErrCorruptVault,
	) {
		t.Fatalf("expected ErrCorruptVault when schema_migrations query fails, got %v", err)
	}
}

type failingWriteCloser struct {
	err error
}

func (f failingWriteCloser) Write([]byte) (int, error) {
	return 0, f.err
}

func (f failingWriteCloser) Close() error {
	return f.err
}

func TestRestoreSafetyCopyAndReplaceErrorBranches(t *testing.T) {
	t.Parallel()

	if err := writeAllAndClose(failingWriteCloser{err: errVaultDriver}, []byte("x")); !errors.Is(
		err,
		errVaultDriver,
	) {
		t.Fatalf("writeAllAndClose error = %v, want errVaultDriver", err)
	}

	dir := t.TempDir()

	targetDir := filepath.Join(dir, "target_is_dir")
	if err := os.MkdirAll(targetDir, dirPerms); err != nil {
		t.Fatal(err)
	}

	if _, err := savePreRestoreSafetyCopy(targetDir, ""); err == nil {
		t.Fatal("expected error reading directory as target vault")
	}

	existingTarget := filepath.Join(dir, "existing.db")
	if err := os.WriteFile(existingTarget, []byte("old"), filePerms); err != nil {
		t.Fatal(err)
	}

	blocker := filepath.Join(dir, "blocker_file")
	if err := os.WriteFile(blocker, []byte("x"), filePerms); err != nil {
		t.Fatal(err)
	}

	if _, err := savePreRestoreSafetyCopy(
		existingTarget,
		filepath.Join(blocker, "sub"),
	); err == nil {
		t.Fatal("expected MkdirAll error for safety copy dir")
	}

	roDir := filepath.Join(dir, "ro_bak")
	if err := os.MkdirAll(roDir, 0o500); err != nil {
		t.Fatal(err)
	}

	restorePermCleanup(t, roDir, dirPerms)

	if _, err := savePreRestoreSafetyCopy(existingTarget, roDir); err == nil {
		t.Fatal("expected WriteFile error in read-only backup dir")
	}

	if err := replaceFileAtomically(
		[]byte("x"),
		filepath.Join(blocker, "sub", "out.db"),
	); err == nil {
		t.Fatal("expected MkdirAll error in replaceFileAtomically")
	}

	if err := replaceFileAtomically([]byte("x"), filepath.Join(roDir, "out.db")); err == nil {
		t.Fatal("expected WriteFile error in replaceFileAtomically")
	}

	nonEmptyDir := filepath.Join(dir, "nonempty_target")
	if err := os.MkdirAll(nonEmptyDir, dirPerms); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(nonEmptyDir, "keep"), []byte("1"), filePerms); err != nil {
		t.Fatal(err)
	}

	if err := replaceFileAtomically([]byte("x"), nonEmptyDir); err == nil {
		t.Fatal("expected Rename error over non-empty directory")
	}

	if err := replaceFileAtomicallyWithWriter(
		[]byte("x"),
		filepath.Join(dir, "write_fail.db"),
		func(dst io.WriteCloser, _ []byte) error {
			_ = dst.Close()

			return errVaultDriver
		},
	); !errors.Is(err, errVaultDriver) {
		t.Fatalf("expected errVaultDriver from writeFn, got %v", err)
	}
}

func TestRestorePropagationErrorBranches(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	srcPath := filepath.Join(dir, "src.db")

	v, err := NewVaultBuilder().WithPath(srcPath).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = v.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err = v.Close(); err != nil {
		t.Fatal(err)
	}

	existingTarget := filepath.Join(dir, "existing.db")
	if err = os.WriteFile(existingTarget, []byte("old"), filePerms); err != nil {
		t.Fatal(err)
	}

	roDir := filepath.Join(dir, "ro_bak")
	if err = os.MkdirAll(roDir, 0o500); err != nil {
		t.Fatal(err)
	}

	restorePermCleanup(t, roDir, dirPerms)

	if _, err = Restore(t.Context(), srcPath, existingTarget, roDir); err == nil {
		t.Fatal("expected Restore error when safety copy fails")
	}

	if err = os.Chmod(roDir, dirPerms); err != nil {
		t.Fatal(err)
	}

	if err = os.WriteFile(filepath.Join(roDir, "new.db.lock"), nil, filePerms); err != nil {
		t.Fatal(err)
	}

	if err = os.Chmod(roDir, 0o500); err != nil {
		t.Fatal(err)
	}

	if _, err = Restore(t.Context(), srcPath, filepath.Join(roDir, "new.db"), ""); err == nil {
		t.Fatal("expected Restore error when replaceFileAtomically fails")
	}

	if err = os.MkdirAll(existingTarget+"-wal", dirPerms); err != nil {
		t.Fatal(err)
	}

	if _, err = Restore(
		t.Context(),
		srcPath,
		existingTarget,
		filepath.Join(dir, "ok_bak"),
	); err == nil {
		t.Fatal("expected Restore error when target has a sidecar")
	}
}

func TestBackupPreservesDestinationCreatedDuringVacuum(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	src := filepath.Join(dir, "source.db")
	dest := filepath.Join(dir, "backup.db")

	v, err := NewVaultBuilder().WithPath(src).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = v.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err = v.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}

	v.db = openMockBackupDB(t, &backupQueryConn{
		vaultTestConn: &vaultTestConn{},
		execAction: func(path string) error {
			if writeErr := os.WriteFile(path, raw, filePerms); writeErr != nil {
				return writeErr
			}

			if _, statErr := os.Lstat(dest); !errors.Is(statErr, os.ErrNotExist) {
				t.Fatalf("unverified backup visible at destination: %v", statErr)
			}

			return os.WriteFile(dest, []byte("other writer"), filePerms)
		},
	})

	if _, err = v.BackupTo(t.Context(), dest); !errors.Is(err, ErrDestinationExists) {
		t.Fatalf("expected destination conflict, got %v", err)
	}

	if got, readErr := os.ReadFile(dest); readErr != nil || string(got) != "other writer" {
		t.Fatalf("competing file changed: %q, %v", got, readErr)
	}

	if entries, readErr := filepath.Glob(
		filepath.Join(dir, ".ledger-backup-*"),
	); readErr != nil ||
		len(entries) != 0 {
		t.Fatalf("unexpected backup residue: %v, %v", entries, readErr)
	}

	if err = publishBackup(filepath.Join(dir, "missing"), dest); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing staged file error, got %v", err)
	}
}
