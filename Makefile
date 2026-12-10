SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c

TOOLS_DIR := $(CURDIR)/.tools
GOLANGCI_LINT := $(TOOLS_DIR)/golangci-lint
GOVULNCHECK := $(TOOLS_DIR)/govulncheck
DEADCODE := $(TOOLS_DIR)/deadcode
GREMLINS := $(TOOLS_DIR)/gremlins
FUZZTIME ?= 5s

.PHONY: tools fmt fmt-check vet lint vuln deadcode test coverage test-fuzz test-mutation test-scripts tidy-check guardrail-check check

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
	go test -race -covermode=atomic -coverprofile="$$tmp/statements" ./...; \
	go build -race -cover -covermode=atomic -coverpkg=./cmd/ledger -o "$$tmp/ledger" ./cmd/ledger; \
	GOCOVERDIR="$$tmp" "$$tmp/ledger" --help > "$$tmp/help"; \
	grep -Fx 'usage: ledger <command> [flags] [args]' "$$tmp/help" > /dev/null; \
	go tool covdata textfmt -i="$$tmp" -o="$$tmp/cli"; \
	tail -n +2 "$$tmp/cli" >> "$$tmp/statements"; \
	go tool cover -func="$$tmp/statements" | tail -n 1; \
	awk 'NR > 1 { hits[$$1] += $$3 } END { \
		for (block in hits) if (hits[block] == 0) { print "Uncovered statement block: " block; missing++ } \
		if (missing || !length(hits)) exit 1; \
		print "100% statement coverage (race-enabled tests and CLI startup)" \
	}' "$$tmp/statements"

test-fuzz:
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
	@"$(GREMLINS)" unleash --threshold-efficacy=100 --threshold-mcover=100 \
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
