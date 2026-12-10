# PL-017: Paycheck/FICA/OASDI Rollups & Exact-Integer Per-Account Projections

- **Phase:** 5 — Pure Analytics, History & Projection Engine (`internal/analytics`)
- **Depends On:** `PL-004`, `PL-007`

## Problem & Goal

Implement pure Go rollups for the Income view (YTD Actual, Est. Full Year, explicit Federal / State / Social Security + OASDI wage-cap status / Medicare / Total FICA) and exact-integer multi-year per-account compounded projections driven by `account_rate_schedules`, plus expose all analytics via `cmd/ledger analytics`.

## Scope & Files

- `internal/analytics/income.go` (new)
- `internal/analytics/projections.go` (new)
- `internal/controller/controller.go` (`GetIncomeSummary`, `ComputeProjections`)
- `cmd/ledger/cmd_analytics.go` (new: `ledger analytics overview|cashflow|income|projections`)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: **zero `float64`** (use `math/big.Int` or scaled `int64` with deterministic half-away-from-zero rounding); silent `internal/`; zero `//nolint` or `t.Skip*`.

## Out of Scope

- Tax-bracket simulation beyond the configured `IncomeBaseline` rates.
- HTTP endpoints (`PL-018`) and UI charts (`PL-020`, `PL-021`).

## Acceptance Criteria: Income Rollups & Exact-Integer Projections

### Drafted Criteria

GIVEN 12 rows in `monthly_income_periods` for `year` containing both `actual` and `projected` months
WHEN `Controller.GetIncomeSummary(ctx, year)` is called
THEN `YTDActual` equals the exact cent sum of all `actual` months and `EstFullYear` equals the exact cent sum of all 12 months with explicit `PaycheckGross`, `BonusGross`, `PassiveGross`, `PreTax`, `FederalTax`, `StateTax`, `SocialSecurity`, `Medicare`, `TotalFICA`, `TotalTaxes`, `Net`, and `EffectiveTaxRate`

GIVEN an `IncomeBaseline` for `year` with `SSWageCap > 0` and monthly income periods whose cumulative gross reaches `SSWageCap` in month `M`
WHEN `Controller.GetIncomeSummary(ctx, year)` is called
THEN `OASDICapStatus` reports `CapReached == true`, `CapHitMonth == M`, `WageCap`, `YTDTaxableWages`, and `RemainingToCap == 0`

GIVEN active accounts with balances, `annual_rate_micro_pct`, `fee_micro_pct`, `monthly_contrib_cents`, and optional per-month overrides in `account_rate_schedules`
WHEN `Controller.ComputeProjections(ctx, startYear, startMonth, years)` is called for `years` in `1..50`
THEN each month's balance compounds using `(monthlyOverrideRate or annualRate) - fee` in exact integer math (`math/big.Int`) plus `monthlyContrib`, returning per-account and portfolio totals for each year

GIVEN a vault with analytics data
WHEN `ledger analytics overview|cashflow|income|projections --vault <path> --format json` is invoked
THEN each subcommand exits `0` and writes a valid JSON envelope containing the corresponding analytics payload

### Suggested Edge Cases Not Yet Covered

GIVEN `ComputeProjections` called with `years < 1` or `years > 50` or `startMonth` outside `1..12`
WHEN `Controller.ComputeProjections` runs
THEN the call fails with a typed validation error
- Why: bounds projection horizons to prevent accidental DoS or invalid dates.

GIVEN a large starting balance (e.g., `$100,000,000.00`) projected over `50` years at `12.00%`
WHEN `ComputeProjections` runs
THEN intermediate multiplication uses `math/big.Int` so no `int64` overflow occurs
- Why: prevents silent integer wrap-around on long-horizon compounding.

GIVEN a year with zero rows in `monthly_income_periods` and no `income_baselines` row
WHEN `Controller.GetIncomeSummary(ctx, year)` is called
THEN it returns zero-valued totals, `EffectiveTaxRate == 0`, and `OASDICapStatus.CapReached == false` without error or divide-by-zero
- Why: handles unconfigured years cleanly for both CLI and UI.

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql:40-47,130-159`, `docs/product-overview.md:41-47`.
- **External proof:** Exact-cent unit tests comparing integer compounding against an independent `math/big.Rat` reference calculation, CLI JSON output tests, plus `make check && make test-fuzz && make test-mutation`.
