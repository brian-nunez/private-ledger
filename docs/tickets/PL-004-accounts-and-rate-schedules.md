# PL-004: Audited Account & `account_rate_schedules` Management

- **Status:** Ready
- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** None (ready on `main`)

## Problem & Goal

Today `accounts` can only be created or updated through imports, and `account_rate_schedules` (already created in `0001_initial.sql`) has zero Go code reading or writing it. Users and agents need explicit, audited account management and per-month rate/contribution schedules (e.g., variable HYSA APY overrides with fill-forward) to keep balances, rates, fees, and projections accurate.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: `domain.Money` (`int64` cents) and `domain.MicroPct` (`int64` 1/10,000th of 1%) only; no `float64`; silent `internal/`; raw SQL only; zero `//nolint` or `t.Skip*`.

## Scope & Files

- `internal/domain/entities.go` (add `AccountRateSchedule`)
- `internal/ledger/ports.go` (add account & rate-schedule repository methods + editable field constants)
- `internal/ledger/service.go` (add service methods + notify `AuditObserver`s)
- `internal/ledger/adaptors/sqlite/accounts.go` (new)
- `internal/ledger/adaptors/sqlite/accounts_test.go` (new)
- `internal/controller/controller.go` (expose account & rate-schedule methods)
- `internal/controller/controller_test.go`

## Contracts & Implementation Details

1. **Domain Type (`internal/domain/entities.go`)**
   ```go
   type AccountRateSchedule struct {
       AccountID      string
       Year           int
       Month          int // 1..12
       Rate           MicroPct
       MonthlyContrib Money
   }
   ```

2. **Account Operations (all writes atomic + emit `domain.AuditEvent` with `AuditSourceManual`)**
   - `GetAccount(ctx, id string) (domain.Account, error)`
   - `ListAccounts(ctx) ([]domain.Account, error)` (already on `ReadRepository`; expose on `Controller`)
   - `CreateAccount(ctx, acct domain.Account, reason string) (domain.Account, domain.AuditEvent, error)`:
     - Validate `Institution != ""`, `Name != ""`, `MaskLast4` empty or 4 digits, valid `AccountGroup`, `TaxBucket`, `RateType`, non-negative `Fee`.
     - Map SQLite `UNIQUE(institution, name, mask_last4)` violation to a typed conflict error.
   - `EditAccountField(ctx, accountID, field, newValue, reason string) (domain.AuditEvent, error)`:
     - Supported fields: `institution`, `name`, `mask_last4`, `account_group`, `tax_bucket`, `rate_type`, `annual_rate_micro_pct`, `fee_micro_pct`, `monthly_contrib_cents`, `current_balance_cents`.
     - Parse & validate exact integer values/enums; update `updated_at`; insert `audit_events` (`entity_type = "account"`).
   - `SetAccountArchived(ctx, accountID string, archived bool, reason string) (domain.AuditEvent, error)`.

3. **Rate Schedule Operations (`account_rate_schedules`)**
   - `ListAccountRateSchedules(ctx, accountID string, year int) ([]domain.AccountRateSchedule, error)` ordered by `year, month`.
   - `UpsertAccountRateSchedule(ctx, sched domain.AccountRateSchedule, reason string) (domain.AuditEvent, error)`:
     - Validate `Year >= 1900 && Year <= 9999`, `Month >= 1 && Month <= 12`, account exists.
   - `FillForwardAccountRate(ctx, accountID string, year, fromMonth int, rate domain.MicroPct, monthlyContrib domain.Money, reason string) ([]domain.AuditEvent, error)`:
     - Atomically upsert months `fromMonth..12` in a single transaction, emitting audit events for each changed month.
   - `DeleteAccountRateSchedule(ctx, accountID string, year, month int, reason string) (domain.AuditEvent, error)`.

4. **Controller Exposure**
   - Wire all read and write methods through `internal/controller/controller.go` and notify registered `AuditObserver`s.

## Out of Scope

- Compounded projection math — covered in `PL-017`.
- CLI commands — covered in `PL-014`.

## Acceptance Criteria

- [ ] Accounts can be created, inspected, listed, edited field-by-field, and archived with full `audit_events` trails.
- [ ] Invalid enums, bad `mask_last4`, invalid money/rate strings, duplicate account keys, and out-of-range months (`<1` or `>12`) fail with typed sentinel errors and zero DB mutation.
- [ ] `FillForwardAccountRate` atomically populates `fromMonth..12` in a single transaction.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
