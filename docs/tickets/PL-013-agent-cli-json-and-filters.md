# PL-013: Machine-Readable CLI (`--format json|table`), Structured Errors & Query Filters

- **Phase:** 4 — Agent-First CLI (`cmd/ledger`)
- **Depends On:** `PL-012`

## Problem & Goal

Agents will operate PrivateLedger primarily through `cmd/ledger`. Currently `cmd/ledger` emits only human tabwriter text, uses exit code `1` for every error, and has no filtering flags on `transactions`.

Add global `--format json|table`, structured JSON error envelopes, deterministic exit codes, and full query filter flags on `ledger transactions` while keeping `cmd/ledger` a thin adapter.

## Scope & Files

- `cmd/ledger/output.go` (new: JSON envelope, error-code mapper, exit-code resolver)
- `cmd/ledger/args.go`, `cmd/ledger/commands.go`, `cmd/ledger/main.go`
- `cmd/ledger/main_test.go`, `cmd/ledger/cli_coverage_test.go`

## Non-Negotiable Constraints

- Follow `AGENTS.md`: parse `os.Args` without the stdlib `flag` package, write only to explicit `io.Writer`s, keep business logic in `internal/controller`, zero `//nolint` or `t.Skip*`.

## Out of Scope

- Adding new subcommands (`backup`, `check`, `diff`, `export`, etc.) — covered in `PL-014`.

## Acceptance Criteria: Machine-Readable CLI Output & Query Filters

### Drafted Criteria

GIVEN any existing `ledger` command (`verify`, `import`, `batches`, `transactions`, `edit`, `rollback`) invoked with `--format json` on valid input
WHEN the command completes
THEN `stdout` contains a single valid JSON object `{"ok": true, "command": "<cmd>", "data": ...}`, `stderr` is empty, and the exit code is `0`

GIVEN any existing `ledger` command invoked with `--format json` that fails with a domain or usage error
WHEN the command completes
THEN `stdout` contains a single valid JSON object `{"ok": false, "command": "<cmd>", "error": {"code": "<stable_code>", "message": "..."}}`

GIVEN a `ledger` command that fails with a specific error category
WHEN `run(...)` maps the error to an exit code
THEN usage/argument errors exit `2`, verification/integrity errors exit `3`, duplicate/override/transition conflicts exit `4`, not-found errors exit `5`, and other runtime errors exit `1`

GIVEN a vault with transactions across accounts, batches, dates, buckets, flow types, and overrides
WHEN `ledger transactions --vault <path>` is invoked with any combination of `--account`, `--batch`, `--from`, `--to`, `--bucket`, `--flow-type`, `--overridden-only`, and `--search`
THEN only matching transactions are printed in the requested format (`table` or `json`)

### Suggested Edge Cases Not Yet Covered

GIVEN an invalid `--format` value (e.g., `--format xml`)
WHEN any command is invoked
THEN the command exits with code `2` and reports the invalid format
- Why: fails fast on typos instead of silently falling back to `table`.

GIVEN `--from` or `--to` passed with a non-`YYYY-MM-DD` date string
WHEN `ledger transactions` is invoked
THEN the command exits with code `2` without opening or mutating the vault
- Why: rejects malformed date filters deterministically at argument parsing.

GIVEN a command invoked without `--format`
WHEN it runs
THEN it defaults to `table` mode, preserving existing human-readable output behavior
- Why: keeps backwards compatibility for manual terminal use.

### Verification Oracle

- **Raw source of truth:** `cmd/ledger/main.go`, `cmd/ledger/args.go`, `cmd/ledger/commands.go`, `internal/domain/errors.go`.
- **External proof:** CLI unit and fuzz tests invoking `run(...)` across every command and error sentinel, decoding `stdout` via `encoding/json` and asserting exact exit codes, plus `make check && make test-fuzz && make test-mutation`.
