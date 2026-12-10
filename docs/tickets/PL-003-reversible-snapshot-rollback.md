# PL-003: Reversible `account_snapshot` Rollback via Pre-Mutation State Capture

- **Status:** Ready
- **Phase:** 1 — Vault Durability, Backup & Zero-Data-Loss Integrity
- **Depends On:** None (ready on `main`)

## Problem & Goal

Currently `internal/ledger/adaptors/sqlite/batch_store.go` rejects rolling back `account_snapshot` batches (`account_snapshot batches cannot be rolled back automatically`) because prior account values are overwritten without being recorded. An accidental or mistaken snapshot import cannot be undone atomically.

Capture pre-mutation account state during `account_snapshot` commits via a new forward-only migration so snapshot batches can be rolled back safely and atomically.

## Non-Negotiable Constraints

- **Never edit `internal/storage/sqlitevault/migrations/0001_initial.sql`.** Add a new forward-only migration `0002_account_snapshot_history.sql`.
- Follow `AGENTS.md`: silent `internal/`, raw SQL only, no `float64` money/rates, zero `//nolint` or `t.Skip*`.

## Scope & Files

- `internal/storage/sqlitevault/migrations/0002_account_snapshot_history.sql` (new)
- `internal/ledger/adaptors/sqlite/batch_store.go`
- `internal/ledger/adaptors/sqlite/batch_store_test.go`
- `internal/ingest/ingest_test.go`
- `internal/storage/sqlitevault/vault_test.go` (verify `0001 -> 0002` migration + pre-migration backup)

## Contracts & Implementation Details

1. **Migration `0002_account_snapshot_history.sql`**
   Create table `account_snapshot_changes`:
   ```sql
   CREATE TABLE account_snapshot_changes (
       id                          TEXT PRIMARY KEY,
       batch_id                    TEXT NOT NULL REFERENCES import_batches(id),
       account_id                  TEXT NOT NULL REFERENCES accounts(id),
       action                      TEXT NOT NULL CHECK (action IN ('created', 'updated')),
       prev_balance_cents          INTEGER,
       prev_annual_rate_micro_pct  INTEGER,
       prev_fee_micro_pct          INTEGER,
       prev_monthly_contrib_cents  INTEGER,
       prev_rate_type              TEXT,
       prev_account_group          TEXT,
       prev_tax_bucket             TEXT,
       new_balance_cents           INTEGER NOT NULL,
       created_at                  TEXT NOT NULL
   );
   CREATE INDEX idx_account_snapshot_changes_batch ON account_snapshot_changes(batch_id);
   ```

2. **Commit path (`CommitAccountSnapshot` in `batch_store.go`)**
   - Inside the existing single commit transaction:
     - When creating a new account, insert an `account_snapshot_changes` row with `action = 'created'` and `new_balance_cents`.
     - When updating an existing account, read its current `current_balance_cents`, `annual_rate_micro_pct`, `fee_micro_pct`, `monthly_contrib_cents`, `rate_type`, `account_group`, `tax_bucket` and insert an `account_snapshot_changes` row with `action = 'updated'` before executing the `UPDATE`.

3. **Rollback path (`rollbackBatchTx` in `batch_store.go`)**
   - Remove the unconditional rejection of `account_snapshot` batches.
   - Conflict guard (when `force == false`): if any account referenced by `account_snapshot_changes` for `batchID` has `accounts.updated_at > batch.committed_at` (modified by a newer batch or manual edit), return `domain.ErrManualOverrideConflict`.
   - For each `action = 'updated'` row: restore all recorded `prev_*` columns on `accounts`, update `updated_at`, and emit an `audit_events` row (`source = 'rollback'`).
   - For each `action = 'created'` row:
     - Check whether the account has any dependent rows in `statements`, `transactions`, or `account_rate_schedules`.
     - If dependents exist, fail with `domain.ErrManualOverrideConflict` (even with `force` — never cascade-delete unrelated statements/transactions).
     - Otherwise delete the account after deleting `account_snapshot_changes` rows for `batchID`.
   - Mark batch `rolled_back` with `rolled_back_at` and emit the batch rollback `audit_events` row.

## Out of Scope

- Changing `import-v1` schema format.

## Acceptance Criteria

- [ ] Importing an `account_snapshot` over existing accounts and rolling it back restores exact prior balances, rates, fees, monthly contributions, rate type, group, and tax bucket.
- [ ] Importing an `account_snapshot` that creates new accounts and rolling it back deletes those accounts cleanly.
- [ ] Rolling back an older snapshot when a newer batch or manual edit modified a touched account fails with `domain.ErrManualOverrideConflict` unless `force == true`.
- [ ] Rolling back a snapshot that created an account which later received statements/transactions refuses to delete the account and fails atomically.
- [ ] `0001 -> 0002` migration runs cleanly on existing v1 vaults with pre-migration backup.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
