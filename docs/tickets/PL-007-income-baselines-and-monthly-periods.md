# PL-007: `income_baselines`, `monthly_income_periods` State Machine & OASDI Cap Check

- **Status:** Blocked by `PL-005`
- **Phase:** 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage
- **Depends On:** `PL-005`

## Problem & Goal

`income_baselines` and `monthly_income_periods` already exist in `0001_initial.sql`, and `docs/data-architecture.md` specifies both the `Projected <-> Actual` monthly income state machine and the YTD Social Security (OASDI) wage-cap verification check in `internal/verify`, but none of this is implemented in Go yet.

Implement the 3-tier income data model (`IncomeBaseline -> MonthlyIncomePeriod -> PayStub` sync) and wire the OASDI wage-cap sanity check into `internal/verify`.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: exact integer `domain.Money` and `domain.MicroPct` math only (zero `float64`); silent `internal/`; raw SQL only; zero `//nolint` or `t.Skip*`.
- Use the explicit **State** pattern for `MonthlyIncomePeriod` (`Projected <-> Actual`) per `docs/data-architecture.md`.

## Scope & Files

- `internal/domain/entities.go` (add `IncomeBaseline`, `MonthlyIncomePeriod`)
- `internal/domain/enums.go` (add `IncomePeriodStatus`: `actual`, `projected`)
- `internal/ledger/income_state.go` (new: State pattern for `Projected <-> Actual` transitions and mutation guards)
- `internal/ledger/ports.go`, `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/income.go` (new)
- `internal/ledger/adaptors/sqlite/income_test.go` (new)
- `internal/verify/evaluate.go`, `internal/verify/paystubs.go`, `internal/verify/report.go` (add `CodeOASDIWageCapExceeded` warning)
- `internal/controller/controller.go`

## Contracts & Implementation Details

1. **Income Baseline (`income_baselines`)**
   - `UpsertIncomeBaseline(ctx, b domain.IncomeBaseline, reason string) (domain.AuditEvent, error)`
   - `GetIncomeBaseline(ctx, year int) (domain.IncomeBaseline, bool, error)`
   - Validation: `Year >= 1900 && Year <= 9999`, `PaychecksPerYear > 0`, `BonusMonth` in `1..12`, all amounts/rates `>= 0`.

2. **Monthly Income Periods (`monthly_income_periods`) & State Machine**
   - `ListMonthlyIncomePeriods(ctx, year int) ([]domain.MonthlyIncomePeriod, error)` ordered by `month ASC`.
   - `SetMonthlyIncomeStatus(ctx, year, month int, status domain.IncomePeriodStatus, reason string) (domain.AuditEvent, error)` — transitions `projected <-> actual` via State pattern and emits `audit_events`.
   - `EditMonthlyIncomeField(ctx, year, month int, field, newValue, reason string) (domain.AuditEvent, error)` — pins `field` in `overridden_fields_json` and emits `audit_events`.
   - `ResetMonthlyIncomeOverride(ctx, year, month int, field, reason string) (domain.AuditEvent, error)`.
   - `ApplyBaselineToProjectedMonths(ctx, year int, reason string) ([]domain.AuditEvent, error)`:
     - Reads `IncomeBaseline` for `year` and existing 12 months.
     - **Never mutates `status == actual` months** and **never overwrites pinned `overridden_fields_json` fields**.
     - Computes exact integer monthly `pay_cents`, `bonus_cents` (in `bonus_month`), `pre_tax_cents`, `fed_cents`, `state_cents`, `ss_cents`, and `med_cents` using `MicroPct` scaled integer math (`amount * microPct / 1_000_000` with deterministic half-away-from-zero rounding).
     - Tracks cumulative YTD OASDI-taxable gross across months `1..12` (counting `actual` months first): once cumulative wages reach `ss_wage_cap_cents` (when `> 0`), projected `ss_cents` drops to `0` (and partially caps the transition month).
   - `SyncMonthlyPeriodFromPayStubs(ctx, year, month int, reason string) (domain.AuditEvent, error)`:
     - Aggregates `status == actual` rows from `pay_stubs` in `(year, month)` into `monthly_income_periods`, skipping pinned fields in `overridden_fields_json`.

3. **OASDI Wage-Cap Check in `internal/verify`**
   - Extend `verify.ExistingDataReader` with `GetIncomeBaseline(ctx, year int) (domain.IncomeBaseline, bool, error)` and `YTDPayStubTotals(ctx, year int) (gross domain.Money, ss domain.Money, err error)`.
   - When verifying `pay_stubs`, if an `IncomeBaseline` exists for `pay_date.Year` with `SSWageCap > 0`:
     - Compute `maxSS = round(SSWageCap * SSRate)`.
     - If existing YTD `ss` + incoming `ss` exceeds `maxSS` (or incoming `ss > 0` when existing YTD `gross >= SSWageCap`), append a **Warning** (`CodeOASDIWageCapExceeded`) to `verify.Report` without blocking commit.

## Out of Scope

- Annual/YTD summary rollups for the Income page — covered in `PL-017`.

## Acceptance Criteria

- [ ] `ApplyBaselineToProjectedMonths` leaves `actual` months and manually overridden fields untouched.
- [ ] Social Security withholding drops to `0` in exact integer cents once cumulative YTD wages cross `ss_wage_cap_cents`.
- [ ] `verify.Evaluate` emits `CodeOASDIWageCapExceeded` warning when incoming pay stubs exceed the configured OASDI cap.
- [ ] All mutations emit `audit_events` and notify `AuditObserver`s.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
