# PL-003: Reversible `account_snapshot` Rollback via Pre-Mutation State Capture

- **Phase:** 1 — Vault Durability, Backup & Zero-Data-Loss Integrity
- **Depends On:** None

## Problem & Goal

Currently `internal/ledger/adaptors/sqlite/batch_store.go:358-363` unconditionally rejects rolling back `account_snapshot` batches because prior account values are overwritten without being saved. An accidental snapshot import cannot be undone atomically.

Add a forward-only migration (`0002_account_snapshot_history.sql`) to capture pre-mutation account state during snapshot commits and enable atomic, conflict-safe rollback of `account_snapshot` batches.

## Scope & Files

- `internal/storage/sqlitevault/migrations/0002_account_snapshot_history.sql` (new)
- `internal/ledger/adaptors/sqlite/batch_store.go`
- `internal/ledger/adaptors/sqlite/batch_store_test.go`
- `internal/ingest/ingest_test.go`

## Non-Negotiable Constraints

- **Never edit `0001_initial.sql`.** All schema additions go in `0002_account_snapshot_history.sql`.
- Follow `AGENTS.md`: exact integer `domain.Money` / `domain.MicroPct`, silent `internal/`, raw SQL only, zero `//nolint` or `t.Skip*`.

## Out of Scope

- Changing the `import-v1` JSON schema format.

## Acceptance Criteria: Reversible `account_snapshot` Rollback

### Drafted Criteria

GIVEN an existing account with known balance, annual rate, fee, monthly contribution, rate type, group, and tax bucket
WHEN an `account_snapshot` batch updating that account is committed
THEN an `account_snapshot_changes` row with `action = 'updated'` is persisted in the same transaction recording all prior field values

GIVEN a committed `account_snapshot` batch that updated existing accounts and no subsequent edits or batches touched those accounts
WHEN `RollbackBatch(ctx, batchID, false)` is called
THEN every updated account is restored to its exact prior balance, annual rate, fee, monthly contribution, rate type, group, and tax bucket

GIVEN a committed `account_snapshot` batch that updated existing accounts
WHEN `RollbackBatch(ctx, batchID, false)` succeeds
THEN the batch transitions to `rolled_back` with `rolled_back_at` set and an `audit_events` row with `source = 'rollback'` is recorded

GIVEN a committed `account_snapshot` batch that created a new account with no dependent statements, transactions, or rate schedules
WHEN `RollbackBatch(ctx, batchID, false)` is called
THEN the created account and its `account_snapshot_changes` rows are deleted atomically and the batch state becomes `rolled_back`

### Suggested Edge Cases Not Yet Covered

GIVEN a committed `account_snapshot` batch whose touched account was later modified by a newer batch or manual edit (`accounts.updated_at > batch.committed_at`)
WHEN `RollbackBatch(ctx, batchID, false)` is called
THEN the rollback aborts with `domain.ErrManualOverrideConflict` and leaves all account rows unchanged
- Why: prevents silently clobbering newer balances or manual edits when rolling back an older snapshot.

GIVEN a committed `account_snapshot` batch whose touched account was later modified
WHEN `RollbackBatch(ctx, batchID, true)` is called
THEN the rollback restores the prior snapshot values and records a `forced batch rollback` audit event
- Why: provides an explicit escape hatch when the caller intentionally overrides the conflict guard.

GIVEN a committed `account_snapshot` batch that created an account which later received committed statements or transactions from another batch
WHEN `RollbackBatch(ctx, batchID, true)` is called
THEN the rollback aborts with `domain.ErrManualOverrideConflict` and does not delete the account or its dependent records
- Why: prevents cascade-deleting unrelated financial history even under `--force`.

GIVEN an existing v1 SQLite vault on disk migrated only through `0001_initial.sql`
WHEN the vault is opened with migration `0002_account_snapshot_history.sql` present and `backupDir` configured
THEN a pre-migration backup is created and `account_snapshot_changes` is created without altering existing rows
- Why: proves forward-only migration safety on existing user vaults.

### Verification Oracle

- **Raw source of truth:** `internal/ledger/adaptors/sqlite/batch_store.go:309-425`, `internal/storage/sqlitevault/migrations/0001_initial.sql:22-38`.
- **External proof:** SQLite transaction tests verifying before/after account rows, `audit_events`, conflict refusal, and v1->v2 migration upgrade on a real disk vault, plus `make check && make test-fuzz && make test-mutation`.
