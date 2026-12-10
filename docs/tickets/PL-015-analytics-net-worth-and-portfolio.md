# PL-015: Historical Net Worth, Asset Mix, Tax Buckets & Cash/Yield Analytics

- **Status:** Blocked by `PL-004`
- **Phase:** 5 — Pure Analytics, History & Projection Engine (`internal/analytics`)
- **Depends On:** `PL-004`

## Problem & Goal

Build the pure Go analytics package `internal/analytics` to derive historical net worth, asset mix, tax buckets, cash/yield/runway, and portfolio performance from canonical ledger data (statements, snapshots, accounts, transactions)—so neither the CLI nor future UIs ever hardcode arrays or compute financial math in JavaScript.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: **zero `float64` for money or rates** (`domain.Money` and `domain.MicroPct` only), `domain.Date` only, silent `internal/` package (zero I/O, zero SQLite imports), zero `//nolint` or `t.Skip*`.
- **Protected guardrail notice:** introducing the new `internal/analytics` package requires maintainer approval to register `internal/analytics` in `internal/domain/boundary_test.go` (allowed imports: `internal/domain`, `internal/ledger`; pure stdlib).

## Scope & Files

- `internal/analytics/overview.go` (new)
- `internal/analytics/overview_test.go` (new)
- `internal/controller/controller.go` (`GetOverviewAnalytics(ctx, rangeMonths int)`)
- `internal/domain/boundary_test.go` (register `internal/analytics` — requires maintainer approval)

## Contracts & Implementation Details

1. **Net Worth History (`rangeMonths`: `6`, `12`, `24`, or `0` for all)**
   - Reconstruct month-end balances per active account from committed `statements` (`closing_balance_cents`), `account_snapshot_changes`, and latest `accounts.current_balance_cents`, carrying forward the last known balance for months without a new statement.
   - Return `[]NetWorthPoint{Year, Month, Total, Cash, Brokerage, Retirement domain.Money}` plus period-over-period delta (`Money`) and growth rate (`MicroPct`).

2. **Asset Mix & Tax Buckets**
   - Group active (non-archived) accounts by `AccountGroup` (`cash`, `brokerage`, `retirement`) and `TaxBucket` (`taxable`, `tax_deferred`, `tax_free`).
   - Return exact `Money` totals and `MicroPct` shares (guarding against `total == 0`).

3. **Cash & Yield Split**
   - Compute total cash balance, balance-weighted APY (`MicroPct`), estimated monthly interest (`Money`, exact integer math), and cash runway in tenths of months (based on trailing average monthly spending passed in or computed).

4. **Contributions vs. Market Growth & Account Returns (`%`)**
   - Separate net contributions (cash flows into brokerage/retirement accounts) from market-value change (`closing - opening - net_contributions`) so managed vs. self-directed return `%` (`MicroPct`) and contributions-vs-growth series are derived strictly from ledger history.

## Out of Scope

- Cash flow / spending trends / contribution caps — covered in `PL-016`.
- Income rollups & multi-year projections — covered in `PL-017`.
- HTTP/UI rendering — covered in Phase 6.

## Acceptance Criteria

- [ ] Empty vault returns zero-valued structs with zero divide-by-zero panics.
- [ ] All sums, ratios, and weighted APYs use exact integer `Money` and `MicroPct` math (zero `float64`).
- [ ] Golden multi-account, multi-year fixture tests verify net worth, asset mix, tax buckets, cash/yield, and return calculations.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
