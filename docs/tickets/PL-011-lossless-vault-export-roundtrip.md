# PL-011: Lossless Versioned Canonical Vault Export & Round-Trip Verification

- **Status:** Blocked by `PL-004`, `PL-005`, `PL-006`, `PL-007`
- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-004`, `PL-005`, `PL-006`, `PL-007`

## Problem & Goal

Users own their financial data and must be able to export the entire vault into a portable, schema-versioned, human-inspectable JSON bundle—and prove with automated round-trip tests that exporting and restoring into a fresh vault loses zero data, zero precision, and zero provenance.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: zero `float64` in DTOs or serialization (all money as exact decimal strings, all rates as exact percentage strings, all dates as `YYYY-MM-DD`); silent `internal/`; zero `//nolint` or `t.Skip*`.
- **Protected guardrail notice:** introducing the new `internal/export` package requires maintainer approval to register `internal/export` in `internal/domain/boundary_test.go` (allowed imports: `internal/domain`, `internal/ledger`).

## Scope & Files

- `internal/export/bundle.go` (new: `BundleV1`, deterministic writer/encoder, and bundle reader/validator)
- `internal/export/bundle_test.go` (new)
- `internal/export/roundtrip_test.go` (new: full vault -> export -> fresh vault restore -> table-by-table equality test)
- `internal/controller/controller.go` (`ExportVaultBundle(ctx, opts, w io.Writer)`)
- `internal/domain/boundary_test.go` (register `internal/export` — requires maintainer approval)

## Contracts & Implementation Details

1. **Versioned Bundle Format (`export-v1`)**
   ```json
   {
     "schema_version": 1,
     "exported_at": "2026-12-10T16:00:00Z",
     "vault_schema_version": 2,
     "include_raw_artifacts": true,
     "data": {
       "accounts": [],
       "account_rate_schedules": [],
       "statements": [],
       "transactions": [],
       "pay_stubs": [],
       "income_baselines": [],
       "monthly_income_periods": [],
       "flow_types": [],
       "buckets": [],
       "merchant_groups": [],
       "categorization_rules": [],
       "import_batches": [],
       "audit_events": [],
       "raw_artifacts": []
     }
   }
   ```
   - `raw_artifacts` included when `opts.IncludeRawArtifacts == true` (base64-encoded `raw_bytes` + `sha256`).
   - All slices deterministically sorted by primary key / date before serialization so two exports of identical vault state produce identical bytes (excluding `exported_at`).
   - All `domain.Money` serialized via exact decimal string (`"12480.42"`); all `domain.MicroPct` serialized via exact decimal percentage string (`"4.2500"`); all `domain.Date` via `"YYYY-MM-DD"`.

2. **Round-Trip Verification**
   - Provide a strict bundle decoder (`DecodeBundleV1` with `DisallowUnknownFields`) and a test-verified restore helper so `roundtrip_test.go` populates every table (including manual overrides, rules, rate schedules, income baselines, monthly periods, audit events, and raw artifacts), exports to JSON, decodes, loads into a fresh `:memory:` vault, and asserts exact equality across every single entity and field.

## Out of Scope

- Filtered ad-hoc CSV/NDJSON slices — covered in `PL-012`.
- CLI `export` subcommand — covered in `PL-014`.

## Acceptance Criteria

- [ ] Exporting a populated vault produces valid, deterministic JSON with zero floating-point numbers for money or rates.
- [ ] `roundtrip_test.go` proves 100% lossless round-trip across every canonical table (and Layer 1 `raw_artifacts` when `IncludeRawArtifacts` is true).
- [ ] Unknown fields or invalid decimal strings in a bundle are rejected by `DecodeBundleV1`.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
