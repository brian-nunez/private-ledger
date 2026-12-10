# PL-018: Local-Only HTTP API Adapter (`internal/httpapi` + `ledger serve`)

- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-014`, `PL-015`, `PL-016`, `PL-017`

## Problem & Goal

Expose `internal/controller` and `internal/analytics` over a thin, local-only HTTP JSON API (`ledger serve`) using Go stdlib `net/http` (zero new third-party dependencies) so the Web UI consumes the exact same verified Go core.

## Scope & Files

- `internal/httpapi/server.go`, `internal/httpapi/handlers_*.go` (new)
- `cmd/ledger/cmd_serve.go` (new: `ledger serve --vault <path> [--addr 127.0.0.1:8420] [--static-dir <dir>] [--allow-remote]`)
- `internal/domain/boundary_test.go` (register `internal/httpapi` — **protected guardrail path**)

## Non-Negotiable Constraints

- Follow `AGENTS.md`: **zero new direct Go dependencies** (stdlib `net/http` only), zero `float64` money/rates in JSON DTOs, silent `internal/httpapi`, zero `//nolint` or `t.Skip*`.

## Out of Scope

- Multi-user authentication, cloud deployment, or frontend build pipeline (`PL-019`–`PL-021`).

## Acceptance Criteria: Local-Only HTTP API Adapter

### Drafted Criteria

GIVEN `ledger serve --vault <path>` started with default flags
WHEN the server binds its listener
THEN it binds strictly to `127.0.0.1:8420` and `GET /api/v1/health` responds HTTP `200` with `{"ok": true}`

GIVEN a running `httpapi.Server` backed by a real SQLite vault
WHEN any read endpoint (`/api/v1/vault/integrity`, `/api/v1/accounts`, `/api/v1/transactions`, `/api/v1/pay-stubs`, `/api/v1/batches`, `/api/v1/audit`, `/api/v1/export`, `/api/v1/analytics/overview|cashflow|income|projections`) is requested
THEN it returns HTTP `200` with JSON where all monetary values include exact integer `cents` + decimal strings, all rates include `micro_pct` + decimal strings, and all dates use `"YYYY-MM-DD"`

GIVEN a running `httpapi.Server`
WHEN a mutating request (`POST`, `PUT`, `PATCH`, `DELETE`) is sent to any import, ledger, taxonomy, rule, income, or vault endpoint with valid JSON and same-origin headers
THEN the mutation delegates directly to `Controller` and returns HTTP `200` (or `201`) with the resulting entity or audit event

GIVEN a running `httpapi.Server` receiving a request that triggers a `domain.Err*` sentinel error
WHEN the handler maps the error to an HTTP response
THEN `domain.ErrNotFound` returns `404`, `domain.ErrVerificationFailed` returns `422`, `domain.ErrDuplicateArtifact` / `domain.ErrManualOverrideConflict` / `domain.ErrInvalidTransition` return `409`, and malformed JSON/params return `400` with a structured error body

### Suggested Edge Cases Not Yet Covered

GIVEN `ledger serve` invoked with a non-loopback `--addr` (e.g., `0.0.0.0:8420`) without `--allow-remote`
WHEN startup validation runs
THEN the command exits with code `2` and does not open a network socket
- Why: prevents accidentally exposing a local personal finance vault on a LAN or public interface.

GIVEN a `POST`/`PATCH`/`DELETE` request carrying a cross-origin `Origin` header (e.g., `https://evil.example`)
WHEN the middleware inspects the request
THEN the server rejects it with HTTP `403` before invoking the handler
- Why: protects local localhost APIs against cross-site request forgery from other browser tabs.

GIVEN a request body exceeding the configured `http.MaxBytesReader` limit (16 MiB for imports, 1 MiB for JSON mutations)
WHEN the handler reads the body
THEN the server responds HTTP `413` and does not allocate unbounded memory
- Why: bounds memory usage against malformed or oversized payloads.

### Open Questions

- **Guardrail approval (BIG decision):** Adding `internal/httpapi` requires registering it in protected file `internal/domain/boundary_test.go`. Confirm maintainer approval before editing `boundary_test.go`.

### Verification Oracle

- **Raw source of truth:** `internal/controller/controller.go`, `internal/domain/errors.go`, `docs/adr/0001-data-layer-and-storage.md`.
- **External proof:** `httptest.NewServer` integration tests against a real SQLite vault exercising every route, status code, loopback guard, CSRF `Origin` guard, and `MaxBytesReader` limit, plus `make check && make test-fuzz && make test-mutation`.
