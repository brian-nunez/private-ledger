# PL-011: Lossless Versioned Canonical Vault Export & Round-Trip Verification

- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-004`, `PL-005`, `PL-006`, `PL-007`

## Problem & Goal

Users own their financial history and need a portable, schema-versioned (`export-v1`) JSON bundle export covering every canonical table (and optionally Layer 1 `raw_artifacts`) with exact string-encoded money and rates, proven lossless via automated round-trip tests into a fresh vault.

## Scope & Files

- `internal/export/bundle.go` (new: `BundleV1`, deterministic encoder, strict decoder `DecodeBundleV1`)
- `internal/export/bundle_test.go`, `internal/export/roundtrip_test.go` (new)
- `internal/controller/controller.go` (`ExportVaultBundle`)
- `internal/domain/boundary_test.go` (register `internal/export` with allowed imports `internal/domain`, `internal/ledger` — **protected guardrail path**)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: zero `float64` in DTOs or JSON output (all money as exact decimal strings, all rates as exact percentage strings, all dates as `YYYY-MM-DD`); silent `internal/`; zero `//nolint` or `t.Skip*`.

## Out of Scope

- Filtered ad-hoc slices (`json`, `ndjson`, `csv`) — covered in `PL-012`.
- CLI `export` subcommand — covered in `PL-014`.

## Acceptance Criteria: Lossless Versioned Canonical Vault Export

### Drafted Criteria

GIVEN a vault populated across all canonical tables (`accounts`, `account_rate_schedules`, `statements`, `transactions`, `pay_stubs`, `income_baselines`, `monthly_income_periods`, `flow_types`, `buckets`, `merchant_groups`, `categorization_rules`, `import_batches`, `audit_events`)
WHEN `Controller.ExportVaultBundle(ctx, ExportOptions{IncludeRawArtifacts: false}, w)` is called
THEN a valid `schema_version: 1` JSON document is written to `w` containing every canonical row with all money as exact decimal strings, all rates as exact decimal percent strings, and all dates as `YYYY-MM-DD`

GIVEN a vault with immutable rows in `raw_artifacts`
WHEN `Controller.ExportVaultBundle(ctx, ExportOptions{IncludeRawArtifacts: true}, w)` is called
THEN the exported JSON includes every `raw_artifacts` row with base64-encoded `raw_bytes` and its recorded `sha256`

GIVEN two consecutive calls to `Controller.ExportVaultBundle` on an unmodified vault with the same fixed `ExportedAt` timestamp
WHEN the resulting byte streams are compared
THEN the outputs are byte-for-byte identical

GIVEN a bundle produced from a fully populated vault (including manual overrides, rules, rate schedules, income schedules, audit events, and raw artifacts)
WHEN the bundle is decoded with `DecodeBundleV1` and loaded into a fresh `:memory:` vault
THEN every table in the restored vault matches the original vault with zero lost or altered fields

### Suggested Edge Cases Not Yet Covered

GIVEN an export JSON bundle containing an unknown field or a JSON floating-point number where a decimal money string is expected
WHEN `DecodeBundleV1` decodes it
THEN decoding fails with a typed error
- Why: prevents silent precision loss or schema drift when reading exported bundles.

GIVEN an empty newly-migrated vault (containing only preset `flow_types` and `buckets`)
WHEN `Controller.ExportVaultBundle` is called
THEN empty entity slices serialize as JSON `[]` (never `null`) and presets are included
- Why: keeps JSON consumer schemas predictable without null-array special cases.

GIVEN a writer `w` that returns an I/O error mid-stream
WHEN `Controller.ExportVaultBundle` is called
THEN the error is propagated wrapped without panicking
- Why: satisfies silent-core error handling and 100% branch coverage.

### Open Questions

- **Guardrail approval (BIG decision):** Adding `internal/export` requires registering it in protected file `internal/domain/boundary_test.go`. Confirm maintainer approval before editing `boundary_test.go`.

### Verification Oracle

- **Raw source of truth:** `internal/storage/sqlitevault/migrations/0001_initial.sql`, `internal/domain/entities.go`, `docs/schemas/import-v1.md:7-17`.
- **External proof:** Full round-trip test in `internal/export/roundtrip_test.go` asserting exact equality across every table in a fresh SQLite vault, plus `make check && make test-fuzz && make test-mutation`.
