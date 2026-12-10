# PL-009: Immutable `raw_artifacts` Replay & Deterministic Ledger Re-Verification

- **Status:** Blocked by `PL-008`
- **Phase:** 3 — Strict Data-In & Flexible, Lossless Data-Out
- **Depends On:** `PL-008`

## Problem & Goal

Layer 1 (`raw_artifacts`) stores the immutable raw bytes of every imported file. That only guarantees zero data loss if we can deterministically replay all committed artifacts through the live `Decode -> Upcast -> Verify -> Stage -> Commit` pipeline into a fresh vault and prove the canonical ledger matches (accounting explicitly for post-import manual overrides and rules).

## Non-Negotiable Constraints

- Follow `AGENTS.md`: silent `internal/`, raw SQL only, no `float64` money/rates, zero `//nolint` or `t.Skip*`.
- Replay verification must never mutate the live vault.

## Scope & Files

- `internal/ledger/ports.go` (add `ListCommittedBatchesWithArtifacts(ctx)` on `ReadRepository`)
- `internal/ledger/adaptors/sqlite/reads.go` (implement chronological committed-batch + artifact query)
- `internal/ingest/replay.go` (new: comparison logic separating expected manual/rule drift from unexpected divergence)
- `internal/ingest/replay_test.go` (new)
- `internal/controller/controller.go` (`ReplayVerify(ctx) (*ReplayReport, error)`)
- `internal/controller/controller_test.go`

## Contracts & Implementation Details

1. **`Controller.ReplayVerify(ctx context.Context) (*ReplayReport, error)`**
   - Loads all `import_batches` with `state == 'committed'` ordered by `committed_at ASC, id ASC`, along with their `raw_artifacts`.
   - Opens an ephemeral in-memory vault (`sqlitevault.NewVaultBuilder().WithPath(":memory:")`) and wires a fresh `ingest.Pipeline` + `sqlite.Repository`.
   - Replays every artifact in chronological order using its recorded `source_format` through `StageAndVerify` + `Commit`.
   - Compares canonical state between the replayed vault and the live vault:
     - Accounts: key, group, tax bucket, balance (note any account with manual `audit_events` as `ExpectedManualDrift`).
     - Statements: period, opening/closing balance, reconciled flag.
     - Transactions: match by `dedupe_fingerprint`; any difference on a field listed in live `overridden_fields_json` (or set by `source = 'rule'` audit event) is recorded as `ExpectedManualDrift`; any other difference or missing/extra row is recorded as `UnexpectedDivergence`.
     - Pay stubs: match by `dedupe_fingerprint`; same override-aware classification.
   - Returns `ReplayReport{Clean bool, BatchesReplayed int, ExpectedDrift []ReplayDiff, Divergences []ReplayDiff, BatchErrors []ReplayBatchError}` where `Clean == (len(Divergences) == 0 && len(BatchErrors) == 0)`.

## Out of Scope

- Overwriting or repairing the live vault from replay output.
- CLI `replay-verify` subcommand — covered in `PL-014`.

## Acceptance Criteria

- [ ] A vault with multiple committed `statement`, `pay_stubs`, and `account_snapshot` batches (no manual edits) replays with `Clean: true`, 0 divergences, and 0 expected drift.
- [ ] A vault where transactions or pay stubs were manually edited reports those exact fields under `ExpectedDrift` while remaining `Clean: true`.
- [ ] A vault with an un-audited tampered transaction amount or corrupted raw artifact fails with `Clean: false` and reports the exact batch/fingerprint divergence.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
