SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c

TOOLS_DIR := $(CURDIR)/.tools
GOLANGCI_LINT := $(TOOLS_DIR)/golangci-lint
GOVULNCHECK := $(TOOLS_DIR)/govulncheck
DEADCODE := $(TOOLS_DIR)/deadcode
GREMLINS := $(TOOLS_DIR)/gremlins
FUZZTIME ?= 5s
export UNIT_COVERAGE_THRESHOLD := 100
export FUZZ_COVERAGE_THRESHOLD := 100
export MUTATION_COVERAGE_THRESHOLD := 100
export MUTATION_EFFICACY_THRESHOLD := 100

FUZZ_ENTRY_POINTS := cmd/ledger/args.go:parseCommandArgs \
	internal/controller/controller.go:Verify \
	internal/domain/date.go:ParseDate internal/domain/micropct.go:ParseMicroPct \
	internal/domain/money.go:ParseMoney \
	internal/ingest/batch.go:Verify internal/ingest/batch.go:Commit \
	internal/ingest/batch.go:Reject internal/ingest/batch.go:Rollback \
	internal/ingest/adaptors/jsonv1/decoder.go:Decode \
	internal/ledger/adaptors/sqlite/reads.go:ListTransactions \
	internal/ledger/adaptors/sqlite/reads.go:buildListTransactionsQuery \
	internal/ledger/rules.go:MatchRule internal/schema/upcaster.go:UpcastToCurrent \
	internal/storage/sqlitevault/migrations.go:parseMigrationVersion internal/verify/evaluate.go:Evaluate

.PHONY: tools fmt fmt-check vet lint vuln deadcode test coverage fuzz-coverage test-fuzz test-mutation test-scripts tidy-check guardrail-check check

tools:
	./scripts/tools.sh

fmt: tools
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		"$(GOLANGCI_LINT)" fmt ./...; \
		"$(GOLANGCI_LINT)" run --fix ./...; \
	else \
		echo "No Go packages yet; skipping fmt."; \
	fi

fmt-check: tools
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		diff_out="$$("$(GOLANGCI_LINT)" fmt --diff ./...)"; \
		if [ -n "$$diff_out" ]; then \
			echo "$$diff_out"; \
			exit 1; \
		fi; \
	else \
		echo "No Go packages yet; skipping fmt-check."; \
	fi

vet:
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		go vet ./...; \
	else \
		echo "No Go packages yet; skipping vet."; \
	fi

lint: tools
	@"$(GOLANGCI_LINT)" config verify
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		"$(GOLANGCI_LINT)" run ./...; \
	else \
		echo "No Go packages yet; skipping lint."; \
	fi

vuln: tools
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		"$(GOVULNCHECK)" ./...; \
	else \
		echo "No Go packages yet; skipping vuln."; \
	fi

deadcode: tools
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		out="$$("$(DEADCODE)" -test ./...)"; \
		if [ -n "$$out" ]; then \
			echo "Unreachable functions detected:"; \
			echo "$$out"; \
			exit 1; \
		fi; \
	else \
		echo "No Go packages yet; skipping deadcode."; \
	fi

test:
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		go test -race ./...; \
	else \
		echo "No Go packages yet; skipping test."; \
	fi

coverage:
	@set -euo pipefail; \
	tmp="$$(mktemp -d)"; \
	trap 'rm -rf "$$tmp"' EXIT; \
	go test -race -run='^Test' -covermode=atomic -coverprofile="$$tmp/statements" ./...; \
	awk -v threshold="$$UNIT_COVERAGE_THRESHOLD" 'NR > 1 { \
		total += $$2; if ($$3 > 0) covered += $$2; else missing[$$1] = 1 \
	} END { \
		if (total && covered * 100 >= threshold * total) exit 0; \
		for (block in missing) print "Uncovered statement block: " block > "/dev/stderr"; \
		exit 1 \
	}' "$$tmp/statements"

fuzz-coverage:
	@set -euo pipefail; \
	tmp="$$(mktemp -d)"; \
	trap 'rm -rf "$$tmp"' EXIT; \
	module="$$(go list -m)"; \
	go test -run='^Fuzz' -coverprofile="$$tmp/statements" ./...; \
	printf '\nFuzz entry-point statement coverage\n'; \
	go tool cover -func="$$tmp/statements" | \
	awk -v module="$$module/" -v entries="$(FUZZ_ENTRY_POINTS)" -v threshold="$$FUZZ_COVERAGE_THRESHOLD" ' \
		BEGIN { n = split(entries, names); for (i = 1; i <= n; i++) expected[names[i]] = 1 } \
		index($$1, module) == 1 { \
			file = substr($$1, length(module) + 1); sub(/:[0-9]+:$$/, "", file); \
			entry = file ":" $$2; if (!(entry in expected)) next; \
			print; seen[entry] = 1; if ($$3 + 0 < threshold) failed = 1 \
		} END { \
			for (entry in expected) if (!(entry in seen)) { \
				print "Missing fuzz coverage entry point: " entry > "/dev/stderr"; failed = 1 \
			} \
			exit failed \
		}'

test-fuzz: fuzz-coverage
	@set -euo pipefail; \
	packages="$$(go list ./...)"; \
	tmp="$$(mktemp -d)"; \
	trap 'rm -rf "$$tmp"' EXIT; \
	count=0; \
	for pkg in $$packages; do \
		fuzzers="$$(go test -list '^Fuzz' "$$pkg" | awk '/^Fuzz/ { print }')"; \
		if [ -z "$$fuzzers" ]; then \
			go test -run='^$$' -coverprofile="$$tmp/statements" "$$pkg"; \
			awk -v pkg="$$pkg" 'NR > 1 && $$2 > 0 { \
				print "Add a Fuzz target for " pkg > "/dev/stderr"; exit 1 \
			}' "$$tmp/statements"; \
		fi; \
		for fuzz in $$fuzzers; do \
			echo "Fuzzing $$pkg :: $$fuzz ($(FUZZTIME))"; \
			go test -run='^$$' -fuzz="^$${fuzz}$$" -fuzztime="$(FUZZTIME)" "$$pkg"; \
			count=$$((count + 1)); \
		done; \
	done; \
	if [ "$$count" -eq 0 ]; then echo "No fuzz targets found" >&2; exit 1; fi; \
	echo "Ran $$count fuzz targets"

test-mutation: tools
	@"$(GREMLINS)" unleash --threshold-efficacy="$$MUTATION_EFFICACY_THRESHOLD" \
		--threshold-mcover="$$MUTATION_COVERAGE_THRESHOLD" \
		--fail-on=timed-out,errored --output-statuses=lctre

test-scripts:
	./scripts/guardrail-check_test.sh

tidy-check:
	@if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		go mod tidy -diff; \
	else \
		echo "No Go packages yet; skipping tidy-check."; \
	fi

guardrail-check:
	./scripts/guardrail-check.sh --base "$${GUARDRAIL_BASE:-origin/main}" --head "$${GUARDRAIL_HEAD:-HEAD}"

check: fmt-check vet lint vuln deadcode coverage test-scripts tidy-check
