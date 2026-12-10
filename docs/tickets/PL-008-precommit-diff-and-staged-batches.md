# PL-008: Pre-Commit `diff` Engine & Staged-Batch Inspect / Reject Workflows

- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-003`

## Problem & Goal

`docs/data-architecture.md` and `AGENTS.md` specify a `diff` workflow and explicit `Staged | Verified -> Rejected` handling so users and agents can inspect the exact impact of an import (accounts to create, balance before/after/delta, records to add, duplicates, override conflicts, warnings, errors) before committing.

Add a read-only `diff` engine in `internal/verify` and expose two-step `Stage` / `CommitBatch` / `RejectBatch` / `GetBatch` operations on `internal/ingest` and `internal/controller`.

## Scope & Files

- `internal/verify/diff.go` (new)
- `internal/ingest/pipeline.go` (`Diff`, `RejectBatch`, `GetBatchDetail`)
- `internal/controller/controller.go` (`Diff`, `Stage`, `CommitBatch`, `RejectBatch`, `GetBatch`)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/`, exact `domain.Money`, raw SQL only, zero `//nolint` or `t.Skip*`.
- `Diff` must be strictly read-only (zero writes to SQLite).

## Out of Scope

- CLI subcommands (`diff`, `stage`, `commit`, `reject`) — covered in `PL-014`.

## Acceptance Criteria: Pre-Commit `diff` Engine & Staged-Batch Workflows

### Drafted Criteria

GIVEN a valid `statement` or `account_snapshot` payload referencing an existing account with known `current_balance_cents`
WHEN `Controller.Diff(ctx, format, raw, filename)` is called
THEN the returned `DiffSummary` includes that account's exact `BeforeBalance`, `AfterBalance`, and `Delta` without writing any rows to SQLite

GIVEN a valid import payload referencing an account key that does not yet exist in `accounts`
WHEN `Controller.Diff(ctx, format, raw, filename)` is called
THEN the corresponding `AccountBalanceDiff` has `IsNew == true` and `BeforeBalance == nil`

GIVEN a valid import file with zero blocking verification errors
WHEN `Controller.Stage(ctx, format, raw, filename)` is called
THEN `raw_artifacts` and `import_batches` (in state `verified`) are persisted while `accounts`, `statements`, `transactions`, and `pay_stubs` remain unchanged

GIVEN a batch in state `verified`
WHEN `Controller.CommitBatch(ctx, batchID)` is called
THEN the batch transitions atomically to `committed`, records are applied to canonical tables, and `AuditObserver`s receive all emitted events

GIVEN a batch in state `staged` or `verified`
WHEN `Controller.RejectBatch(ctx, batchID, reason)` is called
THEN the batch transitions to `rejected`, an `audit_events` row (`entity_type = 'import_batch'`) is recorded, and the linked `raw_artifacts` row remains preserved

### Suggested Edge Cases Not Yet Covered

GIVEN an import payload containing a blocking verification error (e.g., statement balance mismatch)
WHEN `Controller.Diff` is called
THEN `DiffSummary.CanCommit` is `false` and `DiffSummary.Errors` lists the blocking error count alongside `Report.Errors`
- Why: lets callers and UIs gate commit buttons deterministically on `CanCommit`.

GIVEN a batch already in state `committed` or `rolled_back`
WHEN `Controller.RejectBatch(ctx, batchID, reason)` is called
THEN the call fails with `domain.ErrInvalidTransition` and leaves the batch state unchanged
- Why: enforces the batch lifecycle state machine in `docs/data-architecture.md:76-86`.

GIVEN a batch in state `rejected`
WHEN `Controller.CommitBatch(ctx, batchID)` is called
THEN the call fails with `domain.ErrInvalidTransition` and writes zero canonical records
- Why: prevents committing a batch that failed verification or was explicitly rejected.

GIVEN a non-existent `batchID`
WHEN `Controller.CommitBatch`, `Controller.RejectBatch`, or `Controller.GetBatch` is called
THEN the call fails with `domain.ErrNotFound`
- Why: avoids masking missing batch IDs as state-transition errors.

### Verification Oracle

- **Raw source of truth:** `docs/data-architecture.md:52-86`, `internal/ingest/pipeline.go`, `internal/ingest/batch.go`, `internal/verify/evaluate.go`.
- **External proof:** Integration tests comparing `Stage -> CommitBatch` canonical SQLite state against one-shot `Import`, verifying zero DB writes during `Diff`, and testing every invalid state transition, plus `make check && make test-fuzz && make test-mutation`.
