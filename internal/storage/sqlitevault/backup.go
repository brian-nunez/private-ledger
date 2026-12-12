package sqlitevault

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"modernc.org/sqlite"
)

// BackupResult reports the verified metadata of a completed online vault backup.
type BackupResult struct {
	Path          string
	SHA256        string
	SizeBytes     int64
	SchemaVersion int
}

// RestoreResult reports the outcome of a verified vault restore operation.
type RestoreResult struct {
	RestoredPath         string
	BackupSHA256         string
	PreRestoreBackupPath string
}

const (
	defaultBackupsSubdir = ".backups"
	sqliteOKResult       = "ok"
)

// BackupTo writes a transactionally consistent, standalone SQLite copy of the
// open vault to destPath using VACUUM INTO, verifies its integrity and foreign
// keys, and returns its checksum and schema version.
func (v *Vault) BackupTo(ctx context.Context, destPath string) (BackupResult, error) {
	if v.db == nil {
		return BackupResult{}, ErrVaultNotOpen
	}

	dest := strings.TrimSpace(destPath)
	if isMemoryPath(v.path) || dest == "" || isMemoryPath(dest) {
		return BackupResult{}, fmt.Errorf("backup destination %q: %w", destPath, ErrInvalidConfig)
	}

	if err := ensureDestinationAbsent(dest); err != nil {
		return BackupResult{}, err
	}

	if err := os.MkdirAll(filepath.Dir(dest), dirPerms); err != nil {
		return BackupResult{}, fmt.Errorf("create backup destination directory: %w", err)
	}

	stage, err := os.MkdirTemp(filepath.Dir(dest), ".ledger-backup-*")
	if err != nil {
		return BackupResult{}, fmt.Errorf("create private backup directory: %w", err)
	}

	defer func() { _ = os.RemoveAll(stage) }()

	staged := filepath.Join(stage, "vault.db")
	if _, err = v.db.ExecContext(ctx, "VACUUM INTO ?", staged); err != nil {
		return BackupResult{}, fmt.Errorf("vacuum backup into %s: %w", dest, err)
	}

	if err = os.Chmod(staged, filePerms); err != nil {
		return BackupResult{}, fmt.Errorf("chmod backup file: %w", err)
	}

	version, raw, err := verifySQLiteBackupFile(ctx, staged, v.migrationsFS, v.migrationsDir)
	if err != nil {
		return BackupResult{}, fmt.Errorf("verify backup file: %w", err)
	}

	if err = publishBackup(staged, dest); err != nil {
		return BackupResult{}, err
	}

	sum := sha256.Sum256(raw)

	return BackupResult{
		Path:          dest,
		SHA256:        hex.EncodeToString(sum[:]),
		SizeBytes:     int64(len(raw)),
		SchemaVersion: version,
	}, nil
}

// Restore verifies backupPath as a healthy SQLite vault compatible with the
// current binary and atomically replaces an offline target after saving a
// safety copy. Close all clients before restoring and keep the vault offline
// until Restore returns.
func Restore(
	ctx context.Context,
	backupPath, targetPath, preRestoreBackupDir string,
) (RestoreResult, error) {
	return restoreWithMigrations(
		ctx,
		backupPath,
		targetPath,
		preRestoreBackupDir,
		embeddedMigrations,
		defaultMigrationsDir,
	)
}

func restoreWithMigrations(
	ctx context.Context,
	backupPath, targetPath, preRestoreBackupDir string,
	migsFS fs.FS,
	migsDir string,
) (RestoreResult, error) {
	src := strings.TrimSpace(backupPath)
	dst := strings.TrimSpace(targetPath)

	if src == "" || dst == "" || isMemoryPath(src) || isMemoryPath(dst) {
		return RestoreResult{}, fmt.Errorf(
			"restore paths (%q -> %q): %w",
			backupPath,
			targetPath,
			ErrInvalidConfig,
		)
	}

	sourceLock, err := acquireVaultLock(src, true)
	if err != nil {
		return RestoreResult{}, err
	}
	defer releaseVaultLock(sourceLock)

	if err = os.MkdirAll(filepath.Dir(dst), dirPerms); err != nil {
		return RestoreResult{}, fmt.Errorf("create restore directory: %w", err)
	}

	targetLock, err := acquireVaultLock(dst, true)
	if err != nil {
		return RestoreResult{}, err
	}
	defer releaseVaultLock(targetLock)

	return restoreLocked(ctx, src, dst, preRestoreBackupDir, migsFS, migsDir)
}

