# PL-002: Deep Vault Integrity Checker (SQLite + FK + Raw-Artifact Checksums)

- **Status:** Blocked by `PL-001`
- **Phase:** 1 — Vault Durability, Backup & Zero-Data-Loss Integrity
- **Depends On:** `PL-001`

## Problem & Goal

A multi-year local finance vault must be able to prove its own health on demand: detecting disk corruption, foreign-key drift, tampered `raw_artifacts`, malformed `overridden_fields_json`, or inconsistent batch states before an import or backup runs.

Implement a read-only deep integrity checker spanning `sqlitevault`, `internal/ledger`, and `internal/controller`.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/` packages, raw SQL only, zero `//nolint` or `t.Skip*`, no `float64` money/rates.
- Strictly read-only: the checker must never mutate the vault.

## Scope & Files

- `internal/storage/sqlitevault/integrity.go` (new)
- `internal/storage/sqlitevault/integrity_test.go` (new)
- `internal/ledger/ports.go` (add integrity check types & `ReadRepository` method)
- `internal/ledger/service.go` (expose `CheckIntegrity(ctx)`)
- `internal/ledger/adaptors/sqlite/integrity.go` (new)
- `internal/ledger/adaptors/sqlite/integrity_test.go` (new)
- `internal/controller/controller.go` (`VerifyVaultIntegrity(ctx)`)

## Contracts & Implementation Details

1. **Storage-layer checks (`sqlitevault.Vault.CheckIntegrity(ctx)`)**
   - `PRAGMA integrity_check` — must return single row `"ok"`; any other rows recorded as errors (`CodeSQLiteIntegrity`).
   - `PRAGMA foreign_key_check` — must return 0 rows; each violation recorded as an error (`CodeForeignKeyViolation`) with table, rowid, parent, and fkid.
   - Re-verify every row in `schema_migrations` against embedded migration checksums (`CodeMigrationChecksumMismatch`).

2. **Ledger-layer checks (`internal/ledger/adaptors/sqlite`)**
   - Stream every row of `raw_artifacts`, compute `sha256.Sum256(raw_bytes)`, and compare hex digest against `sha256` PK (`CodeRawArtifactChecksumMismatch`).
   - Validate every `transactions.overridden_fields_json` and `pay_stubs.overridden_fields_json` parses as a JSON `[]string` containing only known editable fields (`CodeInvalidOverrideJSON`).
   - Verify `import_batches` lifecycle invariants:
     - `state == 'committed'` must have non-empty `committed_at`.
     - `state == 'rolled_back'` must have non-empty `rolled_back_at` and **zero** remaining rows in `transactions`, `statements`, or `pay_stubs` referencing that `batch_id` (`CodeRolledBackBatchHasRows`).
   - Verify committed statements with both `opening_balance_cents` and `closing_balance_cents`: if `opening + sum(transactions)` differs from `closing` due to post-import manual edits, emit a structured **Warning** (`CodeStatementPostImportDrift`); otherwise no issue.

3. **Result Structure**
   - `VaultIntegrityReport{Healthy bool, ChecksRun []string, Errors []IntegrityIssue, Warnings []IntegrityIssue}`.
   - `Healthy` is `true` iff `len(Errors) == 0`.

## Out of Scope

- Automatic repair / mutating fixes.
- CLI `check` subcommand — covered in `PL-014`.

## Acceptance Criteria

- [ ] Healthy vault returns `Healthy: true` with 0 errors and all check names listed in `ChecksRun`.
- [ ] Corrupted `raw_artifacts.raw_bytes`, broken FK (injected in test with `PRAGMA foreign_keys = OFF`), invalid `overridden_fields_json`, and rolled-back batch with orphan rows each return a distinct error code and `Healthy: false`.
- [ ] Check performs zero writes against the database.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
