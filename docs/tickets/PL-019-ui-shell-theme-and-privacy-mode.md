# PL-019: Web UI Shell, Warm Editorial Design System & Global Privacy Mode

- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-018`

## Problem & Goal

Build the frontend shell, typed `/api/v1/*` client, Warm Editorial design system, and global Privacy Mode (`Hide Amounts`) described in `docs/product-overview.md` and demonstrated in `spike/ux-prototype`. The spike illustrates desired product features and look-and-feel, not architecture: the UI must be a thin consumer of `/api/v1/*` with zero authoritative financial math or storage logic in JavaScript.

## Scope & Files

- `web/` (frontend workspace: shell, theme tokens, typed API client, global Privacy Mode context)
- `cmd/ledger/cmd_serve.go` (serve built static assets via `--static-dir`)

## Non-Negotiable Constraints

- All rendered balances, totals, rates, and projections must come from `/api/v1/*`; never compute authoritative financial math in frontend floats.

## Out of Scope

- Overview and Income page charts (`PL-020`).
- Data Editor tabs and Import/Diff modal (`PL-021`).

## Acceptance Criteria: Web UI Shell, Warm Editorial Theme & Privacy Mode

### Drafted Criteria

GIVEN `ledger serve` is running and serving the `web/` app against a live SQLite vault
WHEN the user loads the app in a browser
THEN the Warm Editorial shell renders (`#F6F4EE` canvas, `#FFFFFF` bordered sheets, `#133C35` primary ink, `#C29D47` secondary accent, serif headings, tabular numerals) with top-bar links for `Overview`, `Income`, `Data`, an `Import` trigger, a `Hide Amounts` toggle, and a Vault Health badge backed by `GET /api/v1/vault/integrity`

GIVEN the user clicks `Hide Amounts` in the top bar
WHEN Privacy Mode becomes active
THEN every dollar figure rendered through the shared money display component is replaced with `•••••` while percentages, APY/return rates, and descriptions remain visible

GIVEN Privacy Mode was enabled by the user
WHEN the browser tab is reloaded
THEN Privacy Mode remains enabled (persisted in `localStorage`)

GIVEN `GET /api/v1/vault/integrity` returns `Healthy == false`
WHEN the shell renders the Vault Health badge
THEN the badge visibly indicates an unhealthy state with the error count rather than a green healthy indicator

### Suggested Edge Cases Not Yet Covered

GIVEN `ledger serve` is unreachable or returns HTTP `500`
WHEN the app shell loads
THEN an explicit connection/API error banner is displayed naming the failure instead of a blank screen or silent infinite spinner
- Why: prevents silent failure when the local backend stops.

GIVEN a user toggles `Hide Amounts` off and then back on while viewing a page with tabular numbers
WHEN DOM text is inspected while Privacy Mode is active
THEN zero raw `$` dollar figures appear inside masked money elements
- Why: guarantees Privacy Mode is safe for screen sharing.

### Open Questions

- **Frontend toolchain (BIG decision):** Should `web/` use Vite + React + TypeScript (with `pnpm`/`bun`, recorded in a short MADR 4 ADR under `docs/adr/`), or zero-build static HTML/CSS/ES modules embedded directly in the Go binary?

### Verification Oracle

- **Raw source of truth:** `docs/product-overview.md:27-35`, `spike/ux-prototype:prototype/index.html`, `internal/httpapi/`.
- **External proof:** Frontend typecheck/lint/unit tests (including Privacy Mode DOM masking assertions) plus live verification against `ledger serve --vault <temp.db>`.
