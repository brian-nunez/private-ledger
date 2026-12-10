# PL-021: Data Editor & Guided Import / Diff / Rollback Workflow

- **Status:** Blocked by `PL-019`
- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-019`

## Problem & Goal

Build the **Data** editor page and the guided **Import / Diff / Rollback** modal so users can safely import statements/pay stubs/snapshots, inspect exact pre-commit diffs, manage accounts, rate schedules, income baselines/periods, taxonomy, categorization rules, manual overrides, and vault backups—all backed by the strict, audited Go core.

## Non-Negotiable Constraints

- Every mutation must go through `/api/v1/*` and surface backend validation/conflict errors directly (never silently discard or fudge invalid inputs).
- Imports must **always** run `/api/v1/imports/diff` first and show the preview before enabling commit.
- Never allow accidental rollback over manual overrides without an explicit confirmation step displaying the conflict details.

## Scope & Files

- `web/src/pages/DataEditor.*`
- `web/src/components/ImportModal.*`
- `web/src/components/data/*` (Income & Paychecks tab, Account Rates tab, Transactions & Taxonomy tab, Accounts & Vault Ops tab)

## Contracts & Implementation Details

1. **Data Editor Tabs (matching capabilities in `docs/product-overview.md` & `spike/ux-prototype`)**
   - **Income & Paychecks:**
     - Yearly `IncomeBaseline` editor (`base_salary`, `annual_bonus`, `bonus_month`, `paychecks_per_year`, tax/FICA rates, `ss_wage_cap`, `pre_tax_annual`) + `Apply Baseline to Projected Months` action.
     - 12-month `MonthlyIncomePeriod` table with `Actual <-> Projected` lock toggle, inline audited field edits, and override reset.
     - Per-Paycheck table with inline audited edits (enforcing exact math invariant via backend) and override badges/reset.
   - **Account Rates & Projections:**
     - Per-account annual rate, fee `%`, and monthly contribution editor.
     - 12-month `account_rate_schedules` override grid with `Fill Forward` action.
     - Multi-year compounded projection view (`1Y / 5Y / 10Y` backed by `/api/v1/analytics/projections`).
   - **Transactions & Taxonomy:**
     - Manage custom **Flow Types** (`spending | invested | neutral | income`), **Parent Buckets**, **2-level Merchant Groups**, and **Auto-Assign Rules** (`Apply Rules`, `Create Rule from Transaction`).
     - Transaction table with filters, audited field edits, pinned override badges, and `Reset Override`.
   - **Accounts Registry & Vault Operations:**
     - Account create/edit/archive form.
     - Import Batch history table with `Rollback` (prompts explicitly if `manual_override_conflict` is returned).
     - Vault Operations panel: one-click `Backup`, `Run Integrity Check`, `Replay Verify`, and `Export` (`bundle` JSON or filtered `csv`/`json`).

2. **Guided Import / Diff Modal**
   - File upload for `jsonv1` or `csv` (+ mapping profile JSON).
   - Step 1: calls `POST /api/v1/imports/diff` and renders exact preview: blocking errors (disables commit), warnings (continuity/OASDI), new accounts, account balance before/after/delta, new transactions/pay stubs, duplicates, and manual-override conflicts.
   - Step 2: `Confirm Import` stages and commits atomically (`POST /api/v1/imports/stage` + `/commit`), displays batch ID and records applied, and refreshes active views.

## Out of Scope

- Built-in AI PDF/statement conversion (remains external optional skills per `docs/product-overview.md`).

## Acceptance Criteria

- [ ] Every edit persists to SQLite, records an `audit_events` entry, and displays pinned override status with working reset.
- [ ] Import modal refuses commit whenever `/api/v1/imports/diff` returns blocking errors, and commits cleanly when valid.
- [ ] After a full UI session (import -> edit -> apply rules -> backup -> rollback), running `ledger check --vault <path>` reports `Healthy: true`.

## Verification

- Frontend tests + live end-to-end verification against `ledger serve` + `ledger check --vault <path>`.