func restoreLocked(
	ctx context.Context, src, dst, preRestoreBackupDir string, migsFS fs.FS, migsDir string,
) (RestoreResult, error) {
	for _, path := range []string{src, dst} {
		if err := requireOfflineRestoreFile(path); err != nil {
			return RestoreResult{}, err
		}
	}

	_, backupBytes, err := verifySQLiteBackupFile(ctx, src, migsFS, migsDir)
	if err != nil {
		return RestoreResult{}, fmt.Errorf("verify restore source: %w", err)
	}

	sum := sha256.Sum256(backupBytes)
	backupSHA := hex.EncodeToString(sum[:])

	preRestorePath, err := savePreRestoreSafetyCopy(dst, strings.TrimSpace(preRestoreBackupDir))
	if err != nil {
		return RestoreResult{}, err
	}

	if err = replaceFileAtomically(backupBytes, dst); err != nil {
		return RestoreResult{}, err
	}

	return RestoreResult{
		RestoredPath:         dst,
		BackupSHA256:         backupSHA,
		PreRestoreBackupPath: preRestorePath,
	}, nil
}

func publishBackup(staged, dest string) error {
	err := os.Link(staged, dest)
	if errors.Is(err, os.ErrExist) {
		return fmt.Errorf("backup destination %s: %w", dest, ErrDestinationExists)
	}

	if err != nil {
		return fmt.Errorf("publish backup %s: %w", dest, err)
	}

	return nil
}

func ensureDestinationAbsent(dest string) error {
	_, err := os.Lstat(dest)
	if err == nil {
		return fmt.Errorf("backup destination %s: %w", dest, ErrDestinationExists)
	}

	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat backup destination %s: %w", dest, err)
	}

	return nil
}

func verifySQLiteBackupFile(
	ctx context.Context,
	filePath string,
	migsFS fs.FS,
	migsDir string,
) (int, []byte, error) {
	return verifySQLiteBackupFileWithOpener(ctx, filePath, migsFS, migsDir, openVerifyDB)
}

func verifySQLiteBackupFileWithOpener(
	ctx context.Context,
	filePath string,
	migsFS fs.FS,
	migsDir string,
	openDB func(string) (*sql.DB, error),
) (int, []byte, error) {
	info, err := os.Stat(filePath)
	if err != nil {
		return 0, nil, fmt.Errorf("stat sqlite file %s: %w", filePath, err)
	}

	if info.IsDir() {
		return 0, nil, fmt.Errorf("sqlite path %s is a directory: %w", filePath, ErrCorruptVault)
	}

	raw, err := os.ReadFile(filePath)
	if err != nil {
		return 0, nil, fmt.Errorf("read sqlite file %s: %w", filePath, err)
	}

	db, err := openDB(filePath)
	if err != nil {
		return 0, nil, err
	}

	defer func() {
		_ = db.Close()
	}()

	version, err := verifyBackupDB(ctx, db, migsFS, migsDir)
	if err != nil {
		return 0, nil, err
	}

	return version, raw, nil
}

func openVerifyDB(filePath string) (*sql.DB, error) {
	connector, err := sqlite.NewConnector(filePath)
	if err != nil {
		return nil, fmt.Errorf("create sqlite connector for %s: %w", filePath, err)
	}

	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(1)

	return db, nil
}

func verifyBackupDB(
	ctx context.Context,
	db *sql.DB,
	migsFS fs.FS,
	migsDir string,
) (int, error) {
	if _, err := db.ExecContext(ctx, "PRAGMA query_only = ON"); err != nil {
		return 0, fmt.Errorf("enable query_only pragma: %w", err)
	}

	if err := checkSQLiteIntegrity(ctx, db); err != nil {
		return 0, err
	}

	if err := checkSQLiteForeignKeys(ctx, db); err != nil {
		return 0, err
	}

	return verifyBackupMigrations(ctx, db, migsFS, migsDir)
}

func checkSQLiteIntegrity(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return fmt.Errorf("run integrity_check: %w", errors.Join(ErrCorruptVault, err))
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
		return fmt.Errorf(
			"integrity_check returned %q: %w",
			strings.Join(messages, "; "),
			ErrCorruptVault,
		)
	}

	return nil
}

