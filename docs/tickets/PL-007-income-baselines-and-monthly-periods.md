# PL-007: `income_baselines`, `monthly_income_periods` State Machine & OASDI Cap Check

- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** `PL-005`

## Problem & Goal

`income_baselines` and `monthly_income_periods` already exist in `0001_initial.sql:130-159`, and `docs/data-architecture.md` specifies both the `Projected <-> Actual` monthly income state machine and the YTD Social Security (OASDI) wage-cap verification check in `internal/verify`, but neither is implemented in Go yet.

Implement the 3-tier income persistence layer (`IncomeBaseline -> MonthlyIncomePeriod -> PayStub` sync) using the explicit **State** pattern, and wire the OASDI wage-cap sanity check into `internal/verify`.

## Scope & Files

- `internal/domain/entities.go` (`IncomeBaseline`, `MonthlyIncomePeriod`)
- `internal/domain/enums.go` (`IncomePeriodStatus`: `actual`, `projected`)
- `internal/ledger/income_state.go` (new: State pattern for `Projected <-> Actual`)
- `internal/ledger/ports.go`, `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/income.go` (new)
- `internal/verify/evaluate.go`, `internal/verify/paystubs.go`, `internal/verify/report.go` (`CodeOASDIWageCapExceeded`)
- `internal/controller/controller.go`

## Non-Negotiable Constraints

- Follow `AGENTS.md`: exact integer `domain.Money` and `domain.MicroPct` math only (zero `float64`); silent `internal/`; raw SQL only; zero `//nolint` or `t.Skip*`.

## Out of Scope

- Annual/YTD summary rollups for the Income page (`PL-017`).

## Acceptance Criteria: `income_baselines`, `monthly_income_periods` & OASDI Cap Check

### Drafted Criteria

GIVEN a valid `domain.IncomeBaseline` (`PaychecksPerYear > 0`, `BonusMonth` in `1..12`, non-negative amounts and rates)
WHEN `Controller.UpsertIncomeBaseline(ctx, baseline, reason)` is called
THEN the row is persisted in `income_baselines` and an `audit_events` row (`source = 'manual'`) is recorded

GIVEN an `IncomeBaseline` for `year` and 12 months in `monthly_income_periods` where months 1–10 are `actual` and months 11–12 are `projected`
WHEN `Controller.ApplyBaselineToProjectedMonths(ctx, year, reason)` is called
THEN months 1–10 (`actual`) are not modified

GIVEN an `IncomeBaseline` for `year` with `SSWageCap > 0` and cumulative YTD wages from earlier months that cross `SSWageCap` in month 11
WHEN `Controller.ApplyBaselineToProjectedMonths(ctx, year, reason)` computes projected months 11 and 12
THEN month 11's `ss_cents` is capped to the remaining taxable wage portion and month 12's `ss_cents` is `0`

GIVEN a `monthly_income_periods` row in state `projected`
WHEN `Controller.SetMonthlyIncomeStatus(ctx, year, month, domain.IncomePeriodStatusActual, reason)` is called
THEN the row's `status` transitions to `actual` and an `audit_events` row is recorded

GIVEN `actual` rows in `pay_stubs` for `(year, month)` and a `monthly_income_periods` row with no pinned overrides
WHEN `Controller.SyncMonthlyPeriodFromPayStubs(ctx, year, month, reason)` is called
THEN the monthly period's pay, bonus, passive, pre-tax, federal, state, SS, and Medicare totals equal the exact sum of those `actual` pay stubs

GIVEN an `IncomeBaseline` for `year` with `SSWageCap > 0` and existing YTD `pay_stubs` whose gross has already reached `SSWageCap`
WHEN `verify.Evaluate` validates an incoming `pay_stubs` payload for `year` with `social_security > 0`
THEN `verify.Report.Warnings` includes `CodeOASDIWageCapExceeded` while `verify.Report.Errors` remains empty

### Suggested Edge Cases Not Yet Covered

GIVEN a `projected` month in `monthly_income_periods` where `fed_cents` is pinned in `overridden_fields_json`
WHEN `ApplyBaselineToProjectedMonths` runs for that year
THEN `fed_cents` keeps its pinned value while unpinned fields are recalculated from the baseline
- Why: ensures manual projections on individual cells are never silently overwritten by bulk recalculation.

GIVEN an `IncomeBaseline` with `PaychecksPerYear == 0` or `BonusMonth == 13` or a negative rate
WHEN `UpsertIncomeBaseline` is called
THEN the call fails with a validation error and writes no rows
- Why: guards against division by zero and DB check-constraint failures.

GIVEN no `IncomeBaseline` exists for `year`
WHEN `verify.Evaluate` validates incoming `pay_stubs` for `year`
THEN verification succeeds without emitting a false `CodeOASDIWageCapExceeded` warning
- Why: pay stubs must remain importable even before a user configures an annual baseline.

GIVEN a `monthly_income_periods` row already in state `actual`
WHEN `SetMonthlyIncomeStatus(ctx, year, month, domain.IncomePeriodStatusActual, reason)` is called again
THEN the state machine rejects or handles the same-state transition deterministically without corrupting state (consistent with `internal/ingest/batch.go` transition semantics)
- Why: prevents noisy duplicate audit events or undefined state transitions.

### Open Questions

- When `ApplyBaselineToProjectedMonths` splits annual `base_salary_cents` across 12 months with bi-weekly pay (`paychecks_per_year = 26`), should projected months use `paychecks_count` already stored on each month row (e.g., 2 vs. 3 paycheck months) or default to `base_salary_cents / 12` when `paychecks_count == 0`?

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql:130-159`, `docs/data-architecture.md:14,64,104-105`, `internal/verify/paystubs.go`.
- **External proof:** Exact-cent unit tests for OASDI cap crossing (including partial-cap month and zero-SS post-cap month), SQLite state-transition tests, and `verify.Evaluate` warning tests, plus `make check && make test-fuzz && make test-mutation`.
