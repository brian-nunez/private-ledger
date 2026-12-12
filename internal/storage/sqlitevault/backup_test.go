package sqlitevault_test

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"

	"modernc.org/sqlite"

	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func openTestFileVault(t *testing.T, dbPath string) *sqlitevault.Vault {
	t.Helper()

	v, err := sqlitevault.NewVaultBuilder().WithPath(dbPath).Build()
	if err != nil {
		t.Fatalf("build vault: %v", err)
	}

	if err = v.Open(t.Context()); err != nil {
		t.Fatalf("open vault: %v", err)
	}

	t.Cleanup(func() {
		if closeErr := v.Close(); closeErr != nil {
			t.Errorf("close vault: %v", closeErr)
		}
	})

	return v
}

func seedAccountRow(t *testing.T, db *sql.DB, id, name string) {
	t.Helper()

	const query = `
INSERT INTO accounts (
	id, institution, name, mask_last4, account_group, tax_bucket, rate_type,
	created_at, updated_at
) VALUES (?, 'Amex', ?, '1234', 'cash', 'taxable', 'apy', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`

	if _, err := db.ExecContext(t.Context(), query, id, name); err != nil {
		t.Fatalf("insert account %s: %v", id, err)
	}
}

func countAccountsInFile(t *testing.T, dbPath string) int {
	t.Helper()

	connector, err := sqlite.NewConnector(dbPath)
	if err != nil {
		t.Fatalf("connector: %v", err)
	}

	db := sql.OpenDB(connector)

	t.Cleanup(func() {
		_ = db.Close()
	})

	var count int
	if err = db.QueryRowContext(t.Context(), "SELECT COUNT(*) FROM accounts").
		Scan(&count); err != nil {
		t.Fatalf("count accounts: %v", err)
	}

	return count
}

func seedTwoAccountVaultAndClose(t *testing.T, dbPath string) {
	t.Helper()

	liveVault, err := sqlitevault.NewVaultBuilder().WithPath(dbPath).Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = liveVault.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	seedAccountRow(t, liveVault.DB(), "acct_a", "Old A")
	seedAccountRow(t, liveVault.DB(), "acct_b", "Old B")

	if err = liveVault.Close(); err != nil {
		t.Fatal(err)
	}
}

func assertFileBytesUnchanged(t *testing.T, path string, want []byte) {
	t.Helper()

	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if string(got) != string(want) {
		t.Fatalf("file %s modified: got %q, want %q", path, got, want)
	}
}

func TestVaultBackupToWALAndIndependentVerification(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")
	v := openTestFileVault(t, dbPath)

	seedAccountRow(t, v.DB(), "acct_1", "HYSA")
	seedAccountRow(t, v.DB(), "acct_2", "Checking")

	backupPath := filepath.Join(dir, "backups", "snap.db")

	res, err := v.BackupTo(t.Context(), backupPath)
	if err != nil {
		t.Fatalf("BackupTo failed: %v", err)
	}

	raw, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("read backup file: %v", err)
	}

	sum := sha256.Sum256(raw)
	wantSHA := hex.EncodeToString(sum[:])

	if res.Path != backupPath || res.SHA256 != wantSHA ||
		res.SizeBytes != int64(len(raw)) || res.SchemaVersion != 5 {
		t.Fatalf("unexpected BackupResult: %+v", res)
	}

	if count := countAccountsInFile(t, backupPath); count != 2 {
		t.Fatalf("backup accounts count = %d, want 2", count)
	}

	for _, suffix := range []string{"-wal", "-shm"} {
		if _, statErr := os.Stat(backupPath + suffix); !errors.Is(statErr, os.ErrNotExist) {
			t.Fatalf("unexpected sidecar %s: %v", backupPath+suffix, statErr)
		}
	}
}