func checkSQLiteForeignKeys(ctx context.Context, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return fmt.Errorf("run foreign_key_check: %w", errors.Join(ErrCorruptVault, err))
	}

	defer func() {
		_ = rows.Close()
	}()

	if rows.Next() {
		var (
			table  string
			rowid  sql.NullInt64
			parent string
			fkid   int
		)

		if scanErr := rows.Scan(&table, &rowid, &parent, &fkid); scanErr != nil {
			return fmt.Errorf("scan foreign_key_check: %w", scanErr)
		}

		return fmt.Errorf(
			"foreign key violation in %s (rowid=%d, parent=%s, fkid=%d): %w",
			table,
			rowid.Int64,
			parent,
			fkid,
			ErrCorruptVault,
		)
	}

	if rowsErr := rows.Err(); rowsErr != nil {
		return fmt.Errorf("iterate foreign_key_check: %w", rowsErr)
	}

	return nil
}

func verifyBackupMigrations(
	ctx context.Context,
	db *sql.DB,
	migsFS fs.FS,
	migsDir string,
) (int, error) {
	migs, err := loadMigrations(migsFS, migsDir)
	if err != nil {
		return 0, err
	}

	applied, err := loadAppliedChecksums(ctx, db)
	if err != nil {
		return 0, fmt.Errorf("load backup schema_migrations: %w", errors.Join(ErrCorruptVault, err))
	}

	currentVersion, _, err := planMigrations(migs, applied)
	if err != nil {
		return 0, err
	}

	return currentVersion, nil
}

func savePreRestoreSafetyCopy(targetPath, preRestoreBackupDir string) (string, error) {
	raw, err := os.ReadFile(targetPath)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("read existing target vault %s: %w", targetPath, err)
	}

	backupDir := preRestoreBackupDir
	if backupDir == "" {
		backupDir = filepath.Join(filepath.Dir(targetPath), defaultBackupsSubdir)
	}

	if err = os.MkdirAll(backupDir, dirPerms); err != nil {
		return "", fmt.Errorf("create pre-restore backup directory: %w", err)
	}

	stamp := time.Now().UTC().Format(backupTimeLayout)
	seq := backupSeq.Add(1)
	safetyPath := filepath.Join(
		backupDir,
		fmt.Sprintf("vault.bak.pre-restore.%s-%d.db", stamp, seq),
	)

	if err = replaceFileAtomically(raw, safetyPath); err != nil {
		return "", fmt.Errorf("write pre-restore safety copy: %w", err)
	}

	return safetyPath, nil
}

func replaceFileAtomically(data []byte, dstPath string) error {
	return replaceFileAtomicallyWithWriter(data, dstPath, writeAllAndClose)
}

func replaceFileAtomicallyWithWriter(
	data []byte,
	dstPath string,
	writeFn func(io.WriteCloser, []byte) error,
) error {
	parent := filepath.Dir(dstPath)
	if err := os.MkdirAll(parent, dirPerms); err != nil {
		return fmt.Errorf("create restore target directory: %w", err)
	}

	tmp, err := os.CreateTemp(parent, ".restore-*.tmp")
	if err != nil {
		return fmt.Errorf("create restore temp file: %w", err)
	}

	tmpPath := tmp.Name()
	if err = writeFn(tmp, data); err != nil {
		_ = os.Remove(tmpPath)

		return fmt.Errorf("stage restored vault: %w", err)
	}

	if err = os.Rename(tmpPath, dstPath); err != nil {
		_ = os.Remove(tmpPath)

		return fmt.Errorf("replace target vault: %w", err)
	}

	return nil
}

func writeAllAndClose(dst io.WriteCloser, data []byte) error {
	_, writeErr := dst.Write(data)
	closeErr := dst.Close()

	if err := errors.Join(writeErr, closeErr); err != nil {
		return fmt.Errorf("write and close file: %w", err)
	}

	return nil
}

func requireOfflineRestoreFile(path string) error {
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		sidecar := path + suffix

		_, err := os.Lstat(sidecar)
		if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("restore requires an offline vault without sidecars (%s): %w",
				sidecar, errors.Join(ErrInvalidConfig, err))
		}
	}

	return nil
}
