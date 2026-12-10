---
status: "accepted"
date: 2026-12-09
decision-makers: Brian Nunez
---

# Local-First Go Data Core, Pure-Go SQLite Vault, and Versioned Ingestion

## Context and Problem Statement

PrivateLedger is a local-first personal finance vault centered on manual monthly imports of financial statements and pay stubs. Before building UIs, HTTP APIs, or projections, we must decide how to structure the core data layer, storage engine, mutation model, and schema evolution strategy so years of personal financial history remain accurate, auditable, and portable.

## Decision Drivers

* **Data integrity:** Exact monetary math with zero `float64` money or rates, deterministic statement and pay-stub reconciliation, and file/record deduplication.
* **Safe mutability:** Post-import corrections (categorization, rules, manual fixes) must preserve provenance and prevent overlapping re-imports or auto-assign rules from silently overwriting manual edits.
* **Flexible input sources:** Support standardized JSON today and future formats (CSV, institution-specific exports, manual forms) without rewriting core verification or storage.
* **Long-term backwards compatibility:** Both the vault database schema and historical import/export files must survive schema evolution over years of personal financial history.
* **Zero-friction local portability:** Single-binary builds with no external database daemon or C toolchain requirement across macOS, Linux, and Windows.

## Considered Options

* Pure-Go core library with `modernc.org/sqlite`, raw SQL, three-layer storage, five-pattern separation, and versioned upcasters
* Go core with CGO SQLite (`mattn/go-sqlite3`) and an ORM
* Client-server PostgreSQL database with direct handler-level parsing

## Decision Outcome

Chosen option: "Pure-Go core library with `modernc.org/sqlite`, raw SQL, three-layer storage, five-pattern separation, and versioned upcasters", because it is the only option that combines zero-CGO single-file portability, strict financial-math and SQL control, immutable provenance with pinned manual overrides, and two-axis backwards compatibility.

Specifically, the architecture adopts five concrete commitments:

1. **Go Core Library with Thin Entry Points:** Domain logic, verification, schema upcasting, and persistence live in silent Go packages under `internal/`. Entry points (`cmd/ledger` CLI first, HTTP/Web UI later) are thin adapters wired through `internal/controller`.
2. **Pure-Go SQLite (`modernc.org/sqlite`) with Raw SQL:** The canonical vault is a single local SQLite file configured with `WAL` mode and `foreign_keys = ON`, using `modernc.org/sqlite` as the sole direct database dependency and explicit raw SQL for all queries and migrations.
3. **Three-Layer Storage & Override Protection:** Immutable raw vault (`raw_artifacts`, `import_batches` with SHA-256 hashes), canonical editable ledger (`accounts`, `statements`, `transactions`, `pay_stubs`, `monthly_income_periods`, `income_baselines`, `flow_types`, `buckets`, `merchant_groups`, `categorization_rules`), and audit log with pinned overrides (`audit_events`, `overridden_fields_json`).
4. **Two-Axis Backwards Compatibility:** Forward-only numbered SQL migrations tracked in `schema_migrations` with automatic timestamped pre-migration vault backups, paired with an integer `schema_version` on import/export envelopes and a pure-function upcaster chain (`v1 -> v2 -> ... -> current`) verified against frozen golden fixtures.
5. **Five-Pattern Separation of Concerns:** Builder for vault/pipeline configuration, State for explicit batch (`Staged -> Verified -> Committed / Rejected / RolledBack`) and income-period (`Projected <-> Actual`) lifecycles, Observer for decoupled audit logging and side effects, Adapter for isolating SQLite and format decoders behind domain interfaces, and Controller as the composition root.

### Consequences

* Good, because financial math stays exact (zero `float64` money or rates) and calendar dates avoid timezone drift via a dedicated `Date` type.
* Good, because every imported artifact has full SHA-256 provenance, atomic rollback capability, and protection against silent overwrites of manual edits.
* Good, because builds require zero external services and zero C toolchains, remaining portable across macOS, Linux, and Windows.
* Good, because strict downward package boundaries keep domain, schema, and verification packages pure and fast to unit test.
* Bad, because writing raw SQL migrations and explicit schema upcasters takes more upfront discipline than an ORM or schemaless dump.
* Bad, because SQLite is single-writer; future remote or mobile access will need a thin API or sync layer over this core rather than direct multi-writer database connections.

### Confirmation

Compliance is verified continuously by:

* `internal/domain/boundary_test.go` (AST tests enforcing the downward package DAG, zero user I/O in core packages, and zero `//nolint` directives).
* `go.mod` review confirming `modernc.org/sqlite` remains the sole direct dependency.
* `.golangci.yml` enforcing `unqueryvet`, `rowserrcheck`, `sqlclosecheck`, `depguard`, and `forbidigo`.
* Frozen golden fixtures for every historical `schema_version` tested in `internal/schema` and migration/backup tests in `internal/storage/sqlitevault`.

## Pros and Cons of the Options

### Pure-Go core library with `modernc.org/sqlite`, raw SQL, three-layer storage, and versioned upcasters

Single local SQLite vault accessed via `modernc.org/sqlite` and raw SQL, wrapped behind domain ports with explicit state machines, observers, and pure schema upcasters.

* Good, because zero CGO enables simple cross-compilation and reproducible local/CI builds without a C compiler.
* Good, because raw SQL makes foreign keys, check constraints, transactions, and migrations explicit and auditable.
* Good, because three-layer storage separates immutable raw provenance from editable ledger rows and audit history.
* Neutral, because single-writer concurrency fits a single-user personal finance vault.
* Bad, because every schema evolution requires both a forward-only SQL migration and (when envelope formats change) an explicit upcaster plus golden fixture.

### Go core with CGO SQLite (`mattn/go-sqlite3`) and an ORM

Single local SQLite vault accessed through the CGO SQLite driver and a Go ORM (such as GORM or Ent) with auto-migration.

* Good, because `mattn/go-sqlite3` is mature and slightly faster on write-heavy microbenchmarks.
* Good, because an ORM reduces boilerplate for simple CRUD queries.
* Bad, because CGO complicates cross-compilation, CI runners, and developer setup across macOS, Linux, and Windows.
* Bad, because ORM auto-migrations and reflection hide exact SQL behavior, making financial constraints, transactions, and backwards-compatible migrations harder to verify.

### Client-server PostgreSQL database with direct handler-level parsing

A separate PostgreSQL server holding ledger tables with CLI/HTTP handlers parsing import files directly into database tables.

* Good, because PostgreSQL offers strong multi-writer concurrency and rich SQL types.
* Bad, because requiring a running database server violates the local-first single-file vault goal and complicates backup and portability.
* Bad, because coupling file parsing to handlers makes adding new formats (CSV, institution exports) and running deterministic dry-run verification harder without a live database.

## More Information

* Detailed architecture, package DAG, table schemas, and state machines: [`docs/data-architecture.md`](../data-architecture.md).
* Version 1 import envelope specification: [`docs/schemas/import-v1.md`](../schemas/import-v1.md).
