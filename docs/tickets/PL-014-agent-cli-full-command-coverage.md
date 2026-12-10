# PL-014: Full CLI Coverage for Vault Ops, Data-In/Out, Taxonomy, Rules & Income

- **Phase:** 4 — Agent-First CLI (`cmd/ledger`)
- **Depends On:** `PL-001`, `PL-002`, `PL-006`, `PL-008`, `PL-009`, `PL-010`, `PL-013`

## Problem & Goal

Expose every vault durability, ingestion, export, and canonical ledger operation built in Phases 1–3 as non-interactive, scriptable `cmd/ledger` subcommands supporting both `--format table` and `--format json` so agents can drive the entire data workflow headlessly before any UI exists.

## Scope & Files

- `cmd/ledger/main.go` (dispatch + usage)
- `cmd/ledger/cmd_vault.go` (`backup`, `restore`, `check`, `replay-verify`)
- `cmd/ledger/cmd_ingest.go` (`diff`, `stage`, `commit`, `reject`, CSV `--input-format` / `--profile` on `verify` & `import`)
- `cmd/ledger/cmd_export.go` (`export`)
- `cmd/ledger/cmd_ledger.go` (`accounts`, `pay-stubs`, `reset-override`, `rules`, `taxonomy`, `income`, `audit`)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: parse `os.Args` without `flag`, write only to explicit `io.Writer`s, zero business logic in `cmd/ledger`, zero interactive stdin prompts, zero `//nolint` or `t.Skip*`.

## Out of Scope

- Analytics subcommands (`PL-017`).
- `ledger serve` HTTP server (`PL-018`).

## Acceptance Criteria: Full CLI Coverage for Vault, Data-In/Out & Ledger

### Drafted Criteria

GIVEN a file-backed vault
WHEN `ledger backup --vault <path> --out <dest> --format json` is run
THEN a verified backup file is created at `<dest>` and `stdout` contains the JSON `BackupResult` with SHA-256 and byte size (exit `0`)

GIVEN a vault on disk
WHEN `ledger check --vault <path> --format json` or `ledger replay-verify --vault <path> --format json` is run
THEN exit code is `0` when healthy/clean and `3` when any integrity error or unexpected replay divergence is found

GIVEN a `jsonv1` or `csv` (+ `--profile <file>`) input file
WHEN `ledger diff`, `ledger stage`, `ledger commit --batch <id>`, or `ledger reject --batch <id>` is run
THEN each subcommand delegates to `Controller` and emits the structured result in `table` or `json` format

GIVEN a populated vault
WHEN `ledger export --vault <path> --kind bundle|transactions|accounts|pay-stubs|statements|batches|audit --output-format json|ndjson|csv [--include-raw] [--out <file>]` is run
THEN the export is written to `<file>` (or `stdout` when `--out` is omitted) and exits `0`

GIVEN a vault with accounts, pay stubs, taxonomy, categorization rules, income baselines/periods, and audit events
WHEN `ledger accounts`, `ledger pay-stubs`, `ledger reset-override`, `ledger rules`, `ledger taxonomy`, `ledger income`, or `ledger audit` is run
THEN each subcommand executes the corresponding `Controller` operation and renders the result in `table` or `json` format

### Suggested Edge Cases Not Yet Covered

GIVEN `ledger import --input-format csv` invoked without `--profile <file>`
WHEN argument parsing runs
THEN the command exits with code `2` explaining that `--profile` is required for CSV input
- Why: prevents ambiguous CSV imports with no declarative mapping profile.

GIVEN `ledger export --kind bundle --output-format csv`
WHEN argument validation runs
THEN the command exits with code `2` because canonical vault bundles only support JSON format
- Why: rejects incompatible kind/format combinations explicitly.

GIVEN `ledger restore --vault <path> --from <corrupt-file>`
WHEN the restore runs
THEN the command exits with code `3` and leaves `<path>` untouched
- Why: confirms CLI propagates storage restore integrity errors cleanly.

### Verification Oracle

- **Raw source of truth:** `cmd/ledger/main.go`, `cmd/ledger/commands.go`, `internal/controller/controller.go`.
- **External proof:** End-to-end CLI tests driving a real temp-dir SQLite vault through `import (jsonv1 + csv) -> diff -> edit -> rules apply -> export -> backup -> check -> replay-verify -> rollback` in both `table` and `json` modes, plus `make check && make test-fuzz && make test-mutation`.