func TestVaultBackupToRejectsInvalidStatesAndExistingDestination(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")

	unopened, err := sqlitevault.NewVaultBuilder().WithPath(dbPath).Build()
	if err != nil {
		t.Fatal(err)
	}

	if _, err = unopened.BackupTo(t.Context(), filepath.Join(dir, "out.db")); !errors.Is(
		err,
		sqlitevault.ErrVaultNotOpen,
	) {
		t.Fatalf("unopened BackupTo = %v, want ErrVaultNotOpen", err)
	}

	memVault, err := sqlitevault.NewVaultBuilder().WithPath(":memory:").Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = memVault.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = memVault.Close() })

	if _, err = memVault.BackupTo(t.Context(), filepath.Join(dir, "mem.db")); !errors.Is(
		err,
		sqlitevault.ErrInvalidConfig,
	) {
		t.Fatalf("memory vault BackupTo = %v, want ErrInvalidConfig", err)
	}

	v := openTestFileVault(t, dbPath)

	for _, badDest := range []string{"", "   ", ":memory:", "file::memory:?cache=shared"} {
		if _, err = v.BackupTo(t.Context(), badDest); !errors.Is(
			err,
			sqlitevault.ErrInvalidConfig,
		) {
			t.Fatalf("BackupTo(%q) = %v, want ErrInvalidConfig", badDest, err)
		}
	}

	existingPath := filepath.Join(dir, "existing.db")
	sentinelBytes := []byte("do-not-overwrite")

	if err = os.WriteFile(existingPath, sentinelBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err = v.BackupTo(t.Context(), existingPath); !errors.Is(
		err,
		sqlitevault.ErrDestinationExists,
	) {
		t.Fatalf("existing dest BackupTo = %v, want ErrDestinationExists", err)
	}

	assertFileBytesUnchanged(t, existingPath, sentinelBytes)
}

func TestRestoreToFreshTarget(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.db")
	v := openTestFileVault(t, srcPath)
	seedAccountRow(t, v.DB(), "acct_1", "Restored Account")

	backupPath := filepath.Join(dir, "backup.db")

	backupRes, err := v.BackupTo(t.Context(), backupPath)
	if err != nil {
		t.Fatalf("BackupTo: %v", err)
	}

	freshTarget := filepath.Join(dir, "fresh", "restored.db")

	freshRes, err := sqlitevault.Restore(t.Context(), backupPath, freshTarget, "")
	if err != nil {
		t.Fatalf("Restore to fresh target: %v", err)
	}

	if freshRes.PreRestoreBackupPath != "" || freshRes.BackupSHA256 != backupRes.SHA256 {
		t.Fatalf("unexpected RestoreResult: %+v", freshRes)
	}

	if count := countAccountsInFile(t, freshTarget); count != 1 {
		t.Fatalf("fresh restored count = %d, want 1", count)
	}
}

func TestRestoreOverExistingVaultSavesSafetyCopy(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	srcPath := filepath.Join(dir, "source.db")
	v := openTestFileVault(t, srcPath)
	seedAccountRow(t, v.DB(), "acct_1", "Restored Account")

	backupPath := filepath.Join(dir, "backup.db")
	if _, err := v.BackupTo(t.Context(), backupPath); err != nil {
		t.Fatalf("BackupTo: %v", err)
	}

	liveTarget := filepath.Join(dir, "live.db")
	seedTwoAccountVaultAndClose(t, liveTarget)

	restoreRes, err := sqlitevault.Restore(t.Context(), backupPath, liveTarget, "")
	if err != nil {
		t.Fatalf("Restore over existing target: %v", err)
	}

	if filepath.Dir(restoreRes.PreRestoreBackupPath) != filepath.Join(dir, ".backups") {
		t.Fatalf(
			"safety copy dir = %q, want %q",
			filepath.Dir(restoreRes.PreRestoreBackupPath),
			filepath.Join(dir, ".backups"),
		)
	}

	if count := countAccountsInFile(t, restoreRes.PreRestoreBackupPath); count != 2 {
		t.Fatalf("safety copy account count = %d, want 2", count)
	}

	if count := countAccountsInFile(t, liveTarget); count != 1 {
		t.Fatalf("restored live target account count = %d, want 1", count)
	}
}

func TestRestoreRefusesTargetWithCommittedWAL(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	target := filepath.Join(dir, "live.db")
	live := openTestFileVault(t, target)
	backup := filepath.Join(dir, "backup.db")

	if _, err := live.BackupTo(t.Context(), backup); err != nil {
		t.Fatal(err)
	}

	seedAccountRow(t, live.DB(), "wal_account", "Committed in WAL")

	wal, err := os.Stat(target + "-wal")
	if err != nil || wal.Size() == 0 {
		t.Fatalf("expected a populated WAL, got %v (%v)", wal, err)
	}

	if _, err = sqlitevault.Restore(
		t.Context(),
		backup,
		target,
		"",
	); !errors.Is(
		err,
		sqlitevault.ErrInvalidConfig,
	) {
		t.Fatalf("restore over active vault: %v", err)
	}

	var count int

	if err = live.DB().
		QueryRowContext(t.Context(), "SELECT count(*) FROM accounts WHERE id = 'wal_account'").
		Scan(&count); err != nil ||
		count != 1 {
		t.Fatalf("committed row after refused restore: count=%d, err=%v", count, err)
	}

	if _, err = os.Stat(target + "-wal"); err != nil {
		t.Fatalf("WAL after refused restore: %v", err)
	}
}

