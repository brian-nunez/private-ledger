# PL-020: Overview Dashboard & Dedicated Income Page

- **Status:** Blocked by `PL-019`
- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-019`

## Problem & Goal

Build the two primary read-and-exploration views of PrivateLedger—the **Overview** dashboard and the dedicated paycheck-driven **Income** page—backed 100% by `/api/v1/analytics/*`, `/api/v1/accounts`, `/api/v1/transactions`, and `/api/v1/pay-stubs`.

Reference `docs/product-overview.md` and `spike/ux-prototype` for desired capabilities and layout feel, while keeping all calculations strictly in the Go backend.

## Non-Negotiable Constraints

- Zero authoritative financial math in frontend JS/TS; consume exact formatted/integer values from `/api/v1/*`.
- Every monetary figure, chart axis, and hover tooltip must honor global Privacy Mode (`Hide Amounts`).

## Scope & Files

- `web/src/pages/Overview.*`
- `web/src/pages/Income.*`
- `web/src/components/charts/*` (Net Worth line chart, Asset Mix donut, Performance `%` chart, Contributions vs. Market Growth area chart, Cash Flow bar chart)

## Contracts & Implementation Details

1. **Overview Page**
   - Top-left **Net Worth** hero + top-right 3-stat KPI strip (`Cash`, `Brokerage`, `Retirement & HSA`).
   - 3-column analytical row: **Net Worth History** (`6M / 1Y / 2Y / All` range selector), **Asset Mix** donut, and **Summary** card.
   - Multi-account portfolio & cash analytics row:
     - **Managed vs. Self-Directed Returns (`%`)**
     - **Contributions vs. Market Growth**
     - **Tax Buckets** (`Taxable`, `Tax-Deferred`, `Tax-Free`)
     - **Annual Contribution Caps** (`401(k)`, `Roth IRA`, `HSA` progress bars)
     - **Cash & Yield Split** (weighted APY, monthly interest estimate, runway months)
     - **Monthly Cash Flow & Savings Rate**
     - **Spending Trends** (bucket breakdown with drift `%`; clicking a bucket filters transactions)
   - **Accounts Grid & Activity Table:** Chase-style account cards (masked last-4, balance, APY/return, statement metadata); clicking an account filters the tabular Account Activity table (with running balances, flow-type/bucket badges, and manual-override indicators).

2. **Dedicated Income Page**
   - Driven by `/api/v1/analytics/income` and `/api/v1/pay-stubs`.
   - **YTD Actual**, **Est. Full Year**, and **Selected Paycheck** summary cards.
   - Explicit **Pre-Tax**, **Federal**, **State**, **Social Security (OASDI + wage cap progress bar)**, **Medicare**, and **Total FICA** breakdown.
   - Paycheck selector list (clicking a paycheck updates the Selected Paycheck panel) and 12-month schedule overview (`Actual` vs `Projected` badges).

## Out of Scope

- Inline editing, taxonomy/rule editors, and import modal — covered in `PL-021`.

## Acceptance Criteria

- [ ] All Overview and Income visualizations render accurately from live `/api/v1/*` data with zero hardcoded mock arrays.
- [ ] Privacy Mode (`Hide Amounts`) masks all dollar amounts across KPIs, cards, tables, SVG axes, and hover tooltips while preserving `%` metrics.
- [ ] Empty vault renders clean empty states with zero `NaN` or runtime errors.

## Verification

- Frontend tests + live end-to-end verification against `ledger serve` with a seeded SQLite vault.
