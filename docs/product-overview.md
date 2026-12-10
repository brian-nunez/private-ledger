# PrivateLedger — Product Overview & Prototype Verdict

## Product Overview

PrivateLedger is a personal finance application centered around financial visibility, historical analysis, and data ownership. Rather than connecting directly to financial institutions, users manually import monthly financial statements and pay stubs to build a comprehensive view of their finances over time.

### Financial Overview
- Net worth and historical growth
- Income, expenses, and savings
- Assets and liabilities
- Account balances organized by institution, account, category, and time period
- Spending habits and trends
- Investment and retirement balances
- Monthly and annual financial comparisons

### Data Visualization
Charts and graphs are central to the experience. Users explore financial history through interactive visualizations, compare periods, and drill down into specific accounts, categories, and transactions. The emphasis is on understanding personal finances rather than strictly managing a budget.

### Financial Records
Users maintain a historical record of accounts, transactions, pay stubs, and monthly statements. Optional external skills let users convert bank or brokerage statements into a standardized import format with their preferred AI tool — AI is not a feature or dependency of the application itself.

### Desktop and Mobile Experience
Desktop is the central vault for storing and managing financial records. Mobile provides convenient access to dashboards, transactions, account balances, and historical reports with a consistent visual identity.

---

## Captured UX & Domain Direction (from `spike/ux-prototype`)

1. **Visual Identity (Variant B — Warm Editorial)**
   - Warm alabaster canvas (`#F6F4EE`), crisp white bordered sheets (`#FFFFFF`), deep forest-green primary ink (`#133C35`), warm gold secondary accent (`#C29D47`), Georgia serif headings paired with tabular sans-serif numerals.
   - Zero unnecessary sub-labels or explanatory filler copy; Chase-style account cards (masked last-4, balance, APY/return, statement metadata) and tabular Account Activity with running balances.

2. **Privacy Mode (`Hide Amounts`)**
   - Top-bar toggle masks all dollar figures (`•••••`) across headers, KPIs, summary cards, accounts, charts, and transaction amounts/balances while keeping all percentages, rates, relative `%` growth axes/tooltips, and transaction descriptions/categories visible.

3. **Core Overview Layout**
   - Top-left Net Worth hero + top-right 3-stat KPI strip (`Cash`, `Brokerage`, `Retirement & HSA`).
   - 3-column analytical row: **Net Worth History** (`6M / 1Y / 2Y`), **Asset Mix** donut, and **Summary** card.
   - Additional analytics tailored to multi-account portfolios: **Managed vs. Self-Directed Returns (`%`)**, **Contributions vs. Market Growth**, **Tax Buckets** (Taxable / Tax-Deferred / Tax-Free), **Annual Contribution Caps** (401k / Roth IRA / HSA), **Cash & Yield Split** (with runway and interest earned), **Monthly Cash Flow & Savings Rate**, and **Spending Trends**.

4. **Dedicated `Income` Page (Paycheck-Driven)**
   - Driven by imported pay stubs, annual bonus records, and interest/dividend income — not manual guess fields.
   - Displays **YTD Actual**, **Est. Full Year**, and **Selected Paycheck** breakdowns with explicit **Federal**, **State**, **Social Security (OASDI + wage cap tracking)**, **Medicare**, and **Total FICA** totals.

5. **Dedicated `Data` Editor**
   - **Income & Paychecks**: 3-tier hierarchy — Yearly Compensation & Tax Baseline → Monthly Income, Taxes & FICA Schedule (`Actual` vs `Projected` locking) → Per-Paycheck Records.
   - **Account Rates**: per-account annual rate, fee `%`, monthly contribution, and a 12-month rate override schedule (e.g., HYSA rate changes month-to-month) feeding per-account compounded projections.
   - **Transactions & Taxonomy**: preset + user-creatable **Flow Types** (with explicit accounting behavior: Spending / Invested / Neutral / Income so investments and transfers are excluded from expenses), **Parent Buckets**, **Merchant Groups** (2-level rollup, e.g., `Dunkin Donuts → Food`), and **Auto-Assign Rules**.
   - **Accounts Registry**: institution, name, masked last-4, group, tax bucket, and balance.
