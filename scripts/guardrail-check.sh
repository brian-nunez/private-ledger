#!/usr/bin/env bash
set -euo pipefail

BASE_REF=""
HEAD_REF="HEAD"
MARKDOWN=false

usage() {
  cat <<'EOF' >&2
Usage: guardrail-check.sh --base <ref> [--head <ref>] [--markdown]

Audits git changes between <base> and <head> for:
  1. Modifications to protected guardrail paths
  2. Newly added //nolint directives in non-generated .go files
  3. Newly added t.Skip / t.Skipf / t.SkipNow calls in *_test.go files

Exits 0 if clean or GUARDRAIL_APPROVED=true; exits 1 otherwise.
EOF
  exit 2
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --base)
      [[ $# -ge 2 ]] || usage
      BASE_REF="$2"
      shift 2
      ;;
    --head)
      [[ $# -ge 2 ]] || usage
      HEAD_REF="$2"
      shift 2
      ;;
    --markdown)
      MARKDOWN=true
      shift
      ;;
    -h|--help)
      usage
      ;;
    *)
      echo "Unknown argument: $1" >&2
      usage
      ;;
  esac
done

if [[ -z "${BASE_REF}" ]]; then
  if git rev-parse --verify origin/main >/dev/null 2>&1; then
    BASE_REF="origin/main"
  elif git rev-parse --verify main >/dev/null 2>&1; then
    BASE_REF="main"
  else
    BASE_REF="HEAD~1"
  fi
fi

DIFF_RANGE="${BASE_REF}...${HEAD_REF}"
if ! git merge-base "${BASE_REF}" "${HEAD_REF}" >/dev/null 2>&1; then
  DIFF_RANGE="${BASE_REF}..${HEAD_REF}"
fi

is_protected_path() {
  local path="$1"
  case "${path}" in
    .golangci.yml|Makefile|AGENTS.md|scripts/*|.github/*|internal/domain/boundary_test.go|*/boundary_test.go|boundary_test.go)
      return 0
      ;;
    *)
      return 1
      ;;
  esac
}

is_generated_go() {
  local path="$1"
  case "${path}" in
    *_templ.go|*.pb.go)
      return 0
      ;;
    *)
      return 1
      ;;
  esac
}

PROTECTED_HITS=()
NOLINT_HITS=()
SKIP_HITS=()

while IFS= read -r file; do
  [[ -n "${file}" ]] || continue
  if is_protected_path "${file}"; then
    PROTECTED_HITS+=("${file}")
  fi
done < <(git diff --name-only "${DIFF_RANGE}")

scan_added_lines() {
  local current_file=""
  while IFS= read -r line; do
    case "${line}" in
      "+++ b/"*)
        current_file="${line#+++ b/}"
        ;;
      "+++ /dev/null")
        current_file=""
        ;;
      "+"*)
        [[ "${line}" == "+++"* ]] && continue
        [[ -n "${current_file}" ]] || continue
        local content="${line#+}"

        if [[ "${current_file}" == *.go ]] && ! is_generated_go "${current_file}"; then
          if [[ "${content}" =~ //[[:space:]]*nolint ]]; then
            NOLINT_HITS+=("${current_file}: ${content}")
          fi
        fi

        if [[ "${current_file}" == *_test.go ]]; then
          if [[ "${content}" =~ (^|[^[:alnum:]_])t\.Skip(f|Now)?\( ]]; then
            SKIP_HITS+=("${current_file}: ${content}")
          fi
        fi
        ;;
    esac
  done < <(git diff --unified=0 --no-color "${DIFF_RANGE}")
}

scan_added_lines

TOTAL_HITS=$(( ${#PROTECTED_HITS[@]} + ${#NOLINT_HITS[@]} + ${#SKIP_HITS[@]} ))

if [[ "${TOTAL_HITS}" -eq 0 ]]; then
  if [[ "${MARKDOWN}" == false ]]; then
    echo "Guardrail audit clean (${BASE_REF} -> ${HEAD_REF})."
  fi
  exit 0
fi

print_report() {
  if [[ "${MARKDOWN}" == true ]]; then
    echo "<!-- guardrail-alarm -->"
    echo "## Guardrail Audit Alarm"
    echo ""
    echo "Deterministic enforcement files or lint/test bypasses were modified in \`${BASE_REF}...${HEAD_REF}\`."
    echo ""
    if [[ ${#PROTECTED_HITS[@]} -gt 0 ]]; then
      echo "### Protected guardrail paths changed"
      for item in "${PROTECTED_HITS[@]}"; do
        echo "- \`${item}\`"
      done
      echo ""
    fi
    if [[ ${#NOLINT_HITS[@]} -gt 0 ]]; then
      echo "### Added \`//nolint\` directives"
      for item in "${NOLINT_HITS[@]}"; do
        echo "- \`${item}\`"
      done
      echo ""
    fi
    if [[ ${#SKIP_HITS[@]} -gt 0 ]]; then
      echo "### Added \`t.Skip*\` calls"
      for item in "${SKIP_HITS[@]}"; do
        echo "- \`${item}\`"
      done
      echo ""
    fi
    echo "### Reviewer Checklist"
    echo "1. **Why** is this deterministic rule, linter, boundary, workflow, or bypass changing?"
    echo "2. Does it **tighten** or **loosen** enforcement?"
    echo "3. If it loosens anything, is it scoped to the **exact file or folder** that justified it (never project-wide)?"
    echo "4. Apply the \`guardrail-approved\` label (or set \`GUARDRAIL_APPROVED=true\` locally) once reviewed and approved."
  else
    echo "GUARDRAIL AUDIT ALARM (${BASE_REF}...${HEAD_REF})"
    echo "================================================================"
    if [[ ${#PROTECTED_HITS[@]} -gt 0 ]]; then
      echo "Protected guardrail paths changed:"
      for item in "${PROTECTED_HITS[@]}"; do
        echo "  - ${item}"
      done
    fi
    if [[ ${#NOLINT_HITS[@]} -gt 0 ]]; then
      echo "Added //nolint directives:"
      for item in "${NOLINT_HITS[@]}"; do
        echo "  - ${item}"
      done
    fi
    if [[ ${#SKIP_HITS[@]} -gt 0 ]]; then
      echo "Added t.Skip* calls:"
      for item in "${SKIP_HITS[@]}"; do
        echo "  - ${item}"
      done
    fi
    echo ""
    echo "Reviewer Checklist:"
    echo "  1. Why is this deterministic rule, linter, boundary, workflow, or bypass changing?"
    echo "  2. Does it tighten or loosen enforcement?"
    echo "  3. If it loosens anything, is it scoped to the exact file or folder that justified it?"
    echo "  4. Apply the guardrail-approved label (or set GUARDRAIL_APPROVED=true locally) once approved."
  fi
}

print_report

if [[ "${GUARDRAIL_APPROVED:-false}" == "true" ]]; then
  exit 0
fi

exit 1
