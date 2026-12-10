#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
CHECK_SCRIPT="${SCRIPT_DIR}/guardrail-check.sh"

TMP_ROOT="$(mktemp -d)"
trap 'rm -rf "${TMP_ROOT}"' EXIT

PASS_COUNT=0

init_repo() {
  local dir="$1"
  mkdir -p "${dir}/internal/domain" "${dir}/.github/workflows"
  git -C "${dir}" init -q -b main
  git -C "${dir}" config user.name "Test User"
  git -C "${dir}" config user.email "test@example.com"

  cat <<'EOF' > "${dir}/.golangci.yml"
version: "2"
EOF
  cat <<'EOF' > "${dir}/internal/domain/money.go"
package domain

type Money int64
EOF
  cat <<'EOF' > "${dir}/internal/domain/boundary_test.go"
package domain_test

import "testing"

func TestBoundaries(t *testing.T) {}
EOF
  cat <<'EOF' > "${dir}/.github/workflows/ci.yml"
name: CI
EOF

  git -C "${dir}" add .
  git -C "${dir}" commit -q -m "initial commit"
}

run_expect() {
  local name="$1"
  local repo="$2"
  local expected_exit="$3"
  local approved="${4:-false}"
  local actual_exit=0
  local output=""

  set +e
  output="$(cd "${repo}" && GUARDRAIL_APPROVED="${approved}" "${CHECK_SCRIPT}" --base main --head HEAD 2>&1)"
  actual_exit=$?
  set -e

  if [[ "${actual_exit}" -ne "${expected_exit}" ]]; then
    echo "FAIL [${name}]: expected exit ${expected_exit}, got ${actual_exit}" >&2
    echo "${output}" >&2
    exit 1
  fi

  PASS_COUNT=$((PASS_COUNT + 1))
  echo "PASS [${name}]"
}

# 1. Normal code change passes (exit 0).
repo1="${TMP_ROOT}/repo1"
init_repo "${repo1}"
git -C "${repo1}" checkout -q -b feat/normal
cat <<'EOF' > "${repo1}/internal/domain/money.go"
package domain

type Money int64

func (m Money) IsZero() bool { return m == 0 }
EOF
git -C "${repo1}" commit -qam "normal change"
run_expect "1. normal code change passes" "${repo1}" 0

# 2. Editing .golangci.yml trips the alarm (exit 1).
repo2="${TMP_ROOT}/repo2"
init_repo "${repo2}"
git -C "${repo2}" checkout -q -b feat/lint-edit
echo "# edited" >> "${repo2}/.golangci.yml"
git -C "${repo2}" commit -qam "edit golangci"
run_expect "2. editing .golangci.yml trips alarm" "${repo2}" 1

# 3. Editing boundary_test.go trips the alarm (exit 1).
repo3="${TMP_ROOT}/repo3"
init_repo "${repo3}"
git -C "${repo3}" checkout -q -b feat/boundary-edit
echo "// edited" >> "${repo3}/internal/domain/boundary_test.go"
git -C "${repo3}" commit -qam "edit boundary test"
run_expect "3. editing boundary_test.go trips alarm" "${repo3}" 1

# 4. Editing .github/workflows/ci.yml trips the alarm (exit 1).
repo4="${TMP_ROOT}/repo4"
init_repo "${repo4}"
git -C "${repo4}" checkout -q -b feat/ci-edit
echo "# edited" >> "${repo4}/.github/workflows/ci.yml"
git -C "${repo4}" commit -qam "edit ci workflow"
run_expect "4. editing .github/workflows/ci.yml trips alarm" "${repo4}" 1

# 5. Adding //nolint:... trips the alarm (exit 1).
repo5="${TMP_ROOT}/repo5"
init_repo "${repo5}"
git -C "${repo5}" checkout -q -b feat/nolint
cat <<'EOF' > "${repo5}/internal/domain/money.go"
package domain

//nolint:revive // test bypass
type Money int64
EOF
git -C "${repo5}" commit -qam "add nolint"
run_expect "5. adding //nolint trips alarm" "${repo5}" 1

# 6. Adding t.Skip(...) trips the alarm (exit 1).
repo6="${TMP_ROOT}/repo6"
init_repo "${repo6}"
git -C "${repo6}" checkout -q -b feat/tskip
cat <<'EOF' > "${repo6}/internal/domain/money_test.go"
package domain_test

import "testing"

func TestMoney(t *testing.T) {
	t.Skip("temporarily disabled")
}
EOF
git -C "${repo6}" add internal/domain/money_test.go
git -C "${repo6}" commit -qm "add t.Skip"
run_expect "6. adding t.Skip trips alarm" "${repo6}" 1

# 7. Setting GUARDRAIL_APPROVED=true clears the alarm (exit 0).
run_expect "7. GUARDRAIL_APPROVED=true clears alarm" "${repo2}" 0 true

echo "All ${PASS_COUNT} guardrail self-tests passed."
