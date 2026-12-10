# PL-005: Audited Pay-Stub Edits, Override Protection & Manual Entry

- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** None

## Problem & Goal

`pay_stubs` already includes `overridden_fields_json` in `0001_initial.sql:110-128`, and `internal/verify/paystubs.go:167-180` already flags conflicts on re-import when a pay stub has overridden fields. However, there is no service, repository, or controller path to inspect, filter, edit, or reset overrides on pay stubs while preserving the exact pay-stub math invariant.

## Scope & Files

- `internal/ledger/ports.go` (`PayStubFilter`, `PayStubAmounts`, read/mutation methods)
- `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/paystubs.go` (new)
- `internal/controller/controller.go`

## Non-Negotiable Constraints

- Follow `AGENTS.md`: `domain.Money` (`int64` cents) and `domain.Date` (`YYYY-MM-DD`) only; zero `float64`; silent `internal/`; raw SQL only; zero `//nolint` or `t.Skip*`.
- Hard math invariant: every persisted pay stub must satisfy `gross - pre_tax - fed - state - ss - med == net` with all withholdings `>= 0`.

## Out of Scope

- Monthly income period rollups (`PL-007`).
- CLI subcommands (`PL-014`).

## Acceptance Criteria: Audited Pay-Stub Edits, Override Protection & Manual Entry

### Drafted Criteria

GIVEN committed pay stubs spanning multiple years, months, stub types, and statuses
WHEN `Controller.ListPayStubs(ctx, filter)` is called with any combination of `Year`, `Month`, `StubType`, `Status`, and `BatchID`
THEN only matching pay stubs are returned ordered by `pay_date DESC, id ASC`

GIVEN an existing pay stub in `pay_stubs`
WHEN `Controller.EditPayStubField(ctx, id, field, newValue, reason)` is called for a valid metadata field (`source`, `stub_type`, `status`)
THEN the column is updated, `field` is added to `overridden_fields_json` (deduplicated and sorted), and an `audit_events` row (`entity_type = 'pay_stub'`, `source = 'manual'`) is persisted and emitted to `AuditObserver`s

GIVEN an existing pay stub and a `PayStubAmounts` struct satisfying `Gross - PreTax - Fed - State - SS - Med == Net` with all withholdings `>= 0`
WHEN `Controller.EditPayStubAmounts(ctx, id, amounts, reason)` is called
THEN all changed monetary columns are updated atomically, every changed column name is pinned in `overridden_fields_json`, and one `audit_events` row is recorded per changed field

GIVEN a pay stub with a pinned field in `overridden_fields_json`
WHEN `Controller.ResetPayStubOverride(ctx, id, field, reason)` is called
THEN `field` is removed from `overridden_fields_json` and an `audit_events` row (`source = 'manual'`) is persisted

GIVEN a pay stub that has been manually edited so `overridden_fields_json` is non-empty
WHEN the same pay stub is later evaluated by `verify.Evaluate` during a re-import
THEN `verify.Report.Conflicts` contains a conflict naming that pay stub ID and its overridden fields

### Suggested Edge Cases Not Yet Covered

GIVEN a `PayStubAmounts` update where `Gross - PreTax - Fed - State - SS - Med != Net`
WHEN `Controller.EditPayStubAmounts` is called
THEN the call fails with `domain.ErrVerificationFailed` and no column, override, or audit row is modified
- Why: prevents manual edits from breaking the core pay-stub accounting identity.

GIVEN a `PayStubAmounts` update with any negative withholding (`PreTax`, `Fed`, `State`, `SS`, or `Med` `< 0`)
WHEN `Controller.EditPayStubAmounts` is called
THEN the call fails with `domain.ErrVerificationFailed` and leaves the pay stub untouched
- Why: enforces parity with `internal/verify/paystubs.go:105-126`.

GIVEN a pay stub belonging to a committed batch that has at least one pinned override
WHEN `Controller.Rollback(ctx, batchID, false)` is called
THEN the rollback fails with `domain.ErrManualOverrideConflict`
- Why: ensures pay-stub manual edits receive the same rollback protection as transaction manual edits.

GIVEN a `ResetPayStubOverride` call for a field that is not currently in `overridden_fields_json`
WHEN `Controller.ResetPayStubOverride` is called
THEN the call succeeds idempotently (or returns a defined sentinel — confirm consistency with `ResetTransactionOverride` in `internal/ledger/adaptors/sqlite/mutations.go`) without corrupting `overridden_fields_json`
- Why: guarantees identical semantics between transaction and pay-stub override resets.

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql:110-128`, `internal/verify/paystubs.go:105-180`, `internal/ledger/adaptors/sqlite/mutations.go`.
- **External proof:** SQLite + controller + verify integration tests covering edit -> re-import conflict -> rollback block -> reset override -> rollback success, plus `make check && make test-fuzz && make test-mutation`.
