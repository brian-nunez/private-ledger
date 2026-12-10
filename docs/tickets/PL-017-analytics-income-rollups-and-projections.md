# PL-017: Paycheck/FICA/OASDI Rollups & Exact-Integer Per-Account Projections

- **Status:** Blocked by `PL-004`, `PL-007`
- **Phase:** 5 — Pure Analytics, History & Projection Engine (`internal/analytics`)
- **Depends On:** `PL-004`, `PL-007`

## Problem & Goal

Implement pure Go rollups for the Income view (YTD Actual, Est. Full Year, explicit Federal / State / Social Security + OASDI wage-cap status / Medicare / Total FICA) and exact-integer multi-year per-account compounded projections driven by `account_rate_schedules`, plus expose analytics via `cmd/ledger analytics`.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: **zero `float64`** (use `math/big` or exact scaled `int64` integer math with deterministic half-away-from-zero rounding); silent `internal/`; zero `//nolint` or `t.Skip*`.

## Scope & Files

- `internal/analytics/income.go` (new)
- `internal/analytics/projections.go` (new)
- `internal/analytics/income_test.go`, `internal/analytics/projections_test.go` (new)
- `internal/controller/controller.go` (`GetIncomeSummary(ctx, year)`, `ComputeProjections(ctx, years)`)
- `cmd/ledger/cmd_analytics.go` (new: `ledger analytics overview|cashflow|income|projections --format json|table`)

## Contracts & Implementation Details

1. **Income Summary (`GetIncomeSummary(ctx, year int)`)**
   - Rolls up `monthly_income_periods` directly (no ratio approximations):
     - `YTDActual`: exact sum of months where `status == actual`.
     - `EstFullYear`: exact sum of all 12 months (`actual` + `projected`).
     - Fields: `PaycheckGross`, `BonusGross`, `PassiveGross`, `TotalGross`, `PreTax`, `FederalTax`, `StateTax`, `SocialSecurity`, `Medicare`, `TotalFICA` (`SocialSecurity + Medicare`), `TotalTaxes` (`Federal + State + TotalFICA`), `Net` (`max(0, TotalGross - PreTax - TotalTaxes)`), `EffectiveTaxRate` (`MicroPct`).
     - `OASDICapStatus`: `WageCap`, `YTDTaxableWages`, `RemainingToCap`, `CapReached bool`, `CapHitMonth int` (0 if not reached).

2. **Exact-Integer Per-Account Compounded Projections (`ComputeProjections(ctx, startYear, startMonth, years int)`)**
   - Validate `years >= 1 && years <= 50`.
   - For each non-archived account, step month-by-month for `years * 12` months:
     - Look up `account_rate_schedules` for `(account.ID, y, m)`; fall back to `account.AnnualRate` and `account.MonthlyContrib`.
     - Effective annual rate = `rate - account.Fee` (`MicroPct`).
     - Compute monthly growth using exact integer arithmetic (`balance * effectiveAnnualMicroPct / (12 * 1_000_000)` with half-away-from-zero rounding via `math/big.Int` to prevent `int64` overflow on large balances/horizons).
     - Add monthly contribution.
   - Return per-account and portfolio totals by year: `{Year, Balance, CumulativeContributions, CumulativeGrowth}`.

3. **CLI Exposure (`cmd/ledger/cmd_analytics.go`)**
   - Add `ledger analytics overview|cashflow|income|projections --vault <path> [--year <YYYY>] [--years <N>] [--range <6|12|24|all>] [--format table|json]`.

## Out of Scope

- HTTP endpoints (`PL-018`) and UI charts (`PL-020`, `PL-021`).

## Acceptance Criteria

- [ ] Income rollups match exact sums of `monthly_income_periods` down to the cent, with explicit `TotalFICA` and `OASDICapStatus`.
- [ ] Per-account projections honor per-month `account_rate_schedules` overrides and account fees with zero `float64` and zero overflow on 50-year horizons.
- [ ] `ledger analytics ... --format json` outputs valid JSON for all 4 subcommands.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
