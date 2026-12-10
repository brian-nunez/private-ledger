# PL-019: Web UI Shell, Warm Editorial Design System & Global Privacy Mode

- **Status:** Blocked by `PL-018`
- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-018`

## Problem & Goal

Build the frontend shell, typed API client, Warm Editorial design system, and global Privacy Mode (`Hide Amounts`) captured in `docs/product-overview.md` and demonstrated in `spike/ux-prototype`.

**Important:** `spike/ux-prototype` shows the *product features and visual direction* Brian wants, not how the app should be architected. The UI is strictly a thin consumer of `/api/v1/*` (`PL-018`) and owns zero financial math or storage logic.

## Non-Negotiable Constraints

- Before adding a frontend build toolchain under `web/`, record a short MADR 4 ADR under `docs/adr/` if introducing a new package manager/framework (note: Brian prefers `pnpm` or `bun` for JS/TS tooling if used, or zero-build static ES modules if kept minimal—confirm stack choice before scaffolding).
- All dollar amounts, rates, and aggregates rendered in the UI must come from `/api/v1/*` responses; never recompute balances, taxes, or projections in frontend floats.

## Scope & Files

- `web/` (frontend workspace: app shell, theme tokens, typed API client, privacy context, layout)
- `cmd/ledger/cmd_serve.go` (wire `--static-dir` or embedded build serving for `web/dist`)

## Contracts & Implementation Details

1. **Warm Editorial Design Tokens (`docs/product-overview.md`)**
   - Canvas: warm alabaster `#F6F4EE`; cards/sheets: crisp white `#FFFFFF` with subtle warm border; primary ink: deep forest green `#133C35`; secondary accent: warm gold `#C29D47`.
   - Typography: Georgia/editorial serif headings paired with tabular sans-serif numerals (`font-variant-numeric: tabular-nums`).
   - Clean, dense editorial layout with zero unnecessary sub-labels or filler copy.

2. **Top-Bar Navigation Shell**
   - Primary views: `Overview`, `Income`, `Data`.
   - Global actions: `Import` button (opens modal wired in `PL-021`), `Hide Amounts` Privacy Mode toggle, and Vault Health indicator (backed by `GET /api/v1/vault/integrity`).

3. **Global Privacy Mode (`Hide Amounts`)**
   - Single global state toggle persisted in `localStorage`.
   - Provides a `<MoneyDisplay>` / formatter component that masks all dollar figures (`•••••`) across headers, KPIs, summary cards, account cards, chart axes/tooltips, and transaction rows while keeping percentages, APY/return rates, relative `%` growth axes, and transaction descriptions/categories visible.

4. **Typed API Client**
   - Wraps every `/api/v1/*` endpoint from `PL-018`, surfaces structured API error codes/messages cleanly, and supports loading/error/empty-vault states.

## Out of Scope

- Overview/Income page charts (`PL-020`) and Data Editor/Import modal (`PL-021`).

## Acceptance Criteria

- [ ] UI connects to live `ledger serve`, navigates cleanly between `Overview`, `Income`, and `Data`, and displays real vault health status.
- [ ] Toggling `Hide Amounts` masks 100% of dollar values in the rendered DOM while leaving percentages and descriptions visible.
- [ ] Frontend build/typecheck/lint passes cleanly.

## Verification

- Run frontend typecheck, lint, and unit tests, plus verify live against `ledger serve --vault <temp.db>`.
