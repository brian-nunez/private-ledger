# PL-020: Overview Dashboard & Dedicated Income Page

- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-019`

## Problem & Goal

Implement the **Overview** dashboard and dedicated paycheck-driven **Income** page backed 100% by `/api/v1/analytics/*`, `/api/v1/accounts`, `/api/v1/transactions`, and `/api/v1/pay-stubs`, delivering the analytical visibility demonstrated in `docs/product-overview.md` and `spike/ux-prototype` without duplicating math in the browser.

## Scope & Files

- `web/src/pages/Overview.*`
- `web/src/pages/Income.*`
- `web/src/components/charts/*`

## Non-Negotiable Constraints

- Zero authoritative financial math in JS/TS; consume exact backend values from `/api/v1/*`.
- Every monetary value, chart axis label, and hover tooltip must honor global Privacy Mode (`Hide Amounts`).

## Out of Scope

- Inline editing, taxonomy/rule editors, and import modal (`PL-021`).

## Acceptance Criteria: Overview Dashboard & Dedicated Income Page

### Drafted Criteria

GIVEN a populated vault served by `ledger serve`
WHEN the user opens the `Overview` page
THEN the page renders the Net Worth hero, 3-stat KPI strip (`Cash`, `Brokerage`, `Retirement & HSA`), Net Worth History chart (`6M / 1Y / 2Y / All`), Asset Mix donut, Managed vs. Self-Directed Returns (`%`), Contributions vs. Market Growth, Tax Buckets, Annual Contribution Caps, Cash & Yield Split, Monthly Cash Flow & Savings Rate, Spending Trends, and Account cards—all populated from `/api/v1/*`

GIVEN the user clicks an Account card or a Spending Trends bucket on `Overview`
WHEN the filter selection activates
THEN the Account Activity table requests and displays only transactions matching that account or bucket (showing posted date, description, flow type, bucket, amount, running balance, and override badge)

GIVEN the user opens the `Income` page for a year with pay stubs and monthly income periods
WHEN the page loads from `/api/v1/analytics/income` and `/api/v1/pay-stubs`
THEN it displays **YTD Actual**, **Est. Full Year**, and **Selected Paycheck** panels with explicit **Pre-Tax**, **Federal**, **State**, **Social Security (OASDI + wage-cap progress)**, **Medicare**, and **Total FICA** values

GIVEN the user selects a different pay stub in the `Income` paycheck list
WHEN the selection changes
THEN the Selected Paycheck breakdown updates to display that pay stub's exact gross, withholdings, and net figures

### Suggested Edge Cases Not Yet Covered

GIVEN Privacy Mode (`Hide Amounts`) is enabled on `Overview` or `Income`
WHEN the user hovers over any chart data point (Net Worth, Asset Mix, Contributions vs. Growth, Cash Flow)
THEN chart y-axes and hover tooltips show relative `%` values and masked amounts (`•••••`) with zero dollar figures exposed
- Why: prevents Privacy Mode leaks inside SVG axes and dynamic tooltips.

GIVEN a freshly initialized empty vault with zero accounts, zero transactions, and zero pay stubs
WHEN the user visits `Overview` and `Income`
THEN both pages render explicit empty states with zero `NaN`, `Infinity`, or uncaught console errors
- Why: ensures first-run usability before any statement is imported.

### Verification Oracle

- **Raw source of truth:** `docs/product-overview.md:36-44`, `spike/ux-prototype:prototype/index.html`, `internal/httpapi/`.
- **External proof:** Frontend unit/component tests + live browser verification against `ledger serve` with both an empty vault and a seeded multi-account vault.
