# PL-008: Pre-Commit `diff` Engine & Staged-Batch Inspect / Reject Workflows

- **Status:** Blocked by `PL-003`
- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-003`

## Problem & Goal

`docs/data-architecture.md` and `AGENTS.md` specify a `diff` workflow and explicit `Staged | Verified -> Rejected` handling so users and agents can inspect the exact effect of an import (accounts to create, balance before/after/delta, records to add, duplicates, override conflicts, warnings, errors) before committing.

Currently `Controller` only exposes `Verify` (dry-run report without balance deltas) and one-shot `Import` (stage + verify + commit immediately).

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/`, no `float64` money/rates, raw SQL only, zero `//nolint` or `t.Skip*`.
- `Diff` must be strictly read-only (zero writes to SQLite).

## Scope & Files

- `internal/verify/diff.go` (new)
- `internal/verify/diff_test.go` (new)
- `internal/ingest/pipeline.go` (add `Diff`, `RejectBatch`, `GetBatchDetail`)
- `internal/ingest/ingest_test.go`
- `internal/controller/controller.go` (expose `Diff`, `Stage`, `CommitBatch`, `RejectBatch`, `GetBatch`)
- `internal/controller/controller_test.go`

## Contracts & Implementation Details

1. **`verify.BuildDiff(ctx, payload, report, reader) (*DiffSummary, error)`**
   - Returns structured `DiffSummary`:
     - `PayloadType schema.PayloadType`
     - `AccountChanges []AccountBalanceDiff`: `{AccountID, Institution, Name, MaskLast4, IsNew bool, BeforeBalance *domain.Money, AfterBalance domain.Money, Delta domain.Money}`
     - `NewTransactions int`, `NewPayStubs int`, `Duplicates int`, `Conflicts int`, `Warnings int`, `Errors int`
     - `CanCommit bool` (`len(report.Errors) == 0`)
     - `Report *verify.Report`

2. **Two-Step Staged Workflow (`internal/ingest` & `internal/controller`)**
   - `Controller.Diff(ctx, format string, raw []byte, filename string) (*ingest.DiffResult, error)` — runs `Decode -> Upcast -> Verify -> BuildDiff` without mutating storage.
   - `Controller.Stage(ctx, format string, raw []byte, filename string) (*ingest.StageResult, error)` — persists `raw_artifacts` + `import_batches` (`staged` -> `verified` or `rejected` if verification fails) without modifying canonical ledger tables.
   - `Controller.CommitBatch(ctx, batchID string) (*ImportResult, error)` — commits an already `verified` batch atomically and notifies `AuditObserver`s.
   - `Controller.RejectBatch(ctx, batchID, reason string) (domain.ImportBatch, error)` — transitions `staged | verified -> rejected` via batch state machine, records audit event (`entity_type = "import_batch"`), and preserves `raw_artifacts` for provenance. Rejects illegal transitions (`committed`, `rolled_back`, `rejected`) with `domain.ErrInvalidTransition`.
   - `Controller.GetBatch(ctx, batchID string) (domain.ImportBatch, error)`.

## Out of Scope

- CLI wiring (`diff`, `stage`, `commit`, `reject`) — covered in `PL-014`.

## Acceptance Criteria

- [ ] `Diff` performs zero database writes and accurately computes `BeforeBalance`, `AfterBalance`, and `Delta` for both `statement` and `account_snapshot` payloads.
- [ ] `Stage` followed by `CommitBatch` yields identical canonical ledger state to one-shot `Import`.
- [ ] `RejectBatch` transitions `staged` and `verified` batches to `rejected`, leaves `raw_artifacts` intact, and fails with `domain.ErrInvalidTransition` on `committed` or `rolled_back` batches.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
