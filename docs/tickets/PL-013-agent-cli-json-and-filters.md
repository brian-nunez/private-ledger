# PL-013: Machine-Readable CLI (`--format json|table`), Structured Errors & Query Filters

- **Status:** Blocked by `PL-012`
- **Phase:** 4 — Agent-First CLI (`cmd/ledger`)
- **Depends On:** `PL-012`

## Problem & Goal

Agents will operate PrivateLedger primarily through `cmd/ledger`. Currently `cmd/ledger` only emits tabwriter human text, returns only exit code `1` for all failures, and has no query filtering flags on `transactions`.

Upgrade `cmd/ledger` to be agent-first with `--format json|table`, structured JSON error envelopes, deterministic exit codes, and full transaction query filters—while keeping `cmd/ledger` a thin adapter with zero business logic.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: `cmd/ledger` parses `os.Args` without the stdlib `flag` package, writes only to explicit `io.Writer`s, contains zero business logic, and has zero `//nolint` or `t.Skip*`.

## Scope & Files

- `cmd/ledger/output.go` (new: unified JSON envelope + error code mapper + exit code resolver)
- `cmd/ledger/args.go` (support global `--format table|json` and transaction filter flags)
- `cmd/ledger/commands.go`
- `cmd/ledger/main.go`
- `cmd/ledger/main_test.go`, `cmd/ledger/cli_coverage_test.go`

## Contracts & Implementation Details

1. **Global `--format table|json` Flag**
   - Default: `table` (preserves current human-readable output).
   - Reject invalid format values with exit code `2`.

2. **JSON Response Envelope (`--format json`)**
   - On success (`stdout`):
     ```json
     {"ok": true, "command": "transactions", "data": ...}
     ```
   - On failure (`stdout` when `--format json`, so agents parse a single stream cleanly):
     ```json
     {"ok": false, "command": "import", "error": {"code": "verification_failed", "message": "...", "details": ...}}
     ```
   - Map `domain.Err*` sentinels via `errors.Is` to stable machine codes:
     - `usage_error` (exit `2`)
     - `verification_failed` / `integrity_failed` (exit `3`)
     - `duplicate_artifact` / `manual_override_conflict` / `invalid_transition` (exit `4`)
     - `not_found` (exit `5`)
     - `internal_error` (exit `1`)

3. **Transaction Query Filters on `ledger transactions`**
   - `--account <id>`, `--batch <id>`, `--from <YYYY-MM-DD>`, `--to <YYYY-MM-DD>`, `--bucket <id>`, `--flow-type <id>`, `--overridden-only`, `--search <text>`.

## Out of Scope

- Adding new subcommands (`backup`, `check`, `diff`, `export`, etc.) — covered in `PL-014`.

## Acceptance Criteria

- [ ] All 6 existing commands (`verify`, `import`, `batches`, `transactions`, `edit`, `rollback`) support `--format json` and emit valid JSON on both success and failure.
- [ ] Exit codes (`0`, `1`, `2`, `3`, `4`, `5`) are deterministic and tested for every error class.
- [ ] `ledger transactions` filters correctly across all new flags in both `table` and `json` modes.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
