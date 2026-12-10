# PrivateLedger

PrivateLedger is a local-first personal finance vault in Go for manual monthly imports of financial statements and pay stubs, backed by a single pure-Go SQLite database. Currently building the core data layer (domain types, SQLite vault, versioned ingestion, verification, canonical ledger, and CLI) before adding UI or HTTP consumers.

## Layout

- `cmd/ledger/` — thin CLI adapter (`verify`, `import`, `diff`, `edit`, `rollback`); parses `os.Args` without `flag` and writes only to explicit `io.Writer`s.
- `internal/controller/` — composition root wiring builders, adapters, domain aggregates, and observers.
- `internal/domain/` — pure domain types (`Money`, `MicroPct`, `Date`), state interfaces, sentinel errors, and AST architecture boundary tests (`boundary_test.go`). Zero third-party dependencies, zero I/O.
- `internal/schema/` — versioned import/export envelopes and pure-function upcaster chain (`v1 -> v2 -> ... -> current`).
- `internal/verify/` — pure reconciliation, deduplication, and conflict evaluation over `internal/domain` types and read-only ports.
- `internal/ingest/` — ingestion pipeline orchestration, batch lifecycle state machine, observer fan-out, and format adapters (`adaptors/jsonv1`, future `adaptors/csv`).
- `internal/ledger/` — canonical ledger aggregates, edit/override protection, and SQLite repository adapters (`adaptors/sqlite`).
- `internal/storage/sqlitevault/` — domain-agnostic SQLite engine (`modernc.org/sqlite`), forward-only SQL migrations, and pre-migration backups.
- `docs/` — architecture specs (`data-architecture.md`, `product-overview.md`), import schemas (`schemas/`), and ADRs (`adr/`).
- `scripts/` — pinned tool installer (`tools.sh`) and tamper-evident guardrail audit (`guardrail-check.sh` + `guardrail-check_test.sh`).

Imports flow strictly downward per `docs/data-architecture.md`; cycles and core-to-adapter leaks are forbidden and enforced by `internal/domain/boundary_test.go`.

## Commands

Run `make tools` once to install pinned binaries into `.tools/` before running checks.

- `make tools` — install pinned `golangci-lint`, `govulncheck`, `deadcode`, and `gremlins` into `.tools/`
- `make fmt` — format Go sources with pinned `golangci-lint fmt` and auto-fix lint issues
- `make fmt-check` — fail if any Go file is unformatted
- `make vet` — run `go vet ./...`
- `make lint` — run pinned `golangci-lint run ./...`
- `make vuln` — run pinned `govulncheck ./...`
- `make deadcode` — fail if pinned `deadcode -test ./...` finds unreachable functions
- `make test` — run `go test -race ./...`
- `make coverage` — run race-enabled `Test*` tests and enforce 100% statement coverage using raw statement counts
- `make fuzz-coverage` — replay fuzz seeds and enforce at least 90% reported statement coverage for each entry point listed in the Makefile
- `make test-fuzz` — check fuzz seed coverage, require a fuzz target in each package containing a listed entry point, and run all discovered targets (`FUZZTIME=30s` default; use `FUZZTIME=5m` for deeper runs)
- `make test-mutation` — run pinned `gremlins` across the module with 95% minimum mutation efficacy, 100% mutation coverage, and failure on timed-out or errored mutants
- `make test-scripts` — run guardrail script self-tests (`scripts/guardrail-check_test.sh`)
- `make tidy-check` — verify `go.mod` / `go.sum` are tidy (`go mod tidy -diff`)
- `make guardrail-check` — audit git diff for protected guardrail edits, `//nolint`, and `t.Skip`
- `make check` — run the primary CI job's local checks (`fmt-check`, `vet`, `lint`, `vuln`, `deadcode`, `coverage`, `test-scripts`, `tidy-check`); CI runs fuzzing, mutation testing, and the guardrail audit separately

## Conventions

- **No `float64` for money or rates:** use `int64` minor units (`Money`, cents) and `int64` scaled basis points (`MicroPct`, `1/10000` of a percent).
- **No `time.Time` for calendar dates:** use the dedicated `Date` (`YYYY-MM-DD`) value type to avoid timezone drift.
- **Silent core:** packages under `internal/` never print to stdout/stderr, parse flags, call `os.Exit`, or panic on invalid input; return typed values and sentinel errors (`errors.Is` / `errors.As`).
- **Raw SQL only:** no ORM; all SQLite queries and forward-only migrations are explicit SQL using `modernc.org/sqlite` as the sole direct dependency.
- **Zero suppressions:** never add `//nolint` directives or `t.Skip*` calls. Fix the underlying issue; any justified exception lives in `.golangci.yml` scoped to the exact file and rule.
- **Five-pattern architecture:** separate Builder, State, Observer, Adapter, and Controller per `docs/data-architecture.md`.

## Commits

Every commit follows [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/).

```text
<type>(<scope>): <summary>

<body>

<footers>
```

*   **Type**: `feat` (new behavior), `fix` (corrected behavior), `docs`, `refactor` (no behavior change), `perf`, `test`, `build`, `ci`, `style` (formatting only), `chore`, `revert`.
*   **Scope**: the area changed, from this project's areas: `domain`, `vault`, `schema`, `verify`, `ingest`, `ledger`, `controller`, `cli`, `docs`, `ci`, `guardrails`. Omit it only when the change spans the whole repository.
*   **Summary**: imperative mood, lowercase, no trailing period, 72 characters or fewer. It names the change in behavior: `fix(verify): reject mismatched statement closing balance`, not `fix(verify): update reconcile.go`.
*   **Body**: required unless the summary alone tells a reviewer everything. Wrap at 72 columns. State:
    *   **Why**: the problem, bug or need that prompted the change.
    *   **What**: the approach, and what now behaves differently.
    *   **Impact**: anything a reader must know: migrations, config changes, follow-ups, trade-offs taken.

    Every sentence carries information a reviewer cannot get from the diff. A body with nothing to add is left out.
*   **Footers**: `BREAKING CHANGE: <what breaks and how to migrate>` for incompatible changes (and `!` after the type or scope); `Refs: #<issue>` or `Closes: #<issue>` for tracked work.
*   **One logical change per commit.**

Example:

```text
fix(verify): reject mismatched statement closing balance

Statements with both opening and closing balances were accepted when
the sum of transactions drifted from the reported closing balance.

Reconciliation now compares opening_balance + sum(transactions) against
closing_balance and returns a blocking verification error on mismatch.
Existing valid statements are unaffected.

Closes: #12
```

## Decisions

Architecture decisions live in `docs/adr/`. Decisions costly to reverse get a MADR 4 record before implementation, per `docs/adr/README.md`.

## Boundaries

- **Protected guardrail paths** (require explicit maintainer approval and trigger `guardrail-check`): `.golangci.yml`, `Makefile`, `scripts/`, `.github/`, `AGENTS.md`, `internal/domain/boundary_test.go`.
- **Immutable history:** never edit an applied SQL migration under `internal/storage/sqlitevault/migrations/` or a frozen golden fixture for a historical import schema version.
- **Direct dependencies:** `modernc.org/sqlite` is the sole direct dependency; adding any new direct dependency requires Brian's explicit approval.
- **Never commit local vault files:** `*.db`, `*.db-wal`, `*.db-shm`, `*.bak.*.db`, and `.env` are gitignored and must never be tracked.
