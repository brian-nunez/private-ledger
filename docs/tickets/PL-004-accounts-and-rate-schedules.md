# PL-004: Audited Account & `account_rate_schedules` Management

- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** None

## Problem & Goal

Currently `accounts` can only be created or updated through imports, and `account_rate_schedules` (already created in `0001_initial.sql:40-47`) has zero Go code. Add audited CRUD for accounts and per-month rate/contribution schedules (including fill-forward) across `internal/domain`, `internal/ledger`, `internal/ledger/adaptors/sqlite`, and `internal/controller`.

## Scope & Files

- `internal/domain/entities.go` (`AccountRateSchedule`)
- `internal/ledger/ports.go`, `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/accounts.go` (new)
- `internal/controller/controller.go`

## Non-Negotiable Constraints

- Follow `AGENTS.md`: `domain.Money` (`int64` cents) and `domain.MicroPct` (`int64` scaled basis points) only; zero `float64`; silent `internal/`; raw SQL only; zero `//nolint` or `t.Skip*`.

## Out of Scope

- Multi-year compounded projection math (`PL-017`).
- CLI subcommands (`PL-014`).

## Acceptance Criteria: Audited Account & `account_rate_schedules` Management

### Drafted Criteria

GIVEN a valid `domain.Account` payload with unique `(institution, name, mask_last4)`
WHEN `Controller.CreateAccount(ctx, acct, reason)` is called
THEN the account is persisted in `accounts` and an `audit_events` row (`entity_type = 'account'`, `source = 'manual'`) is persisted and sent to registered `AuditObserver`s

GIVEN an existing account ID and a supported editable field (`institution`, `name`, `mask_last4`, `account_group`, `tax_bucket`, `rate_type`, `annual_rate_micro_pct`, `fee_micro_pct`, `monthly_contrib_cents`, `current_balance_cents`)
WHEN `Controller.EditAccountField(ctx, accountID, field, newValue, reason)` is called with a valid value
THEN the field and `updated_at` are updated atomically and an `audit_events` row recording `old_value` and `new_value` is persisted

GIVEN an existing account ID
WHEN `Controller.SetAccountArchived(ctx, accountID, true, reason)` is called
THEN `accounts.archived` is set to `1` and an `audit_events` row is persisted

GIVEN an existing account ID and a valid `(year, month)` where `month` is between `1` and `12`
WHEN `Controller.UpsertAccountRateSchedule(ctx, sched, reason)` is called
THEN the row in `account_rate_schedules` is inserted or updated with exact `rate_micro_pct` and `monthly_contrib_cents` and an `audit_events` row is emitted

GIVEN an existing account ID, a year, and `fromMonth = 6`
WHEN `Controller.FillForwardAccountRate(ctx, accountID, year, 6, rate, contrib, reason)` is called
THEN months `6` through `12` in `account_rate_schedules` are upserted in a single SQLite transaction with audit events recorded for each modified month

### Suggested Edge Cases Not Yet Covered

GIVEN an account already exists with the same `(institution, name, mask_last4)`
WHEN `Controller.CreateAccount` is called with that duplicate key
THEN the call fails with a typed conflict error and no row or audit event is inserted
- Why: enforces the `UNIQUE (institution, name, mask_last4)` constraint cleanly as a domain error rather than a raw driver error.

GIVEN a `mask_last4` value that is neither empty nor exactly 4 ASCII digits (e.g., `"123"`, `"abcd"`)
WHEN `CreateAccount` or `EditAccountField` is called
THEN the call fails with a validation error and mutates no rows
- Why: maintains parity with `internal/verify/statement.go` mask validation.

GIVEN an `AccountRateSchedule` with `Month = 0` or `Month = 13`
WHEN `UpsertAccountRateSchedule` or `FillForwardAccountRate` is called
THEN the call fails with a validation error before executing SQL
- Why: prevents invalid calendar months from reaching DB check constraints.

GIVEN a non-existent `accountID`
WHEN `EditAccountField`, `UpsertAccountRateSchedule`, or `DeleteAccountRateSchedule` is called
THEN the call fails with `domain.ErrNotFound`
- Why: distinguishes missing accounts from validation errors.

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql:22-47`, `internal/domain/entities.go:4-19`, `internal/ledger/ports.go`.
- **External proof:** SQLite repository and controller integration tests verifying atomic writes, `audit_events` rows, `AuditObserver` delivery, and rollback on failure, plus `make check && make test-fuzz && make test-mutation`.
