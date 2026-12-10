#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TOOLS_DIR="${ROOT_DIR}/.tools"
VERSION_FILE="${TOOLS_DIR}/.versions"

GOLANGCI_LINT_VERSION="2.16.0"
GOVULNCHECK_VERSION="v1.10.0"
DEADCODE_VERSION="v0.54.0"
GREMLINS_VERSION="v0.8.0"

EXPECTED_VERSIONS="golangci-lint=${GOLANGCI_LINT_VERSION}
govulncheck=${GOVULNCHECK_VERSION}
deadcode=${DEADCODE_VERSION}
gremlins=${GREMLINS_VERSION}"

mkdir -p "${TOOLS_DIR}"

if [[ -f "${VERSION_FILE}" ]] \
  && [[ "$(cat "${VERSION_FILE}")" == "${EXPECTED_VERSIONS}" ]] \
  && [[ -x "${TOOLS_DIR}/golangci-lint" ]] \
  && [[ -x "${TOOLS_DIR}/govulncheck" ]] \
  && [[ -x "${TOOLS_DIR}/deadcode" ]] \
  && [[ -x "${TOOLS_DIR}/gremlins" ]]; then
  echo "Pinned tools already installed in ${TOOLS_DIR}."
  exit 0
fi

detect_platform() {
  local os arch
  case "$(uname -s)" in
    Darwin) os="darwin" ;;
    Linux)  os="linux" ;;
    *)
      echo "Unsupported OS: $(uname -s)" >&2
      exit 1
      ;;
  esac

  case "$(uname -m)" in
    x86_64|amd64)  arch="amd64" ;;
    arm64|aarch64) arch="arm64" ;;
    *)
      echo "Unsupported architecture: $(uname -m)" >&2
      exit 1
      ;;
  esac

  echo "${os}-${arch}"
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "Neither sha256sum nor shasum is available" >&2
    exit 1
  fi
}

install_golangci_lint() {
  local platform archive expected_sha url tmpdir actual_sha
  platform="$(detect_platform)"
  archive="golangci-lint-${GOLANGCI_LINT_VERSION}-${platform}.tar.gz"

  case "${platform}" in
    darwin-amd64) expected_sha="7710ab59de86192b35ec8426689c2f872a76ee4bd9bb32d1b5250a46bcdbe073" ;;
    darwin-arm64) expected_sha="8f3104e0d219eab74e020263cc3b7a19f5b8868bbf4778ccce2eaaa86bfe5bcf" ;;
    linux-amd64)  expected_sha="9bb2f6f4a1d527a30f4dbf185efcb6435e86578f3bef62eb0a476467ca15e758" ;;
    linux-arm64)  expected_sha="528fd13315d32c624407cbd1f8e0193cbb469c3911ff5c998fbc5a40091e1066" ;;
    *)
      echo "No pinned checksum for platform: ${platform}" >&2
      exit 1
      ;;
  esac

  url="https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_LINT_VERSION}/${archive}"
  tmpdir="$(mktemp -d)"
  trap 'rm -rf "${tmpdir}"' RETURN

  echo "Downloading golangci-lint v${GOLANGCI_LINT_VERSION} (${platform})..."
  curl -fsSL "${url}" -o "${tmpdir}/${archive}"

  actual_sha="$(sha256_file "${tmpdir}/${archive}")"
  if [[ "${actual_sha}" != "${expected_sha}" ]]; then
    echo "SHA-256 mismatch for ${archive}!" >&2
    echo "  expected: ${expected_sha}" >&2
    echo "  actual:   ${actual_sha}" >&2
    exit 1
  fi

  tar -xzf "${tmpdir}/${archive}" -C "${tmpdir}"
  install -m 0755 "${tmpdir}/golangci-lint-${GOLANGCI_LINT_VERSION}-${platform}/golangci-lint" "${TOOLS_DIR}/golangci-lint"
}

install_golangci_lint

echo "Installing govulncheck ${GOVULNCHECK_VERSION}..."
GOBIN="${TOOLS_DIR}" go install "golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}"

echo "Installing deadcode ${DEADCODE_VERSION}..."
GOBIN="${TOOLS_DIR}" go install "golang.org/x/tools/cmd/deadcode@${DEADCODE_VERSION}"

echo "Installing gremlins ${GREMLINS_VERSION}..."
GOBIN="${TOOLS_DIR}" go install "github.com/go-gremlins/gremlins/cmd/gremlins@${GREMLINS_VERSION}"

printf '%s\n' "${EXPECTED_VERSIONS}" > "${VERSION_FILE}"
echo "Installed pinned tools into ${TOOLS_DIR}."
