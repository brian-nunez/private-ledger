# PL-005: Audited Pay-Stub Edits, Override Protection & Manual Entry

- **Status:** Ready
- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** None (ready on `main`)

## Problem & Goal

`pay_stubs` already stores `overridden_fields_json` in `0001_initial.sql`, and `internal/verify/paystubs.go` already flags conflicts when incoming pay stubs match overridden rows. However, there is no service, repository, or controller path to inspect, filter, edit, or reset overrides on pay stubs while preserving the exact pay-stub math invariant.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: `domain.Money` (`int64` cents) only, `domain.Date` (`YYYY-MM-DD`) only, silent `internal/`, raw SQL only, zero `//nolint` or `t.Skip*`.
- **Hard invariant:** every persisted pay stub MUST satisfy `gross - pre_tax - fed - state - ss - med == net` and all withholdings (`pre_tax`, `fed`, `state`, `ss`, `med`) MUST be `>= 0`.

## Scope & Files

- `internal/ledger/ports.go` (add `PayStubFilter`, `PayStubAmounts`, and pay-stub read/mutation methods)
- `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/paystubs.go` (new)
- `internal/ledger/adaptors/sqlite/paystubs_test.go` (new)
- `internal/controller/controller.go`
- `internal/controller/controller_test.go`

## Contracts & Implementation Details

1. **Read Operations**
   - `GetPayStub(ctx, id string) (domain.PayStub, error)`
   - `ListPayStubsFiltered(ctx, filter PayStubFilter) ([]domain.PayStub, error)` where `PayStubFilter` supports optional `Year int`, `Month int`, `StubType domain.StubType`, `Status domain.StubStatus`, `BatchID string`. Ordered by `pay_date DESC, id ASC`.

2. **Audited Metadata Edits (`EditPayStubField`)**
   - Supported metadata fields: `source`, `stub_type`, `status`.
   - Validates non-empty `source` and valid enums (`StubType.Valid()`, `StubStatus.Valid()`).
   - Pins the edited field into `pay_stubs.overridden_fields_json` (deduplicated, sorted), updates `updated_at`, and inserts an `audit_events` row (`entity_type = "pay_stub"`, `source = "manual"`).

3. **Audited Monetary Edits (`EditPayStubAmounts`)**
   - Accepts `PayStubAmounts{Gross, PreTax, Fed, State, SS, Med, Net domain.Money}` and `reason string`.
   - Validates all withholdings `>= 0` and `Gross - PreTax - Fed - State - SS - Med == Net`; rejects violations with `domain.ErrVerificationFailed`.
   - Atomically updates all changed monetary columns, pins every changed column name (`gross_cents`, `pre_tax_cents`, `fed_cents`, `state_cents`, `ss_cents`, `med_cents`, `net_cents`) into `overridden_fields_json`, and emits an `audit_events` row per changed field.

4. **Override Reset (`ResetPayStubOverride`)**
   - Removes `field` from `pay_stubs.overridden_fields_json` and emits an `audit_events` row (`source = "manual"`).

5. **Controller Exposure**
   - Expose `GetPayStub`, `ListPayStubs`, `EditPayStubField`, `EditPayStubAmounts`, and `ResetPayStubOverride` on `Controller` and notify registered `AuditObserver`s.

## Out of Scope

- Monthly income period rollup (`monthly_income_periods`) — covered in `PL-007`.
- CLI subcommands — covered in `PL-014`.

## Acceptance Criteria

- [ ] Saving monetary edits that violate `gross - withholdings == net` or contain negative withholdings fails with `domain.ErrVerificationFailed` and leaves the database untouched.
- [ ] Edited pay stubs record pinned fields in `overridden_fields_json` and emit `audit_events`.
- [ ] Re-importing the same pay stub after a manual edit surfaces a conflict in `verify.Evaluate` instead of overwriting.
- [ ] Rolling back the pay stub's parent batch without `force` fails with `domain.ErrManualOverrideConflict` while overrides are present, and succeeds after `ResetPayStubOverride` clears them.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
