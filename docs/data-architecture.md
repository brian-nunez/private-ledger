# PrivateLedger — Data Architecture & Integrity Specification

This document is the source of truth for PrivateLedger's data layer: ingestion, verification, storage, post-import mutability, and schema evolution. UIs, HTTP APIs, projections, and charts are consumers of this core — they never own ledger integrity or storage rules.

---

## 1. Design Patterns & Separation of Concerns

PrivateLedger follows a strict separation of concerns built from five explicit patterns:

| Pattern | Role in PrivateLedger | Example |
| :--- | :--- | :--- |
| **Adapter** | Translates between domain types and external boundaries (SQLite, JSON files, CSV files, CLI/HTTP). Core never imports DB drivers or file formats directly. | `internal/ledger/adaptors/sqlite`, `internal/ingest/adaptors/jsonv1`, `internal/ingest/adaptors/csv` |
| **State** | Models explicit lifecycle state machines as typed states with validated transitions. Illegal transitions return sentinel errors rather than mutating corrupt state. | Import batch lifecycle (`Staged → Verified → Committed / Rejected`, `Committed → RolledBack`); monthly income period (`Projected ↔ Actual`) |
| **Observer** | Decouples side effects from domain state transitions and mutations via `Observer` / `Subscribe` / `Notify`. | Audit log writer, persistence sync, rule-match telemetry |
| **Builder** | Configures infrastructure and pipeline components cleanly without telescoping constructors or hidden global defaults. | `sqlitevault.NewBuilder().WithPath(...).WithBackupDir(...).Build()`, `importer.NewBuilder()...` |
| **Controller** | Composition root that wires builders, adapters, domain aggregates, and subscribers together so entry points (`cmd/ledger`, future HTTP API) stay thin. | `internal/controller` |

### Core Engineering Rules
- **Silent core:** Domain, schema, and verification packages never print to stdout/stderr, read flags, spawn processes, or panic on invalid input. They return values and sentinel errors (`errors.Is` / `errors.As`).
- **No `float64` for money or rates:** All currency amounts are exact `int64` minor units (`Money`, cents). Rates and fees are exact `int64` scaled basis points (`MicroPct`, `1/10000` of a percent, so `4.25%` = `42500` and `0.005%` = `50`).
- **Calendar dates without timezone drift:** Dates use a dedicated `Date` value type (`YYYY-MM-DD`), never `time.Time` with local/UTC midnight shifts.
- **Raw SQL only:** No ORM. All SQLite queries, schema migrations, and constraints are explicit SQL.

---

## 2. Package DAG & Dependency Boundaries

Imports strictly flow downward. Cycles and core-to-adapter leaks are forbidden.

```text
cmd/ledger                          (thin CLI adapter: verify, import, diff, edit, rollback)
    └── internal/controller         (composition root: wires builders, adapters, observers)
            ├── internal/ingest     (pipeline orchestration + Batch State machine + Observer)
            │       ├── internal/ingest/adaptors/jsonv1   (v1 JSON envelope decoder)
            │       ├── internal/ingest/adaptors/csv      (future CSV decoder)
            │       ├── internal/schema                   (versioned envelopes + upcaster chain)
            │       └── internal/verify                   (reconciliation, dedupe, invariants)
            ├── internal/ledger     (canonical ledger aggregates, edits, override protection)
            │       └── internal/ledger/adaptors/sqlite   (bridges domain ports <-> sqlitevault)
            ├── internal/storage/sqlitevault              (generic SQLite engine, migrations, backups)
            └── internal/domain                           (pure types, state interfaces, sentinel errors)
```

- `internal/domain`: zero third-party dependencies, zero I/O.
- `internal/schema` and `internal/verify`: pure functions over `internal/domain` types + read-only port interfaces.
- `internal/storage/sqlitevault`: domain-agnostic SQLite wrapper using pure-Go `modernc.org/sqlite` (the single direct DB dependency).
- `internal/ledger/adaptors/sqlite`: translates domain entities/events to and from `sqlitevault`.

---

## 3. Ingestion Pipeline (`Decode → Upcast → Verify → Stage → Commit`)

