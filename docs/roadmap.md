# PrivateLedger — Roadmap & Ticket Index

This is the lightweight index for PrivateLedger's implementation plan from the current data-core baseline on `main` (`126752f`) through the UI build-out.

**Each ticket lives in its own self-contained file under `docs/tickets/`** so any agent or engineer can pick up a single ticket directly without loading the full roadmap.

## Priority Order

1. **Data integrity & zero data loss first** (Phase 1 & Phase 2).
2. **Strict data-in, flexible lossless data-out** (Phase 3).
3. **Agent-first CLI before UI** (Phase 4).
4. **Pure analytics & exact-integer projections in Go** (Phase 5).
5. **Local HTTP API & Warm Editorial UI near the end** (Phase 6 — using `spike/ux-prototype` as feature/visual direction, not implementation architecture).

## Dependency Map

```mermaid
flowchart TD
    PL001["PL-001"] --> PL002["PL-002"]
    PL001 --> PL014["PL-014"]
    PL002 --> PL014
    PL003["PL-003"] --> PL008["PL-008"]
    PL004["PL-004"] --> PL015["PL-015"]
    PL004 --> PL017["PL-017"]
    PL005["PL-005"] --> PL007["PL-007"]
    PL006["PL-006"] --> PL014
    PL006 --> PL016["PL-016"]
    PL007 --> PL017
    PL008 --> PL009["PL-009"]
    PL008 --> PL010["PL-010"]
    PL008 --> PL014
    PL009 --> PL014
    PL010 --> PL014
    PL004 --> PL011["PL-011"]
    PL005 --> PL011
    PL006 --> PL011
    PL007 --> PL011
    PL011 --> PL012["PL-012"]
    PL012 --> PL013["PL-013"]
    PL013 --> PL014
    PL014 --> PL018["PL-018"]
    PL015 --> PL018
    PL016 --> PL018
    PL017 --> PL018
    PL018 --> PL019["PL-019"]
    PL019 --> PL020["PL-020"]
    PL019 --> PL021["PL-021"]
```

## Ticket Index

### Phase 1 — Vault Durability, Backup & Zero-Data-Loss Integrity

| Ticket | Title | Depends On |
| :--- | :--- | :--- |
| [PL-001](tickets/PL-001-vault-backup-restore.md) | Atomic Online Vault Backup (`VACUUM INTO`) & Verified Restore | None |
| [PL-002](tickets/PL-002-vault-integrity-check.md) | Deep Vault Integrity Checker (SQLite + FK + Raw-Artifact Checksums) | `PL-001` |
| [PL-003](tickets/PL-003-reversible-snapshot-rollback.md) | Reversible `account_snapshot` Rollback via Pre-Mutation State Capture | None |

### Phase 2 — Complete Canonical Ledger Persistence, State Machines & Audit Coverage

| Ticket | Title | Depends On |
| :--- | :--- | :--- |
| [PL-004](tickets/PL-004-accounts-and-rate-schedules.md) | Audited Account & `account_rate_schedules` Management | None |
| [PL-005](tickets/PL-005-paystub-edits-and-overrides.md) | Audited Pay-Stub Edits, Override Protection & Manual Entry | None |
| [PL-006](tickets/PL-006-taxonomy-and-rules-controller.md) | Taxonomy (`flow_types`, `buckets`, `merchant_groups`) & Categorization Rules via Controller | None |
| [PL-007](tickets/PL-007-income-baselines-and-monthly-periods.md) | `income_baselines`, `monthly_income_periods` State Machine & OASDI Cap Check | `PL-005` |

### Phase 3 — Strict Data-In & Flexible, Lossless Data-Out

| Ticket | Title | Depends On |
| :--- | :--- | :--- |
| [PL-008](tickets/PL-008-precommit-diff-and-staged-batches.md) | Pre-Commit `diff` Engine & Staged-Batch Inspect / Reject Workflows | `PL-003` |
| [PL-009](tickets/PL-009-raw-artifact-replay-verify.md) | Immutable `raw_artifacts` Replay & Deterministic Ledger Re-Verification | `PL-008` |
| [PL-010](tickets/PL-010-strict-csv-ingestion-adapter.md) | Strict CSV Ingestion Adapter (`internal/ingest/adaptors/csv`) | `PL-008` |
| [PL-011](tickets/PL-011-lossless-vault-export-roundtrip.md) | Lossless Versioned Canonical Vault Export & Round-Trip Verification | `PL-004`, `PL-005`, `PL-006`, `PL-007` |
| [PL-012](tickets/PL-012-filtered-data-out-slices.md) | Flexible Filtered Data-Out Slices (`json`, `ndjson`, `csv`) | `PL-011` |

### Phase 4 — Agent-First CLI (`cmd/ledger`)

| Ticket | Title | Depends On |
| :--- | :--- | :--- |
| [PL-013](tickets/PL-013-agent-cli-json-and-filters.md) | Machine-Readable CLI (`--format json\|table`), Structured Errors & Query Filters | `PL-012` |
| [PL-014](tickets/PL-014-agent-cli-full-command-coverage.md) | Full CLI Coverage for Vault Ops, Data-In/Out, Taxonomy, Rules & Income | `PL-001`, `PL-002`, `PL-006`, `PL-008`, `PL-009`, `PL-010`, `PL-013` |

### Phase 5 — Pure Analytics, History & Projection Engine (`internal/analytics`)

| Ticket | Title | Depends On |
| :--- | :--- | :--- |
| [PL-015](tickets/PL-015-analytics-net-worth-and-portfolio.md) | Historical Net Worth, Asset Mix, Tax Buckets & Cash/Yield Analytics | `PL-004` |
| [PL-016](tickets/PL-016-analytics-cashflow-spending-and-caps.md) | Cash Flow, Savings Rate, Spending Trends & Annual Contribution Caps | `PL-006` |
| [PL-017](tickets/PL-017-analytics-income-rollups-and-projections.md) | Paycheck/FICA/OASDI Rollups & Exact-Integer Per-Account Projections | `PL-004`, `PL-007` |

### Phase 6 — Local HTTP API & Warm Editorial UI (Near End)

| Ticket | Title | Depends On |
| :--- | :--- | :--- |
| [PL-018](tickets/PL-018-local-http-api-adapter.md) | Local-Only HTTP API Adapter (`internal/httpapi` + `ledger serve`) | `PL-014`, `PL-015`, `PL-016`, `PL-017` |
| [PL-019](tickets/PL-019-ui-shell-theme-and-privacy-mode.md) | Web UI Shell, Warm Editorial Design System & Global Privacy Mode | `PL-018` |
| [PL-020](tickets/PL-020-ui-overview-and-income-pages.md) | Overview Dashboard & Dedicated Income Page | `PL-019` |
| [PL-021](tickets/PL-021-ui-data-editor-and-import-flow.md) | Data Editor & Guided Import / Diff / Rollback Workflow | `PL-019` |
