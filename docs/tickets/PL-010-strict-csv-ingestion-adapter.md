# PL-010: Strict CSV Ingestion Adapter (`internal/ingest/adaptors/csv`)

- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-008`

## Problem & Goal

`docs/data-architecture.md` and `internal/domain/boundary_test.go:91-95` already reserve `internal/ingest/adaptors/csv` for CSV statement imports. Data-in must remain **strict**: declarative JSON mapping profiles (no heuristic column guessing), exact decimal/date parsing (zero `float64`), hard errors on malformed rows, and full execution through the existing `Upcast -> Verify -> Stage -> Commit` pipeline.

## Scope & Files

- `internal/ingest/adaptors/csv/profile.go` (new: strict `MappingProfile` loader)
- `internal/ingest/adaptors/csv/decoder.go` (new: implements `adaptors.Decoder`)
- `internal/ingest/adaptors/csv/decoder_test.go`, `fuzz_test.go`, `testdata/` (new)
- `internal/controller/controller.go` (format-aware `Verify`, `Diff`, `Stage`, `Import` while preserving existing `jsonv1` signatures)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: exact `domain.Money` (`int64` cents) and `domain.Date` (`YYYY-MM-DD`) only; zero `float64`; silent `internal/`; zero `//nolint` or `t.Skip*`.
- `internal/ingest/adaptors/csv` is already registered in `internal/domain/boundary_test.go` (allowed imports: `internal/domain`, `internal/ingest/adaptors`, `internal/schema`). Do not modify `boundary_test.go`.

## Out of Scope

- Heuristic auto-detection of unknown CSV formats.
- CLI flags (`--input-format csv --profile ...`) — covered in `PL-014`.

## Acceptance Criteria: Strict CSV Ingestion Adapter

### Drafted Criteria

GIVEN a valid CSV file and a strict `MappingProfile` JSON specifying account metadata, `date_layout` (from allowlist `YYYY-MM-DD`, `MM/DD/YYYY`, `YYYY/MM/DD`), and `amount` column mapping
WHEN `csv.Decoder.Decode` decodes the raw bytes
THEN it returns a `schema.RawEnvelope` with `SourceFormat == "csv"`, `SchemaVersion == 1`, `PayloadType == "statement"`, SHA-256 of the raw CSV bytes, and exact `domain.Money` / `domain.Date` transactions

GIVEN a `MappingProfile` configured with `debit` and `credit` columns instead of a single `amount` column
WHEN `csv.Decoder.Decode` decodes valid rows where each row populates exactly one of `debit` or `credit`
THEN debit rows produce negative `domain.Money` and credit rows produce positive `domain.Money` (respecting `invert_sign` when set)

GIVEN a decoded CSV `RawEnvelope`
WHEN it is passed through `Controller` (`Diff`, `Stage`, `Import`, `Rollback`)
THEN it executes the exact same `Upcast -> Verify -> Stage -> Commit -> Rollback` lifecycle, deduplication, and override-conflict checks as `jsonv1`

### Suggested Edge Cases Not Yet Covered

GIVEN a `MappingProfile` JSON containing an unknown field or configuring both `amount` and `debit`/`credit`
WHEN the profile is loaded
THEN loading fails with a typed validation error before reading any CSV rows
- Why: prevents silent misconfiguration of data-in profiles.

GIVEN a CSV file with a missing required header, ragged column count on row N, invalid date, or monetary value with more than 2 fractional digits
WHEN `csv.Decoder.Decode` runs
THEN decoding fails with a hard error citing the 1-based row number and column name and emits no partial payload
- Why: data-in must never silently skip or truncate malformed rows.

GIVEN a CSV row in `debit`/`credit` mode where both `debit` and `credit` are populated or both are empty
WHEN `csv.Decoder.Decode` runs
THEN decoding fails with a hard error citing the 1-based row number
- Why: prevents ambiguous sign interpretation on financial transactions.

GIVEN a CSV file exported by Excel with a leading UTF-8 BOM (`\xEF\xBB\xBF`) on the header row
WHEN `csv.Decoder.Decode` matches the first configured column name
THEN the BOM is stripped cleanly so the header matches without failing
- Why: bank CSV exports frequently include a UTF-8 BOM.

### Open Questions

- Should `MappingProfile` also support an optional `currency_symbol` / negative-parentheses format like `($45.20)` in v1, or strictly require optional `$` + comma thousands separators + leading `-`?

### Verification Oracle

- **Raw source of truth:** `internal/ingest/adaptors/types.go`, `internal/ingest/adaptors/jsonv1/decoder.go`, `internal/domain/boundary_test.go:91-95`.
- **External proof:** Golden CSV fixtures (bank checking, credit card with `invert_sign`, debit/credit split), `FuzzDecodeCSV` fuzz target, and end-to-end SQLite commit/rollback tests, plus `make check && make test-fuzz && make test-mutation`.
