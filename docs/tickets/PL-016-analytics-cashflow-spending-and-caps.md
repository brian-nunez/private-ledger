# PL-016: Cash Flow, Savings Rate, Spending Trends & Annual Contribution Caps

- **Phase:** 5 — Pure Analytics, History & Projection Engine (`internal/analytics`)
- **Depends On:** `PL-006`

## Problem & Goal

Implement pure Go analytics for monthly cash flow, savings rate, 2-level bucket/merchant-group spending trends (strictly respecting `flow_types.behavior` so investments and transfers never inflate spending), and annual tax-advantaged contribution cap tracking (`401(k)`, `Roth IRA`, `HSA`) backed by a forward-only migration `0003_contribution_caps.sql`.

## Scope & Files

- `internal/storage/sqlitevault/migrations/0003_contribution_caps.sql` (new)
- `internal/domain/entities.go` (`ContributionCap`)
- `internal/ledger/ports.go`, `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/caps.go` (new)
- `internal/analytics/cashflow.go` (new)
- `internal/controller/controller.go`

## Non-Negotiable Constraints

- **Never edit applied migrations (`0001_initial.sql`, `0002_*.sql`).** Add `0003_contribution_caps.sql`.
- Follow `AGENTS.md`: exact integer `domain.Money` and `domain.MicroPct` only (zero `float64`); silent `internal/`; raw SQL only; zero `//nolint` or `t.Skip*`.

## Out of Scope

- UI rendering (`PL-020`).

## Acceptance Criteria: Cash Flow, Spending Trends & Annual Contribution Caps

### Drafted Criteria

GIVEN transactions assigned to `flow_types` spanning `income`, `spending`, `invested`, and `neutral` behaviors across multiple months
WHEN `Controller.GetCashFlowAnalytics(ctx, rangeMonths)` is called
THEN each month's `Spending` includes only `spending`-behavior transactions, `Income` includes only `income`-behavior transactions, and `invested` / `neutral` transactions are excluded from `Spending`

GIVEN a month with positive `Income` and non-negative `Spending`
WHEN `GetCashFlowAnalytics` computes `NetSavings` and `SavingsRate`
THEN `NetSavings` equals `Income - Spending` and `SavingsRate` equals `(NetSavings / Income)` in exact integer `domain.MicroPct`

GIVEN `spending`-behavior transactions categorized into `buckets` and `merchant_groups` across consecutive periods
WHEN `GetCashFlowAnalytics` computes `SpendingTrends`
THEN each bucket reports total `Amount`, share of total spending (`MicroPct`), 2-level `MerchantGroup` subtotals, and period-over-period drift (`MicroPct`)

GIVEN a valid `ContributionCap` for `(year, label, account_id, annual_cap_cents)`
WHEN `Controller.SaveContributionCap(ctx, cap, reason)` is called
THEN the cap is persisted in `contribution_caps` with an `audit_events` row (`source = 'manual'`)

GIVEN configured `contribution_caps` for `year` and `invested`-behavior transactions targeting the linked accounts in `year`
WHEN `GetCashFlowAnalytics` computes `ContributionCapProgress` for `year`
THEN each cap reports exact `YTD`, `Cap`, `Remaining` (`max(0, Cap - YTD)`), and `PctUsed` (`MicroPct`)

### Suggested Edge Cases Not Yet Covered

GIVEN a month where `Income == 0` and `Spending > 0`
WHEN `GetCashFlowAnalytics` computes `SavingsRate`
THEN `SavingsRate` is `0` without dividing by zero
- Why: avoids divide-by-zero when an account has expenses before income is imported.

GIVEN a `ContributionCap` with `AnnualCapCents == 0`
WHEN `ContributionCapProgress` is computed
THEN `PctUsed` is `0` without dividing by zero
- Why: prevents panics on placeholder or disabled caps.

GIVEN transactions with `flow_type_id == NULL` (uncategorized)
WHEN `GetCashFlowAnalytics` runs
THEN uncategorized transactions are counted separately in `UncategorizedCount` / `UncategorizedTotal` rather than silently misclassified as `spending` or `income`
- Why: makes uncategorized data visible so users/agents know analytics are incomplete until rules or edits run.

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql:61-78,91-108`, `docs/product-overview.md:39,48`.
- **External proof:** SQLite migration test (`0002 -> 0003`) plus pure analytics unit tests proving `invested`/`neutral` exclusion, 2-level rollup sums, and cap math, plus `make check && make test-fuzz && make test-mutation`.
