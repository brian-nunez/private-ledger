# PL-012: Flexible Filtered Data-Out Slices (`json`, `ndjson`, `csv`)

- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-011`

## Problem & Goal

Data-out should be flexible so agents, spreadsheets, and tax/reporting scripts can pull filtered slices (`transactions`, `accounts`, `pay_stubs`, `statements`, `batches`, `audit_events`) in `json`, `ndjson`, or `csv` format without querying SQLite directly.

## Scope & Files

- `internal/ledger/ports.go` (extend `TransactionFilter` with `DateFrom`, `DateTo`, `BucketID`, `FlowTypeID`, `MerchantGroupID`, `OnlyOverridden`, `Search`)
- `internal/ledger/adaptors/sqlite/reads.go` (parameterized SQL filter queries)
- `internal/export/slices.go` (new)
- `internal/controller/controller.go` (`ExportSlice`)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: parameterized SQL only (zero SQL string interpolation), exact decimal strings for money/rates (zero `float64`), `YYYY-MM-DD` for dates, silent `internal/`, zero `//nolint` or `t.Skip*`.

## Out of Scope

- CLI `export` and `transactions` filter flags (`PL-013`, `PL-014`).

## Acceptance Criteria: Flexible Filtered Data-Out Slices

### Drafted Criteria

GIVEN transactions across multiple accounts, dates, buckets, flow types, merchant groups, and override states
WHEN `ListTransactions` is called with any combination of `AccountID`, `BatchID`, `DateFrom`, `DateTo`, `BucketID`, `FlowTypeID`, `MerchantGroupID`, `OnlyOverridden`, and `Search`
THEN only matching transactions are returned in deterministic `posted_date DESC, id ASC` order

GIVEN a valid `SliceRequest` for any supported kind (`transactions`, `accounts`, `pay_stubs`, `statements`, `batches`, `audit_events`) with `Format == "json"`
WHEN `Controller.ExportSlice(ctx, req, w)` is called
THEN a valid JSON array is written to `w` with exact decimal money strings and `YYYY-MM-DD` dates

GIVEN a valid `SliceRequest` with `Format == "ndjson"`
WHEN `Controller.ExportSlice(ctx, req, w)` is called
THEN one self-contained JSON object per line is written to `w`

GIVEN a valid `SliceRequest` with `Format == "csv"`
WHEN `Controller.ExportSlice(ctx, req, w)` is called
THEN RFC 4180 CSV with a deterministic header row and one row per matching record is written to `w` via `encoding/csv`

### Suggested Edge Cases Not Yet Covered

GIVEN a `TransactionFilter` where `DateFrom` is after `DateTo`
WHEN `ListTransactions` or `ExportSlice` is called
THEN the call fails with a typed validation error before querying SQLite
- Why: prevents confusing empty results caused by inverted date arguments.

GIVEN a `Search` string containing SQL `LIKE` wildcards (`%`, `_`) or quotes
WHEN `ListTransactions` filters by `Search`
THEN wildcards are escaped and bound as SQL parameters so they match literally with zero SQL injection risk
- Why: protects query correctness and SQL safety.

GIVEN a filter matching zero records
WHEN `Controller.ExportSlice` is called in `json`, `ndjson`, and `csv` formats
THEN `json` writes `[]`, `ndjson` writes 0 bytes, and `csv` writes only the header row
- Why: guarantees downstream parsers and scripts handle empty slices cleanly.

GIVEN an unsupported `SliceKind` or `SliceFormat`
WHEN `Controller.ExportSlice` is called
THEN the call fails with a typed validation error and writes 0 bytes to `w`
- Why: fails fast before emitting partial output.

### Verification Oracle

- **Raw source of truth:** `internal/ledger/ports.go:12-16`, `internal/ledger/adaptors/sqlite/reads.go`, `internal/export/bundle.go`.
- **External proof:** SQLite filter tests covering every filter field and wildcard escaping, plus parsing exported `json`, `ndjson`, and `csv` outputs back via stdlib `encoding/json` and `encoding/csv` to verify exact cent fidelity, plus `make check && make test-fuzz && make test-mutation`.
