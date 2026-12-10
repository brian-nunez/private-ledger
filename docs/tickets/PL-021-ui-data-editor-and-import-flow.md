# PL-021: Data Editor & Guided Import / Diff / Rollback Workflow

- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-019`

## Problem & Goal

Build the **Data** editor page and the guided **Import / Diff / Rollback** modal so users can safely import statements, pay stubs, and snapshots, review exact pre-commit diffs, manage accounts, rate schedules, income baselines/periods, taxonomy, rules, manual overrides, and vault backups—all backed by the strict, audited Go core.

## Scope & Files

- `web/src/pages/DataEditor.*`
- `web/src/components/ImportModal.*`
- `web/src/components/data/*` (Income & Paychecks, Account Rates & Projections, Transactions & Taxonomy, Accounts & Vault Ops)

## Non-Negotiable Constraints

- Every mutation must go through `/api/v1/*` and display backend validation or conflict errors directly.
- Imports must always run `POST /api/v1/imports/diff` first and display the preview before enabling commit.

## Out of Scope

- Built-in AI statement conversion (remains optional external converter skills per `docs/product-overview.md:20`).

## Acceptance Criteria: Data Editor & Guided Import / Diff / Rollback Workflow

### Drafted Criteria

GIVEN the user opens the `Import` modal and uploads a `jsonv1` file or a `csv` file with a mapping profile
WHEN the file is submitted for preview
THEN the UI calls `POST /api/v1/imports/diff` and displays blocking errors, warnings, new accounts, account balance before/after/delta, new record counts, duplicates, and manual-override conflicts

GIVEN a diff preview with zero blocking errors (`can_commit == true`)
WHEN the user clicks `Confirm Import`
THEN the UI stages and commits the batch atomically via `/api/v1/imports/stage` and `/api/v1/imports/{batchId}/commit`, displays the committed batch ID and applied record count, and refreshes active views

GIVEN the user is on the `Data` page's **Income & Paychecks**, **Account Rates**, **Transactions & Taxonomy**, or **Accounts Registry** tab
WHEN the user edits any field (e.g., transaction bucket, pay stub amounts, monthly rate override + Fill Forward, income baseline + Apply to Projected, flow type/bucket/group/rule, or account metadata)
THEN the edit is persisted via `/api/v1/*`, an `audit_events` entry is created on the backend, and pinned override badges update immediately

GIVEN a transaction or pay stub with a pinned manual override badge
WHEN the user clicks `Reset Override` for that field
THEN `DELETE /api/v1/.../overrides/{field}` clears the override and removes the badge

GIVEN the **Vault Operations** panel on the `Data` page
WHEN the user triggers `Backup`, `Integrity Check`, `Replay Verify`, or `Export`
THEN the UI invokes the corresponding `/api/v1/vault/*` or `/api/v1/export` endpoint and displays the exact backend result (or downloads the export file)

### Suggested Edge Cases Not Yet Covered

GIVEN a diff preview containing one or more blocking verification errors (`can_commit == false`)
WHEN the preview renders in the `Import` modal
THEN the `Confirm Import` button is disabled and every blocking error message and field path is displayed
- Why: prevents users from attempting to commit invalid or un-reconciled statements.

GIVEN a user clicks `Rollback` on a committed batch whose records contain manual overrides
WHEN `POST /api/v1/imports/{batchId}/rollback` returns HTTP `409` (`manual_override_conflict`)
THEN the UI displays the conflict warning and requires an explicit second confirmation before retrying with `force: true`
- Why: prevents accidental loss of manual edits during rollback.

GIVEN a user edits pay-stub monetary fields to values where `gross - withholdings != net`
WHEN the form is submitted
THEN the backend returns HTTP `422` (`verification_failed`), the error is displayed inline, and the prior valid pay-stub values remain persisted
- Why: preserves strict data integrity on manual edits.

### Verification Oracle

- **Raw source of truth:** `docs/product-overview.md:45-49`, `spike/ux-prototype:prototype/index.html`, `internal/httpapi/`.
- **External proof:** Live end-to-end verification against `ledger serve` (import -> diff -> edit -> apply rules -> backup -> rollback) followed by `ledger check --vault <path>` exiting `0` (`Healthy: true`).
