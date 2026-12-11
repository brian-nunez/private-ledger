package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLIAnalyticsFormats(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	runCLIExpectJSONOK(t, "import", "import", "--format", "json", "--vault", vault,
		goldenFixturePath(t, "statement.json"))

	for _, tc := range []struct {
		kind  string
		flag  string
		value string
		field string
	}{
		{"overview", "--months", "6", "NetWorthHistory"},
		{"cashflow", "--months", "6", "ContributionCapProgress"},
		{"income", "--year", "2026", "EstFullYear"},
		{"projections", "--years", "2", "EndYear"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()

			args := []string{"analytics", tc.kind, "--vault", vault, tc.flag, tc.value}

			out := runCLIExpectJSONOK(
				t,
				"analytics",
				"analytics",
				tc.kind,
				"--vault",
				vault,
				tc.flag,
				tc.value,
				"--format",
				"json",
			)
			if !strings.Contains(out, tc.field) {
				t.Fatalf("missing %s in %s", tc.field, out)
			}

			code, stdout, stderr := runCLI(t, args...)
			if code != exitOK || stdout == "" || stderr != "" {
				t.Fatalf("table result: code=%d stdout=%q stderr=%q", code, stdout, stderr)
			}
		})
	}
}

func TestCLIAnalyticsRejectsBadArgumentsAndErrors(t *testing.T) {
	t.Parallel()

	vault := filepath.Join(t.TempDir(), "vault.db")
	requireCLIUsage(t, "analytics")
	requireCLIUsage(t, "analytics", "unknown")
	requireCLIUsage(t, "analytics", "overview")
	requireCLIUsage(t, "analytics", "overview", "--vault", vault, "--year", "2026")
	requireCLIUsage(t, "analytics", "income", "--vault", vault, "--year", "bad")

	blocked := filepath.Join(t.TempDir(), "blocked")
	writeCLIWorkflowFile(t, blocked, "file")

	code, _, _ := runCLI(t, "analytics", "overview", "--vault", filepath.Join(blocked, "vault.db"))
	if code != exitError {
		t.Fatalf("vault open error code=%d", code)
	}

	code, _, _ = runCLI(t, "analytics", "projections", "--vault", vault, "--years", "0")
	if code != exitVerification {
		t.Fatalf("invalid projection code=%d", code)
	}

	var stderr bytes.Buffer

	code = run(
		t.Context(),
		[]string{"analytics", "income", "--vault", vault},
		&nthFailWriter{failOn: 1},
		&stderr,
	)
	if code != exitError || !strings.Contains(stderr.String(), "write analytics summary") {
		t.Fatalf("summary write error code=%d stderr=%q", code, stderr.String())
	}
}
