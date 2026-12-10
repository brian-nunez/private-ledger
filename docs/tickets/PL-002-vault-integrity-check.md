# PL-002: Deep Vault Integrity Checker (SQLite + FK + Raw-Artifact Checksums)

- **Phase:** 1 — Vault Durability, Backup & Zero-Data-Loss Integrity
- **Depends On:** `PL-001`

## Problem & Goal

A multi-year local finance vault needs an on-demand read-only integrity check that verifies SQLite storage health, foreign-key consistency, migration checksums, `raw_artifacts` SHA-256 digests, `overridden_fields_json` validity, and `import_batches` lifecycle invariants.

## Scope & Files

- `internal/storage/sqlitevault/integrity.go` (new)
- `internal/ledger/ports.go`, `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/integrity.go` (new)
- `internal/controller/controller.go` (`VerifyVaultIntegrity`)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/` packages, raw SQL only, zero `//nolint` or `t.Skip*`.
- Strictly read-only: zero writes or repairs during the check.

## Out of Scope

- Automatic repair or mutation of corrupt rows.
- CLI `check` subcommand (`PL-014`).

## Acceptance Criteria: Deep Vault Integrity Checker

### Drafted Criteria

GIVEN a healthy SQLite vault with committed batches, transactions, pay stubs, and raw artifacts
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN the returned `VaultIntegrityReport` has `Healthy == true`, zero `Errors`, and lists every executed check in `ChecksRun`

GIVEN a vault whose `raw_artifacts.raw_bytes` was altered so its SHA-256 no longer matches `raw_artifacts.sha256`
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN `Healthy` is `false` and `Errors` includes an issue with code `CodeRawArtifactChecksumMismatch` identifying the mismatched `sha256`

GIVEN a vault containing a row in `transactions` or `pay_stubs` with malformed `overridden_fields_json`
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN `Healthy` is `false` and `Errors` includes an issue with code `CodeInvalidOverrideJSON` identifying the entity type and row ID

GIVEN a vault where a batch in `import_batches` has `state = 'rolled_back'` while rows in `transactions`, `statements`, or `pay_stubs` still reference its `batch_id`
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN `Healthy` is `false` and `Errors` includes an issue with code `CodeRolledBackBatchHasRows` identifying the `batch_id`

GIVEN a vault with a committed statement whose transactions were manually edited after commit so `opening_balance + sum(transactions)` no longer equals `closing_balance`
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN `Warnings` includes `CodeStatementPostImportDrift` identifying the statement ID while `Healthy` remains `true`

### Suggested Edge Cases Not Yet Covered

GIVEN a vault with a foreign-key violation introduced externally while `PRAGMA foreign_keys` was disabled
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN `Healthy` is `false` and `Errors` includes `CodeForeignKeyViolation` naming the offending table and rowid
- Why: confirms `PRAGMA foreign_key_check` catches corruption written outside the application.

GIVEN a vault whose `schema_migrations` checksum does not match the embedded migration SQL
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN `Healthy` is `false` and `Errors` includes `CodeMigrationChecksumMismatch`
- Why: detects tampered migration history on an already-open vault.

GIVEN an empty newly-migrated vault with zero imports
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN `Healthy` is `true` with zero `Errors` and zero `Warnings`
- Why: ensures empty tables do not trigger false positives or nil-scan errors.

GIVEN a read-only vault file on disk
WHEN `Controller.VerifyVaultIntegrity(ctx)` is called
THEN the database file modification state is unchanged and zero write statements are executed
- Why: proves the integrity checker never mutates the vault it is auditing.

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql`, `internal/storage/sqlitevault/vault.go`, `internal/ledger/ports.go`.
- **External proof:** Real SQLite integration tests injecting each corruption class (tampered `raw_bytes`, bad `overridden_fields_json`, `PRAGMA foreign_keys = OFF` orphan row, rolled-back batch with leftover rows) and asserting exact `VaultIntegrityReport` codes, plus `make check && make test-fuzz && make test-mutation`.
