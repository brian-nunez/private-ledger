# PL-012: Flexible Filtered Data-Out Slices (`json`, `ndjson`, `csv`)

- **Status:** Blocked by `PL-011`
- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-011`

## Problem & Goal

While data-in must remain strict, data-out should be flexible so agents, spreadsheets, and tax/reporting scripts can query and export clean, filtered slices (`json`, `ndjson`, `csv`) without touching SQLite directly.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: exact decimal string formatting for money/rates (zero `float64`), `YYYY-MM-DD` for dates, parameterized SQL only, silent `internal/`, zero `//nolint` or `t.Skip*`.

## Scope & Files

- `internal/ledger/ports.go` (extend `TransactionFilter` with `DateFrom`, `DateTo`, `BucketID`, `FlowTypeID`, `MerchantGroupID`, `OnlyOverridden`, `Search`)
- `internal/ledger/adaptors/sqlite/reads.go` (implement parameterized SQL filtering for transactions, statements, audit events)
- `internal/export/slices.go` (new: `SliceFormat` = `json|ndjson|csv`, `SliceKind` = `transactions|accounts|pay_stubs|statements|batches|audit_events`)
- `internal/export/slices_test.go` (new)
- `internal/controller/controller.go` (`ExportSlice(ctx, req, w io.Writer)`)

## Contracts & Implementation Details

1. **Extended `TransactionFilter`**
   - `AccountID`, `BatchID`, `DateFrom domain.Date`, `DateTo domain.Date`, `BucketID`, `FlowTypeID`, `MerchantGroupID`, `OnlyOverridden bool`, `Search string` (case-insensitive substring match against `raw_description` / `display_description` using parameterized `LIKE` with escaped wildcards).
   - Reject invalid filter ranges (`!DateFrom.IsZero() && !DateTo.IsZero() && DateFrom.After(DateTo)`) with a typed validation error.

2. **Slice Exporter (`internal/export/slices.go`)**
   - Supports formats: `json` (array), `ndjson` (one JSON object per line), and `csv` (RFC 4180 via `encoding/csv` with fixed header row).
   - Supports kinds: `transactions`, `accounts`, `pay_stubs`, `statements`, `batches`, `audit_events`.
   - Deterministic ordering for every kind (e.g., transactions ordered by `posted_date DESC, id ASC`).
   - Exact decimal strings for money (`"-184.60"`) and rates (`"4.2500"`).

## Out of Scope

- CLI wiring — covered in `PL-013` / `PL-014`.

## Acceptance Criteria

- [ ] Every filter field on `TransactionFilter` works individually and in combination using strictly parameterized SQL.
- [ ] All 6 slice kinds export cleanly in `json`, `ndjson`, and `csv` with exact cent preservation.
- [ ] Empty result sets emit `[]` (json), empty stream (ndjson), or header-only row (csv) cleanly.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
