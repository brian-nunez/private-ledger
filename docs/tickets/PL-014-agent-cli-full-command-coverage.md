# PL-014: Full CLI Coverage for Vault Ops, Data-In/Out, Taxonomy, Rules & Income

- **Status:** Blocked by `PL-001`, `PL-002`, `PL-006`, `PL-008`, `PL-009`, `PL-010`, `PL-013`
- **Phase:** 4 — Agent-First CLI (`cmd/ledger`)
- **Depends On:** `PL-001`, `PL-002`, `PL-006`, `PL-008`, `PL-009`, `PL-010`, `PL-013`

## Problem & Goal

Give agents and power users complete, non-interactive CLI coverage over every vault durability, ingestion, export, and canonical ledger operation implemented in Phases 1–3, all supporting `--format json|table`.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: parse `os.Args` without `flag`, write only to explicit `io.Writer`s, keep all business logic in `internal/controller`, zero `//nolint` or `t.Skip*`.
- Non-interactive: never block waiting for stdin confirmation; require explicit flags (e.g., `--force`) for destructive or override-clearing operations.

## Scope & Files

- `cmd/ledger/main.go` (command dispatch + updated usage/help)
- `cmd/ledger/cmd_vault.go` (new: `backup`, `restore`, `check`, `replay-verify`)
- `cmd/ledger/cmd_ingest.go` (new: `diff`, `stage`, `commit`, `reject`, plus CSV `--input-format` / `--profile` on `verify`/`import`)
- `cmd/ledger/cmd_export.go` (new: `export`)
- `cmd/ledger/cmd_ledger.go` (new: `accounts`, `pay-stubs`, `reset-override`, `rules`, `taxonomy`, `income`, `audit`)
- Corresponding `*_test.go` files in `cmd/ledger/`

## Contracts & Implementation Details

Add thin subcommands (all accepting `--vault <path>` and `--format table|json`):

1. **Vault Durability (`cmd_vault.go`)**
   - `backup --vault <path> --out <dest>`
   - `restore --vault <path> --from <backup> [--backup-dir <dir>]`
   - `check --vault <path>` (exits `3` if unhealthy)
   - `replay-verify --vault <path>` (exits `3` if unexpected divergences exist)

2. **Data-In (`cmd_ingest.go`)**
   - `diff --vault <path> <file> [--input-format jsonv1|csv] [--profile <file>]`
   - `stage --vault <path> <file> [--input-format jsonv1|csv] [--profile <file>]`
   - `commit --vault <path> --batch <id>`
   - `reject --vault <path> --batch <id> [--reason <text>]`
   - Extend `verify` and `import` with `--input-format jsonv1|csv` and `--profile <file>`.

3. **Data-Out (`cmd_export.go`)**
   - `export --vault <path> --kind bundle|transactions|accounts|pay-stubs|statements|batches|audit [--output-format json|ndjson|csv] [--include-raw] [--out <file>]` (writes to stdout if `--out` is omitted).

4. **Canonical Ledger (`cmd_ledger.go`)**
   - `accounts list|create|edit|archive|rates`
   - `pay-stubs list|edit|edit-amounts|reset-override`
   - `reset-override --vault <path> --tx <id> --field <field> [--reason <text>]`
   - `rules list|save|delete|apply|from-tx`
   - `taxonomy flow-types|buckets|groups` (`list|save|delete`)
   - `income baseline|periods|apply-baseline|sync-stubs`
   - `audit --vault <path> [--entity-type <type>] [--entity-id <id>]`

## Out of Scope

- Analytics subcommands (`analytics overview|cashflow|income|projections`) — added in `PL-017`.
- `ledger serve` HTTP server — added in `PL-018`.

## Acceptance Criteria

- [ ] Every subcommand is listed in `ledger help` and supports `--format json` and `--format table`.
- [ ] End-to-end CLI workflow test covers `import` (jsonv1 + csv) -> `diff` -> `edit` -> `rules apply` -> `export --kind bundle` -> `backup` -> `check` -> `replay-verify` -> `rollback`.
- [ ] Every command stays thin (delegates directly to `internal/controller`).

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
