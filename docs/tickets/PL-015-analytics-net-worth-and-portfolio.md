# PL-015: Historical Net Worth, Asset Mix, Tax Buckets & Cash/Yield Analytics

- **Phase:** 5 — Pure Analytics, History & Projection Engine (`internal/analytics`)
- **Depends On:** `PL-004`

## Problem & Goal

Build the pure, silent Go package `internal/analytics` to compute historical net worth, asset mix, tax-bucket breakdown, cash/yield/runway, and contributions-vs-market-growth / account return percentages strictly from canonical ledger data—replacing the hardcoded `HISTORY` array shown in `spike/ux-prototype`.

## Scope & Files

- `internal/analytics/overview.go` (new)
- `internal/analytics/overview_test.go` (new)
- `internal/controller/controller.go` (`GetOverviewAnalytics`)
- `internal/domain/boundary_test.go` (register `internal/analytics` as pure stdlib + `internal/domain`, `internal/ledger` — **protected guardrail path**)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: **zero `float64` for money or rates** (`domain.Money` and `domain.MicroPct` only), `domain.Date` only, silent `internal/` (zero I/O, zero SQLite imports), zero `//nolint` or `t.Skip*`.

## Out of Scope

- Cash flow / spending trends / contribution caps (`PL-016`).
- Income rollups & multi-year projections (`PL-017`).
- HTTP/UI rendering (Phase 6).

## Acceptance Criteria: Historical Net Worth, Asset Mix, Tax Buckets & Cash/Yield

### Drafted Criteria

GIVEN active accounts with committed historical statements and/or snapshot changes spanning multiple months
WHEN `Controller.GetOverviewAnalytics(ctx, rangeMonths)` is called with `rangeMonths` in `{6, 12, 24, 0}`
THEN `NetWorthHistory` contains one point per month in the requested window with exact `Total`, `Cash`, `Brokerage`, and `Retirement` balances carrying forward the last known balance for any account missing a statement in an intermediate month

GIVEN active (non-archived) accounts across `cash`, `brokerage`, and `retirement` groups and `taxable`, `tax_deferred`, and `tax_free` tax buckets
WHEN `Controller.GetOverviewAnalytics(ctx, rangeMonths)` is called
THEN `AssetMix` and `TaxBuckets` sum to the exact total active balance and each bucket's share is computed in exact integer `domain.MicroPct`

GIVEN active `cash` accounts with balances and `annual_rate_micro_pct` values plus trailing monthly spending
WHEN `Controller.GetOverviewAnalytics(ctx, rangeMonths)` is called
THEN `CashYield` reports total cash (`Money`), balance-weighted APY (`MicroPct`), estimated monthly interest (`Money`), and runway months (in tenths)

GIVEN brokerage and retirement statements with opening balances, transactions (contributions), and closing balances
WHEN `Controller.GetOverviewAnalytics(ctx, rangeMonths)` is called
THEN `ContributionsVsGrowth` separates cumulative net contributions from cumulative market change (`closing - opening - net_contributions`) and per-account return `%` is reported in `domain.MicroPct`

### Suggested Edge Cases Not Yet Covered

GIVEN an empty vault with zero accounts and zero statements
WHEN `Controller.GetOverviewAnalytics(ctx, 12)` is called
THEN it returns zero-valued totals, empty slices, and `0` shares/runway without dividing by zero or panicking
- Why: guarantees clean behavior on a newly initialized vault.

GIVEN archived accounts (`archived == true`) that still have historical statements
WHEN `Controller.GetOverviewAnalytics` computes current `AssetMix` and `TaxBuckets`
THEN archived accounts are excluded from current active mix while historical net-worth points for months when they were active remain accurate
- Why: prevents closed accounts from distorting current portfolio allocation while preserving historical net worth.

GIVEN trailing monthly spending is `0` while cash balance is positive
WHEN `CashYield` computes runway
THEN runway is reported as `nil` / `0` (not infinity or panic)
- Why: avoids divide-by-zero when no spending transactions have been categorized yet.

### Open Questions

- **Guardrail approval (BIG decision):** Adding `internal/analytics` requires registering it in protected file `internal/domain/boundary_test.go`. Confirm maintainer approval before editing `boundary_test.go`.

### Verification Oracle

- **Raw source of truth:** `internal/domain/entities.go`, `internal/domain/money.go`, `internal/domain/micropct.go`, `docs/product-overview.md:36-39`.
- **External proof:** Hand-verified golden multi-account, multi-year fixture tests asserting exact cents and `MicroPct` values, plus `make check && make test-fuzz && make test-mutation`.
