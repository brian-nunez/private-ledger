# PL-009: Immutable `raw_artifacts` Replay & Deterministic Ledger Re-Verification

- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-008`

## Problem & Goal

Layer 1 (`raw_artifacts`) stores immutable raw bytes of every imported file. To guarantee zero data loss and verify long-term upcaster/pipeline determinism, add a read-only `ReplayVerify` operation that replays all committed artifacts in chronological order into an ephemeral `:memory:` vault and compares the resulting canonical state against the live vault.

## Scope & Files

- `internal/ledger/ports.go` (`ListCommittedBatchesWithArtifacts`)
- `internal/ledger/adaptors/sqlite/reads.go`
- `internal/ingest/replay.go` (new)
- `internal/controller/controller.go` (`ReplayVerify`)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/`, raw SQL only, no `float64` money/rates, zero `//nolint` or `t.Skip*`.
- Must never mutate the live vault.

## Out of Scope

- Automatically overwriting or repairing live vault rows from replay output.
- CLI `replay-verify` subcommand (`PL-014`).

## Acceptance Criteria: Immutable `raw_artifacts` Replay & Re-Verification

### Drafted Criteria

GIVEN a live vault containing multiple committed `statement`, `pay_stubs`, and `account_snapshot` batches with no post-import manual edits
WHEN `Controller.ReplayVerify(ctx)` is called
THEN all committed batches replay chronologically into an ephemeral `:memory:` vault and the returned `ReplayReport` has `Clean == true`, `BatchesReplayed` equal to the committed batch count, zero `Divergences`, and zero `BatchErrors`

GIVEN a live vault where a transaction's `bucket_id` or `display_description` was manually edited (recorded in `overridden_fields_json`)
WHEN `Controller.ReplayVerify(ctx)` is called
THEN that difference is classified in `ReplayReport.ExpectedDrift` and `ReplayReport.Clean` remains `true`

GIVEN a live vault where a transaction's `amount_cents` was modified directly in SQLite without a recorded override or audit event
WHEN `Controller.ReplayVerify(ctx)` is called
THEN `ReplayReport.Clean` is `false` and `ReplayReport.Divergences` identifies the transaction fingerprint, field name, replayed value, and live value

GIVEN a live vault containing both `committed` and `rolled_back` / `rejected` batches
WHEN `Controller.ReplayVerify(ctx)` is called
THEN only `committed` batches are replayed in `committed_at ASC, id ASC` order

### Suggested Edge Cases Not Yet Covered

GIVEN a live vault whose `raw_artifacts.raw_bytes` for a committed batch cannot be decoded or fails verification on replay
WHEN `Controller.ReplayVerify(ctx)` is called
THEN `ReplayReport.Clean` is `false` and `ReplayReport.BatchErrors` names the failing `batch_id` and underlying error
- Why: detects broken upcasters or corrupted raw artifacts that would break disaster recovery.

GIVEN a live vault with a transaction whose taxonomy fields were updated by `ApplyRules` (`source = 'rule'` in `audit_events`) without manual `overridden_fields_json`
WHEN `Controller.ReplayVerify(ctx)` is called
THEN rule-applied field differences are classified in `ExpectedDrift` rather than false-positive `Divergences`
- Why: prevents legitimate post-import categorization rules from failing replay verification.

GIVEN an empty vault with zero committed batches
WHEN `Controller.ReplayVerify(ctx)` is called
THEN `ReplayReport.Clean` is `true` with `BatchesReplayed == 0`
- Why: handles freshly initialized vaults cleanly.

### Verification Oracle

- **Raw source of truth:** `internal/ledger/adaptors/sqlite/batch_store.go`, `internal/ingest/pipeline.go`, `docs/data-architecture.md:94-116`.
- **External proof:** End-to-end tests running real imports + manual edits + rule applications + direct SQLite tamper injection and asserting exact `ReplayReport` verdicts while confirming zero mutations to the live vault, plus `make check && make test-fuzz && make test-mutation`.
