# PL-001: Atomic Online Vault Backup (`VACUUM INTO`) & Verified Restore

- **Status:** Ready
- **Phase:** 1 — Vault Durability, Backup & Zero-Data-Loss Integrity
- **Depends On:** None (ready on `main`)

## Problem & Goal

Pre-migration backups currently only run automatically during schema migration when `WithBackupDir` is configured, and `cmd/ledger` does not wire `WithBackupDir`. Copying a live WAL-mode SQLite file directly risks torn reads or missing `-wal` frames.

Implement an explicit, transactionally consistent online backup (`VACUUM INTO`) and a verified, reversible restore path so vault data can never be lost or silently corrupted.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: no `float64` for money/rates, no `time.Time` for calendar dates, silent `internal/` packages (no stdout/stderr/os.Exit/panic), raw SQL only (`modernc.org/sqlite` sole direct dep), zero `//nolint` or `t.Skip*`.
- Do not modify `internal/storage/sqlitevault/migrations/0001_initial.sql` or protected guardrail files.

## Scope & Files

- `internal/storage/sqlitevault/backup.go` (new)
- `internal/storage/sqlitevault/vault.go` (wire `BackupTo` and `Restore` methods/functions)
- `internal/storage/sqlitevault/backup_test.go` (new)
- `internal/controller/controller.go` (expose `Backup(ctx, destPath)` and default `backupDir` to `<vault-dir>/.backups` for file-backed vaults when unset)
- `internal/controller/controller_test.go`

## Contracts & Implementation Details

1. **`Vault.BackupTo(ctx context.Context, destPath string) (BackupResult, error)`**
   - Reject `:memory:` target or empty `destPath` with `ErrInvalidConfig`.
   - Reject overwriting an existing file at `destPath` with a new sentinel error `ErrDestinationExists` so backups are never silently clobbered.
   - Ensure parent directory of `destPath` exists (`0o750`).
   - Execute `VACUUM INTO ?` against the open SQLite connection, capturing all committed WAL frames into a clean, self-contained single-file SQLite database.
   - Immediately open `destPath` read-only and verify:
     - `PRAGMA integrity_check` returns `"ok"`.
     - `PRAGMA foreign_key_check` returns 0 rows.
   - Compute SHA-256 checksum, file byte size, and current schema version from `schema_migrations`, returning `BackupResult{Path, SHA256, SizeBytes, SchemaVersion}`.
   - If verification fails, remove the invalid output file and return the error.

2. **`sqlitevault.Restore(ctx context.Context, backupPath, targetPath, preRestoreBackupDir string) (RestoreResult, error)`**
   - Reject empty paths or `:memory:` targets with `ErrInvalidConfig`.
   - Validate `backupPath` first (readable SQLite file, `PRAGMA integrity_check == "ok"`, `PRAGMA foreign_key_check` empty, `schema_migrations` version not ahead of binary).
   - If `targetPath` already exists, create a timestamped safety copy of `targetPath` in `preRestoreBackupDir` (defaulting to `filepath.Join(filepath.Dir(targetPath), ".backups")`) before replacing it.
   - Copy verified backup to a sibling temp file, `Sync()`, close, and atomically `os.Rename` over `targetPath`.
   - Remove stale `targetPath + "-wal"` and `targetPath + "-shm"` sidecar files if present (ignore `os.ErrNotExist`).
   - Return `RestoreResult{RestoredPath, BackupSHA256, PreRestoreBackupPath}`.

3. **`Controller` defaults (`internal/controller/controller.go`)**
   - When `vaultPath` is file-backed (not `:memory:`) and `backupDir` is empty, default `backupDir` to `filepath.Join(filepath.Dir(vaultPath), ".backups")`.
   - Expose `Controller.Backup(ctx context.Context, destPath string) (sqlitevault.BackupResult, error)`.

## Out of Scope

- CLI subcommands (`backup`, `restore`) — covered in `PL-014`.
- Deep `raw_artifacts` SHA-256 verification — covered in `PL-002`.

## Acceptance Criteria

- [ ] Backing up a live WAL-mode vault with active WAL writes captures 100% of committed rows with no `-wal`/`-shm` dependency.
- [ ] Backing up to an existing destination fails with `ErrDestinationExists` without modifying the existing file.
- [ ] Restoring a corrupt, truncated, or schema-ahead file fails with a typed error and leaves the live target vault untouched.
- [ ] Restoring over an existing vault creates a pre-restore safety backup and cleans stale `-wal`/`-shm` sidecars.
- [ ] File-backed `Controller` defaults `backupDir` to `<vault-dir>/.backups` when not explicitly set.

## Verification

Run and pass all checks:
```sh
make check
make test-fuzz
make test-mutation
```
