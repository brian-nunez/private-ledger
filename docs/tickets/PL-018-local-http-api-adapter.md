# PL-018: Local-Only HTTP API Adapter (`internal/httpapi` + `ledger serve`)

- **Status:** Blocked by `PL-014`, `PL-015`, `PL-016`, `PL-017`
- **Phase:** 6 — Local HTTP API & Warm Editorial UI (Near End)
- **Depends On:** `PL-014`, `PL-015`, `PL-016`, `PL-017`

## Problem & Goal

Expose `internal/controller` and `internal/analytics` over a thin, local-only HTTP JSON API (`ledger serve`) using Go's stdlib `net/http` (zero new third-party dependencies) so the Web UI (and any future mobile/local client) consumes the exact same verified Go core.

## Non-Negotiable Constraints

- Follow `AGENTS.md`: **zero new direct Go dependencies** (stdlib `net/http` Go 1.22+ pattern routing only), zero `float64` money/rates in DTOs, silent `internal/httpapi` (no direct stdout/stderr prints; inject optional logger/observer if needed), zero `//nolint` or `t.Skip*`.
- **Protected guardrail notice:** introducing `internal/httpapi` requires maintainer approval to register it in `internal/domain/boundary_test.go` (allowed imports: `internal/controller`, `internal/domain`, `internal/schema`, `internal/verify`, `internal/ingest`, `internal/ledger`, `internal/export`, `internal/analytics`).

## Scope & Files

- `internal/httpapi/server.go` (new: router, middleware, loopback/origin guards, error status mapper)
- `internal/httpapi/handlers_*.go` (new: thin JSON handlers grouped by vault, imports, ledger, analytics, export)
- `internal/httpapi/server_test.go` (new: `httptest` integration tests backed by real SQLite vault)
- `cmd/ledger/cmd_serve.go` (new: `ledger serve --vault <path> [--addr 127.0.0.1:8420] [--static-dir <dir>]`)
- `internal/domain/boundary_test.go` (register `internal/httpapi` — requires maintainer approval)

## Contracts & Implementation Details

1. **Local-First Security Defaults**
   - Default listen address: `127.0.0.1:8420`. Refuse non-loopback addresses unless `--allow-remote` is explicitly passed.
   - Enforce `http.MaxBytesReader` on all request bodies (e.g., 16 MiB for imports, 1 MiB for mutations).
   - Reject cross-origin mutating requests (`Origin` header present and not matching allowed localhost origin).
   - Graceful shutdown on `ctx.Done()` (`SIGINT`/`SIGTERM`) with clean `Controller.Close()`.

2. **Exact-Precision JSON DTOs**
   - Money values serialized as `{"cents": 1248042, "decimal": "12480.42"}` (or exact decimal strings on input).
   - Rates serialized as `{"micro_pct": 42500, "decimal": "4.2500"}`.
   - Dates serialized as `"YYYY-MM-DD"`.

3. **Endpoints (thin wrappers over `Controller`)**
   - Vault: `GET /api/v1/health`, `GET /api/v1/vault/integrity`, `POST /api/v1/vault/backup`, `POST /api/v1/vault/replay-verify`.
   - Imports: `POST /api/v1/imports/diff`, `POST /api/v1/imports/stage`, `POST /api/v1/imports/{batchId}/commit`, `POST /api/v1/imports/{batchId}/reject`, `POST /api/v1/imports/{batchId}/rollback`, `GET /api/v1/batches`.
   - Ledger: `GET/POST /api/v1/accounts`, `PATCH /api/v1/accounts/{id}`, `GET/PUT/DELETE /api/v1/accounts/{id}/rates`, `POST /api/v1/accounts/{id}/rates/fill-forward`, `GET /api/v1/transactions`, `PATCH /api/v1/transactions/{id}`, `DELETE /api/v1/transactions/{id}/overrides/{field}`, `GET /api/v1/pay-stubs`, `PATCH /api/v1/pay-stubs/{id}`, `GET/PUT /api/v1/income/baseline/{year}`, `GET/PATCH /api/v1/income/periods/{year}/{month}`, `POST /api/v1/income/periods/{year}/apply-baseline`, `GET/POST/DELETE /api/v1/taxonomy/flow-types|buckets|merchant-groups`, `GET/POST/DELETE /api/v1/rules`, `POST /api/v1/rules/apply`, `GET/POST/DELETE /api/v1/caps`, `GET /api/v1/audit`, `GET /api/v1/export`.
   - Analytics: `GET /api/v1/analytics/overview`, `GET /api/v1/analytics/cashflow`, `GET /api/v1/analytics/income`, `GET /api/v1/analytics/projections`.

4. **HTTP Status Mapping**
   - `400` invalid JSON/args, `404` `domain.ErrNotFound`, `409` duplicate/override conflict/invalid transition, `422` `domain.ErrVerificationFailed`.

## Out of Scope

- Frontend HTML/CSS/JS application — covered in `PL-019`–`PL-021`.

## Acceptance Criteria

- [ ] Every endpoint is tested end-to-end via `httptest` against a real SQLite vault, including error status codes and cross-origin rejection.
- [ ] Non-loopback bind is rejected by default.
- [ ] Zero third-party Go dependencies added to `go.mod`.

## Verification

```sh
make check
make test-fuzz
make test-mutation
```