To stay format-agnostic as new institutions or export tools appear, ingestion separates **format decoding** from **canonical verification and storage**:

1. **Decode (Adapter):** A `Decoder` reads raw bytes (JSON, CSV, etc.) and emits a versioned `RawEnvelope` plus its SHA-256 checksum and source format tag.
2. **Upcast (Schema Evolution):** `schema.Upcast(env)` passes any historical `schema_version` through an ordered chain of pure upcasters (`v1 → v2 → ... → current`) to produce a canonical `ImportPayload`.
3. **Verify & Reconcile (Dry-Run):** `verify.Evaluate(payload, existingReader)` checks:
   - **Hard Errors (block commit):** invalid money/date format, missing required fields, unknown account reference (unless creating account explicitly), failed math invariants, duplicate file hash already committed.
   - **Math & Reconciliation Invariants:**
     - Statement: `opening_balance + sum(transactions) == closing_balance` (when both balances are present).
     - Pay stub: `gross - pre_tax - fed - state - ss - med == net`.
     - Statement continuity: opening balance matches previous statement's closing balance for the same account; flags gaps or overlapping date ranges.
     - Tax sanity: YTD Social Security (OASDI) wages vs. configured annual wage cap.
   - **Deduplication & Conflict Detection:**
     - File-level: SHA-256 hash against `raw_artifacts`.
     - Record-level: deterministic fingerprint (`account_id + posted_date + amount_cents + normalized_description + occurrence_index`).
     - Conflict check: detects if an incoming record matches a previously imported record that was **manually edited**, and flags it instead of overwriting.
   - Returns a structured `VerificationReport` (`Errors`, `Warnings`, `ToAdd`, `Duplicates`, `Conflicts`).
4. **Stage:** Persists the immutable `raw_artifacts` row and an `import_batches` row in state `Staged` (or `Verified` once verification passes with zero blocking errors).
5. **Commit / Reject / Rollback:**
   - `Commit` transitions `Verified → Committed` inside a single SQLite transaction, applying new records, running auto-assign rules (respecting pinned manual overrides), and notifying observers.
   - `Reject` transitions `Staged | Verified → Rejected` (raw artifact retained for audit or purged on request).
   - `Rollback` transitions `Committed → RolledBack`, removing records introduced by that batch in a single transaction. If any record from the batch has post-import manual edits, rollback requires explicit force/acknowledgement so edits are never silently lost.

### Batch Lifecycle State Machine

```mermaid
stateDiagram-v2
    [*] --> Staged
    Staged --> Verified: Verify passes (0 errors)
    Staged --> Rejected: Reject / Verify fails
    Verified --> Committed: Commit (atomic tx)
    Verified --> Rejected: Reject
    Committed --> RolledBack: Rollback (atomic tx)
```

---

## 4. Three-Layer SQLite Vault

All data lives in a single local SQLite database configured with `PRAGMA foreign_keys = ON`, `PRAGMA journal_mode = WAL`, and `PRAGMA busy_timeout = 5000`.

### Layer 1 — Immutable Raw Vault
- `import_batches`: `id`, `state`, `source_format`, `schema_version`, `artifact_sha256`, `summary_json`, `created_at`, `committed_at`, `rolled_back_at`.
- `raw_artifacts`: `sha256` (PK), `source_format`, `schema_version`, `original_filename`, `raw_bytes`, `created_at`. Never mutated after insert.

