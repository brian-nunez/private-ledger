# PL-016: Cash Flow, Savings Rate, Spending Trends & Annual Contribution Caps

- **Status:** Blocked by `PL-006`
- **Phase:** 5 — Pure Analytics, History & Projection Engine (`internal/analytics`)
- **Depends On:** `PL-006`

## Problem & Goal

Implement pure analytics for monthly cash flow, savings rate, bucket/merchant-group spending trends (strictly respecting `flow_types.behavior` so investments and transfers are never counted as expenses), and annual tax-advantaged contribution cap tracking (401(k), Roth IRA, HSA).

## Non-Negotiable Constraints

- **Never edit applied migrations (`0001_initial.sql`, `0002_*.sql`).** Add a new forward-only migration `0003_contribution_caps.sql`.
- Follow `AGENTS.md`: exact integer `domain.Money` and `domain.MicroPct` math only (zero `float64`), silent `internal/`, raw SQL only, zero `//nolint` or `t.Skip*`.

## Scope & Files

- `internal/storage/sqlitevault/migrations/0003_contribution_caps.sql` (new)
- `internal/domain/entities.go` (add `ContributionCap`)
- `internal/ledger/ports.go`, `internal/ledger/service.go`
- `internal/ledger/adaptors/sqlite/caps.go` (new)
- `internal/ledger/adaptors/sqlite/caps_test.go` (new)
- `internal/analytics/cashflow.go` (new)
- `internal/analytics/cashflow_test.go` (new)
- `internal/controller/controller.go`

## Contracts & Implementation Details

1. **Migration `0003_contribution_caps.sql`**
   ```sql
   CREATE TABLE contribution_caps (
       id               TEXT PRIMARY KEY,
       year             INTEGER NOT NULL,
       account_id       TEXT REFERENCES accounts(id),
       label            TEXT NOT NULL,
       annual_cap_cents INTEGER NOT NULL CHECK (annual_cap_cents >= 0),
       created_at       TEXT NOT NULL,
       updated_at       TEXT NOT NULL,
       UNIQUE (year, label)
   );
   ```
   - Add audited `ListContributionCaps(ctx, year)`, `SaveContributionCap(ctx, cap, reason)`, `DeleteContributionCap(ctx, id, reason)`.

2. **Monthly Cash Flow & Savings Rate (`internal/analytics/cashflow.go`)**
   - Group transactions by `(year, month)` joined with `flow_types.behavior`:
     - `income` -> inflows.
     - `spending` -> outflows (expenses).
     - `invested` and `neutral` -> **explicitly excluded from expenses** (tracked separately as `Invested` / `Neutral`).
   - Compute monthly `NetSavings = Income - Spending` and `SavingsRate` (`MicroPct`, 0 when `Income <= 0`).

3. **Spending Trends by Bucket & Merchant Group**
   - For a target period (e.g., latest month or custom date range), aggregate `spending` transactions by `Bucket` (with 2-level breakdown by `MerchantGroup`), share of total spending (`MicroPct`), and drift `%` (`MicroPct`) vs. prior month / trailing 3-month average.

4. **Annual Contribution Cap Progress**
   - For each `ContributionCap` in `year`, sum YTD `invested` transactions targeting `account_id` (and/or pay-stub pre-tax allocations where applicable) against `annual_cap_cents`, returning `{Label, AccountID, YTD, Cap, Remaining, PctUsed MicroPct}` (capped safely with zero divide-by-zero).

## Out of Scope

- UI components — covered in `PL-020`.

## Acceptance Criteria

- [ ] `invested` and `neutral` (transfer) transactions never inflate `Spending` totals or depress `SavingsRate`.
- [ ] Bucket spending trends accurately roll up 2-level `MerchantGroup -> Bucket` totals and period-over-period drift.
- [ ] Contribution caps persist with `audit_events`, migrate cleanly (`0002 -> 0003`), and compute exact `YTD / Cap / Remaining / PctUsed`.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
