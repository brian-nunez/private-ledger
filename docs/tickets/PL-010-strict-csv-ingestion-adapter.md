# PL-010: Strict CSV Ingestion Adapter (`internal/ingest/adaptors/csv`)

- **Status:** Blocked by `PL-008`
- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-008`

## Problem & Goal

`docs/data-architecture.md` and `internal/domain/boundary_test.go` already reserve `internal/ingest/adaptors/csv` so institution CSV exports (checking, credit card, brokerage) can be imported directly without ad-hoc converter scripts. Data-in must remain **strict**: no heuristic column guessing, no silent row skipping, no `float64` parsing, and full participation in `Upcast -> Verify -> Stage -> Commit`.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: `domain.Money` (`int64` cents) and `domain.Date` (`YYYY-MM-DD`) only; zero `float64`; silent `internal/`; zero `//nolint` or `t.Skip*`.
- `internal/ingest/adaptors/csv` is already registered in `internal/domain/boundary_test.go` with allowed imports `internal/domain`, `internal/ingest/adaptors`, `internal/schema` (plus Go stdlib `encoding/csv`, `encoding/json`, etc.). Do not modify `boundary_test.go`.

## Scope & Files

- `internal/ingest/adaptors/csv/profile.go` (new: strict JSON `MappingProfile` loader with `DisallowUnknownFields`)
- `internal/ingest/adaptors/csv/decoder.go` (new: implements `adaptors.Decoder`, produces `schema.RawEnvelope` v1)
- `internal/ingest/adaptors/csv/decoder_test.go` (new)
- `internal/ingest/adaptors/csv/fuzz_test.go` (new: `FuzzDecodeCSV`)
- `internal/ingest/adaptors/csv/testdata/` (golden CSV + profile fixtures)
- `internal/controller/controller.go` (support format selection `jsonv1` / `csv` with profile)

## Contracts & Implementation Details

1. **Declarative `MappingProfile` (strict JSON, no unknown fields)**
   ```go
   type MappingProfile struct {
       Name        string             `json:"name"`
       Account     AccountProfile     `json:"account"`      // institution, name, mask_last4, account_group, tax_bucket
       DateLayout  string             `json:"date_layout"`  // allowlist: "YYYY-MM-DD", "MM/DD/YYYY", "YYYY/MM/DD"
       Columns     ColumnMapping      `json:"columns"`      // posted_date, description, amount OR (debit + credit), optional running_balance, optional external_id
       InvertSign  bool               `json:"invert_sign"`  // e.g. credit card CSVs where charges are positive
       SkipRows    int                `json:"skip_rows"`    // optional leading metadata rows before header
   }
   ```
   - Reject profiles that specify both `amount` and `debit`/`credit`, or neither.
   - Reject unsupported `date_layout` values.

2. **Strict CSV Decoding (`Decoder.Decode`)**
   - Compute SHA-256 of raw CSV bytes for `RawArtifact` deduplication.
   - Parse CSV with `encoding/csv` (`FieldsPerRecord = 0` so ragged rows are hard errors).
   - Verify all configured header names exist and are unique (trimming optional UTF-8 BOM on first header).
   - For every data row (reporting 1-based line number on any error):
     - Parse date via exact allowlisted layout into `domain.Date`.
     - Parse money string (strip optional `,` thousands separators and optional `$` prefix only if well-formed; reject >2 fractional digits, empty values, or scientific notation) directly into `domain.Money` (`int64` cents) — zero `float64`.
     - If `debit`/`credit` mode: reject rows where both are non-empty or both are empty.
     - Apply `InvertSign` cleanly on `int64` cents.
   - Emit `schema.RawEnvelope` (`SourceFormat: "csv"`, `SchemaVersion: 1`, `PayloadType: schema.PayloadTypeStatement`, `Period` spanning min..max `posted_date`) so the pipeline runs full `Upcast -> Verify -> Stage -> Commit`.

3. **Controller Support**
   - Allow `Controller.VerifyWithFormat`, `DiffWithFormat`, `StageWithFormat`, `ImportWithFormat` (or format + decoder options) while keeping existing `Verify`/`Import` signatures backwards-compatible for `jsonv1`.

## Out of Scope

- Heuristic auto-detection of unknown CSV layouts.
- CLI flags (`--input-format csv --profile ...`) — covered in `PL-014`.

## Acceptance Criteria

- [ ] Valid CSV + profile flows end-to-end through `Verify -> Diff -> Stage -> Commit -> Rollback` identically to `jsonv1`.
- [ ] Missing required headers, ragged rows, invalid dates, >2-decimal amounts, or ambiguous debit+credit rows return a hard error naming the 1-based row and column.
- [ ] `FuzzDecodeCSV` runs cleanly with zero panics.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