### Layer 2 — Canonical Editable Ledger
- `accounts`: `id`, `institution`, `name`, `mask_last4`, `account_group` (`cash | brokerage | retirement`), `tax_bucket` (`taxable | tax_deferred | tax_free`), `rate_type` (`apy | return`), `annual_rate_micro_pct`, `fee_micro_pct`, `monthly_contrib_cents`, `current_balance_cents`, `archived`, `created_at`, `updated_at`.
- `account_rate_schedules`: `account_id`, `year`, `month`, `rate_micro_pct`, `monthly_contrib_cents` (per-month overrides, e.g. variable HYSA APY).
- `statements`: `id`, `account_id`, `batch_id`, `period_start`, `period_end`, `opening_balance_cents`, `closing_balance_cents`, `reconciled`, `created_at`.
- `transactions`: `id`, `account_id`, `statement_id`, `batch_id`, `posted_date`, `raw_description`, `display_description`, `amount_cents`, `running_balance_cents`, `flow_type_id`, `merchant_group_id`, `bucket_id`, `dedupe_fingerprint`, `overridden_fields_json`, `created_at`, `updated_at`.
- `pay_stubs`: `id`, `batch_id`, `pay_date`, `source`, `stub_type` (`paycheck | bonus | passive`), `status` (`actual | estimated`), `gross_cents`, `pre_tax_cents`, `fed_cents`, `state_cents`, `ss_cents`, `med_cents`, `net_cents`, `overridden_fields_json`, `created_at`, `updated_at`.
- `monthly_income_periods`: `year`, `month`, `status` (`actual | projected`), `paychecks_count`, `pay_cents`, `bonus_cents`, `passive_cents`, `pre_tax_cents`, `fed_cents`, `state_cents`, `ss_cents`, `med_cents`, `overridden_fields_json`.
- `income_baselines`: `year`, `base_salary_cents`, `annual_bonus_cents`, `bonus_month`, `paychecks_per_year`, `fed_rate_micro_pct`, `state_rate_micro_pct`, `ss_rate_micro_pct`, `ss_wage_cap_cents`, `med_rate_micro_pct`, `pre_tax_annual_cents`.
- `flow_types`: `id`, `name`, `behavior` (`spending | invested | neutral | income`), `is_preset`.
- `buckets`: `id`, `name`, `is_preset`.
- `merchant_groups`: `id`, `bucket_id`, `name`.
- `categorization_rules`: `id`, `priority`, `pattern`, `match_mode` (`contains | prefix | exact`), `flow_type_id`, `merchant_group_id`, `bucket_id`, `enabled`.

### Layer 3 — Audit Trail & Override Protection
- `audit_events`: `id`, `entity_type`, `entity_id`, `field_name`, `old_value`, `new_value`, `reason`, `source` (`import | rule | manual | rollback`), `batch_id`, `created_at`.
- **Override Protection:** When a user edits a field (e.g., changes a transaction's `flow_type_id`, `bucket_id`, `merchant_group_id`, or `amount_cents`), that field name is added to `overridden_fields_json` and an `audit_events` row is emitted via the domain `Observer`.
  - Re-running auto-assign rules skips any pinned field.
  - Re-importing an overlapping statement never overwrites a pinned field; it surfaces a conflict in `VerificationReport`.
  - Users can explicitly clear an override (`ResetOverride`) to allow rules/imports to manage the field again.

---

## 5. Two-Axis Backwards Compatibility

### Axis A: SQLite Schema Evolution
- Forward-only numbered SQL migrations (`internal/storage/sqlitevault/migrations/0001_initial.sql`, `0002_...`) tracked in `schema_migrations (version INTEGER PRIMARY KEY, checksum TEXT NOT NULL, applied_at TEXT NOT NULL)`.
- **Automatic Pre-Migration Backup:** Whenever opening a vault whose `schema_migrations` version is behind the binary, `sqlitevault` copies the database file to `<vault>.bak.v<from>.<timestamp>.db` (using SQLite's online backup / atomic file copy after checkpoint) *before* running migrations.
- **Additive-first discipline:** Prefer adding nullable columns with safe defaults or new tables. Destructive refactors use expand-and-contract across releases.

### Axis B: Import / Export Format Evolution
- Every import/export file declares `"schema_version": <int>` (starting at `1`).
- **Upcaster Registry:** `internal/schema` registers pure functions `func(raw map[string]any) (map[string]any, error)` for `1 → 2`, `2 → 3`, etc.
- **Golden Compatibility Fixtures:** Every historical schema version has frozen fixture files in `internal/schema/testdata/v1/`, `v2/`, etc., verified in CI to guarantee that a statement exported in 2026 still upcasts and imports cleanly in future versions.
- **Strict Unknown-Field Handling:** By default, unknown fields in an import payload are reported as verification errors/warnings (configurable via strict vs. permissive mode) so typos in converter scripts never cause silent data loss.
