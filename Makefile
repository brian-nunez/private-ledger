SHELL := /usr/bin/env bash
.SHELLFLAGS := -euo pipefail -c

TOOLS_DIR := $(CURDIR)/.tools
GOLANGCI_LINT := $(TOOLS_DIR)/golangci-lint
GOVULNCHECK := $(TOOLS_DIR)/govulncheck
DEADCODE := $(TOOLS_DIR)/deadcode
GREMLINS := $(TOOLS_DIR)/gremlins
FUZZTIME ?= 5s
COVERAGE_MIN ?= 80
MUTATION_PKGS := ./internal/domain ./internal/schema ./internal/verify ./internal/ingest/adaptors/jsonv1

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
	if [ -n "$$(go list ./... 2>/dev/null)" ]; then \
		tmp="$$(mktemp)"; \
		trap 'rm -f "$$tmp"' EXIT; \
		go test -race -coverprofile="$$tmp" ./...; \
		go tool cover -func="$$tmp" | tail -n 1; \
		total="$$(go tool cover -func="$$tmp" | awk '/^total:/ {gsub(/%/, "", $$3); print $$3}')"; \
		echo "Total statement coverage: $${total}% (minimum: $(COVERAGE_MIN)%)"; \
		awk -v t="$$total" -v m="$(COVERAGE_MIN)" 'BEGIN { exit (t + 0 < m + 0) ? 1 : 0 }'; \
	else \
		echo "No Go packages yet; skipping coverage."; \
	fi

test-fuzz:
	@set -euo pipefail; \
	for pkg in $$(go list ./...); do \
		fuzzers="$$(go test -list '^Fuzz' "$$pkg" | grep '^Fuzz' || true)"; \
		for fuzz in $$fuzzers; do \
			echo "Fuzzing $$pkg :: $$fuzz ($(FUZZTIME))"; \
			go test -run='^$$' -fuzz="^$${fuzz}$$" -fuzztime="$(FUZZTIME)" "$$pkg"; \
		done; \
	done

test-mutation: tools
	@set -euo pipefail; \
	for pkg in $(MUTATION_PKGS); do \
		echo "Mutation testing $$pkg"; \
		"$(GREMLINS)" unleash --threshold-efficacy=100 --threshold-mcover=100 "$$pkg"; \
	done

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