func TestRestoreRejectsInvalidAndCorruptBackups(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	targetPath := filepath.Join(dir, "live.db")
	origBytes := []byte("original-live-vault-sentinel")

	if err := os.WriteFile(targetPath, origBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range [][2]string{
		{"", targetPath},
		{filepath.Join(dir, "b.db"), ""},
		{":memory:", targetPath},
		{filepath.Join(dir, "b.db"), ":memory:"},
	} {
		if _, err := sqlitevault.Restore(t.Context(), tc[0], tc[1], ""); !errors.Is(
			err,
			sqlitevault.ErrInvalidConfig,
		) {
			t.Fatalf("Restore(%q, %q) = %v, want ErrInvalidConfig", tc[0], tc[1], err)
		}
	}

	if _, err := sqlitevault.Restore(
		t.Context(),
		filepath.Join(dir, "missing.db"),
		targetPath,
		"",
	); err == nil {
		t.Fatal("expected error for missing backup file")
	}

	if _, err := sqlitevault.Restore(
		t.Context(),
		dir,
		targetPath,
		"",
	); !errors.Is(
		err,
		sqlitevault.ErrCorruptVault,
	) {
		t.Fatalf("Restore(dir) = %v, want ErrCorruptVault", err)
	}

	corruptPath := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(
		corruptPath,
		[]byte("not a valid sqlite database file"),
		0o600,
	); err != nil {
		t.Fatal(err)
	}

	if _, err := sqlitevault.Restore(
		t.Context(),
		corruptPath,
		targetPath,
		"",
	); !errors.Is(
		err,
		sqlitevault.ErrCorruptVault,
	) {
		t.Fatalf("Restore(corrupt) = %v, want ErrCorruptVault", err)
	}

	assertFileBytesUnchanged(t, targetPath, origBytes)
}

func TestRestoreRejectsFKViolationAndSchemaAheadBackups(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	targetPath := filepath.Join(dir, "live.db")
	origBytes := []byte("original-live-vault-sentinel")

	if err := os.WriteFile(targetPath, origBytes, 0o600); err != nil {
		t.Fatal(err)
	}

	fkBadPath := filepath.Join(dir, "fk_bad.db")
	fkVault := openTestFileVault(t, fkBadPath)

	if _, err := fkVault.DB().ExecContext(t.Context(), "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}

	if _, err := fkVault.DB().ExecContext(
		t.Context(),
		`INSERT INTO merchant_groups (id, bucket_id, name) VALUES ('mg_1', 'missing_bucket', 'Orphan')`,
	); err != nil {
		t.Fatal(err)
	}

	if err := fkVault.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := sqlitevault.Restore(
		t.Context(),
		fkBadPath,
		targetPath,
		"",
	); !errors.Is(
		err,
		sqlitevault.ErrCorruptVault,
	) {
		t.Fatalf("Restore(fk_bad) = %v, want ErrCorruptVault", err)
	}

	aheadPath := filepath.Join(dir, "ahead.db")

	aheadVault, err := sqlitevault.NewVaultBuilder().
		WithPath(aheadPath).
		WithMigrations(fstest.MapFS{
			"migrations/0001_init.sql": &fstest.MapFile{
				Data: []byte("CREATE TABLE t1 (id TEXT PRIMARY KEY);"),
			},
			"migrations/0099_ahead.sql": &fstest.MapFile{
				Data: []byte("CREATE TABLE t2 (id TEXT PRIMARY KEY);"),
			},
		}, "migrations").
		Build()
	if err != nil {
		t.Fatal(err)
	}

	if err = aheadVault.Open(t.Context()); err != nil {
		t.Fatal(err)
	}

	if err = aheadVault.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err = sqlitevault.Restore(
		t.Context(),
		aheadPath,
		targetPath,
		"",
	); !errors.Is(
		err,
		sqlitevault.ErrSchemaVersionAhead,
	) {
		t.Fatalf("Restore(ahead) = %v, want ErrSchemaVersionAhead", err)
	}

	assertFileBytesUnchanged(t, targetPath, origBytes)
}

func TestBackupRejectsDanglingDestination(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	v := openTestFileVault(t, filepath.Join(dir, "live.db"))
	dest := filepath.Join(dir, "link.db")
	target := filepath.Join(dir, "missing.db")

	if err := os.Symlink(target, dest); err != nil {
		t.Fatal(err)
	}

	if _, err := v.BackupTo(t.Context(), dest); !errors.Is(err, sqlitevault.ErrDestinationExists) {
		t.Fatalf("backup error = %v, want ErrDestinationExists", err)
	}

	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlink target was created: %v", err)
	}

	if got, err := os.Readlink(dest); err != nil || got != target {
		t.Fatalf("destination changed: %q, %v", got, err)
	}
}
