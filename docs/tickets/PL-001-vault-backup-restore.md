# PL-001: Atomic Online Vault Backup (`VACUUM INTO`) & Verified Restore

- **Phase:** 1 — Vault Durability, Backup & Zero-Data-Loss Integrity
- **Depends On:** None

## Problem & Goal

Pre-migration backups in `internal/storage/sqlitevault/migrations.go` only run automatically during schema migration when `WithBackupDir` is configured, and `cmd/ledger` does not wire `WithBackupDir`. Copying a live WAL-mode SQLite file directly risks torn reads or missing `-wal` frames.

Add an explicit, transactionally consistent online backup (`VACUUM INTO`) and a verified, reversible restore path in `internal/storage/sqlitevault` and `internal/controller`.

## Scope & Files

- `internal/storage/sqlitevault/backup.go` (new)
- `internal/storage/sqlitevault/vault.go` (`BackupTo`, `Restore`)
- `internal/controller/controller.go` (`Backup`, default sibling `.backups` dir for file-backed vaults)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/` packages, raw SQL only (`modernc.org/sqlite` sole direct dependency), zero `//nolint` or `t.Skip*`.
- Never edit `internal/storage/sqlitevault/migrations/0001_initial.sql` or protected guardrail paths.

## Out of Scope

- CLI `backup` / `restore` subcommands (`PL-014`).
- Deep `raw_artifacts` SHA-256 verification (`PL-002`).

## Acceptance Criteria: Atomic Online Vault Backup (`VACUUM INTO`) & Verified Restore

### Drafted Criteria

GIVEN an open file-backed SQLite vault in WAL mode with committed rows present in the WAL file
WHEN `Vault.BackupTo(ctx, destPath)` is called with a non-existent destination file path
THEN a standalone SQLite database file is written at `destPath` containing all committed rows without requiring `-wal` or `-shm` sidecar files

GIVEN a backup file just produced by `Vault.BackupTo`
WHEN `BackupTo` completes its post-backup verification
THEN the returned `BackupResult` contains the backup path, SHA-256 hex digest of the written file, byte size, and current `schema_migrations` version

GIVEN a verified backup file and a target vault path where a live vault already exists
WHEN `sqlitevault.Restore(ctx, backupPath, targetPath, preRestoreBackupDir)` is called
THEN a timestamped safety copy of the prior live vault is written to `preRestoreBackupDir` before `targetPath` is replaced

GIVEN a verified backup file and a target vault path with stale `-wal` and `-shm` sidecar files
WHEN `sqlitevault.Restore` replaces `targetPath`
THEN the replaced vault opens cleanly with the restored rows and no stale `-wal` or `-shm` files from the prior database remain

GIVEN a `controller.Builder` configured with a file-backed `vaultPath` and no explicit `WithBackupDir`
WHEN `Build(ctx)` opens the vault
THEN `backupDir` defaults to `<vault-dir>/.backups`

### Suggested Edge Cases Not Yet Covered

GIVEN a file already exists at `destPath`
WHEN `Vault.BackupTo(ctx, destPath)` is called
THEN the call fails with `sqlitevault.ErrDestinationExists` and the existing file at `destPath` is byte-for-byte unchanged
- Why: prevents an automated backup call from silently overwriting an earlier backup.

GIVEN a truncated or byte-corrupted file at `backupPath`
WHEN `sqlitevault.Restore` is called targeting an existing vault
THEN the call fails with an integrity error and the existing live vault at `targetPath` is untouched
- Why: guarantees a bad backup can never destroy the live vault.

GIVEN a backup file whose `schema_migrations` version is higher than the current binary's embedded migrations
WHEN `sqlitevault.Restore` is called
THEN the call fails with `sqlitevault.ErrSchemaVersionAhead` and leaves `targetPath` untouched
- Why: prevents restoring a future-version vault that the current binary cannot safely read or migrate.

GIVEN an in-memory vault (`:memory:`) or an empty `destPath`
WHEN `Vault.BackupTo` is called
THEN the call fails with `sqlitevault.ErrInvalidConfig`
- Why: `:memory:` paths and empty paths cannot represent a durable backup destination.

### Open Questions

- Should `Vault.BackupTo` enforce a backup retention policy (e.g., max count or age in `.backups`), or leave pruning as an explicit future operation?

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/vault.go`, `internal/storage/sqlitevault/migrations.go`, `internal/controller/controller.go:119-133`, `docs/adr/0001-data-layer-and-storage.md`.
- **External proof:** Real SQLite file tests writing WAL-mode rows without manual checkpointing, running `VACUUM INTO`, opening the backup in an independent `sql.DB` handle to run `PRAGMA integrity_check` and `PRAGMA foreign_key_check`, plus `make check && make test-fuzz && make test-mutation`.
