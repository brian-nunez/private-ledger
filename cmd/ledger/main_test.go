package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMainDispatchesProcessInvocation(t *testing.T) {
	t.Parallel()

	original := process

	t.Cleanup(func() { process = original })

	for _, tc := range []struct {
		arg      string
		wantCode int
	}{
		{arg: "--help", wantCode: exitOK},
		{arg: "unknown-command", wantCode: exitUsage},
	} {
		var stdout, stderr bytes.Buffer

		var exits []int

		process = invocation{
			args:   []string{tc.arg},
			stdout: &stdout,
			stderr: &stderr,
			exit:   func(code int) { exits = append(exits, code) },
		}

		main()

		if !slices.Equal(exits, []int{tc.wantCode}) {
			t.Fatalf("%s exited with %v, want [%d]", tc.arg, exits, tc.wantCode)
		}

		if tc.wantCode == 0 &&
			(!strings.HasPrefix(stdout.String(), "usage: ledger") || stderr.Len() != 0) {
			t.Errorf("help wrote stdout=%q stderr=%q", stdout.String(), stderr.String())
		}

		if tc.wantCode == exitUsage &&
			(!strings.Contains(stderr.String(), "unknown command") || stdout.Len() != 0) {
			t.Errorf("unknown command wrote stdout=%q stderr=%q", stdout.String(), stderr.String())
		}
	}
}

func goldenFixturePath(t *testing.T, name string) string {
	t.Helper()

	return filepath.Join(
		"..",
		"..",
		"internal",
		"ingest",
		"adaptors",
		"jsonv1",
		"testdata",
		"v1",
		name,
	)
}

func runCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()

	var stdout, stderr bytes.Buffer

	code := run(t.Context(), args, &stdout, &stderr)

	return code, stdout.String(), stderr.String()
}

func TestCLIUsageAndArgErrors(t *testing.T) {
	t.Parallel()

	code, stdout, stderr := runCLI(t, "--help")
	if code != exitOK {
		t.Fatalf("expected exit 0 for --help, got %d (stderr=%q)", code, stderr)
	}

	if !strings.Contains(stdout, "usage: ledger") {
		t.Fatalf("expected usage text, got %q", stdout)
	}

	code, _, stderr = runCLI(t)
	if code != exitUsage || !strings.Contains(stderr, "usage: ledger") {
		t.Fatalf("expected exit 2 with usage on empty args, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, "unknown-cmd")
	if code != exitUsage || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("expected unknown command error, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, "verify", "--vault", filepath.Join(t.TempDir(), "v.db"))
	if code != exitUsage || !strings.Contains(stderr, "missing required argument") {
		t.Fatalf("expected missing file argument error, got code=%d stderr=%q", code, stderr)
	}

	code, _, stderr = runCLI(t, "batches", "--bogus=1")
	if code != exitUsage || !strings.Contains(stderr, "unknown flag") {
		t.Fatalf("expected unknown flag error, got code=%d stderr=%q", code, stderr)
	}
}

func TestCLIVerifyRejectsInvalidStatement(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	vaultPath := filepath.Join(tmpDir, "vault.db")
	badFile := filepath.Join(tmpDir, "bad_statement.json")

	raw, err := os.ReadFile(goldenFixturePath(t, "statement.json"))
	if err != nil {
		t.Fatalf("read golden fixture: %v", err)
	}

	corrupted := strings.Replace(string(raw), `"15594.33"`, `"99999.99"`, 1)
	if err = os.WriteFile(badFile, []byte(corrupted), 0o600); err != nil {
		t.Fatalf("write bad fixture: %v", err)
	}

	code, stdout, stderr := runCLI(t, "verify", "--vault", vaultPath, badFile)
	if code != exitVerification {
		t.Fatalf("expected exit 3 on mismatched closing balance, got %d (stdout=%q)", code, stdout)
	}

	if !strings.Contains(stdout, "ERROR [balance_mismatch]") {
		t.Fatalf("expected balance_mismatch in stdout, got %q", stdout)
	}

	if !strings.Contains(stderr, "verification failed") {
		t.Fatalf("expected verification failed in stderr, got %q", stderr)
	}
}

func TestCLIEndToEndWorkflow(t *testing.T) {
	t.Parallel()

	vaultPath := filepath.Join(t.TempDir(), "vault.db")
	stmtPath := goldenFixturePath(t, "statement.json")

	batchID := verifyAndImportCLI(t, vaultPath, stmtPath)
	txID := listBatchesAndTransactionsCLI(t, vaultPath, batchID)
	editAndRollbackCLI(t, vaultPath, batchID, txID)
}

func verifyAndImportCLI(t *testing.T, vaultPath, stmtPath string) string {
	t.Helper()

	code, stdout, stderr := runCLI(t, "verify", "--vault", vaultPath, stmtPath)
	if code != exitOK {
		t.Fatalf("verify failed: code=%d stderr=%q", code, stderr)
	}

	if !strings.Contains(stdout, "errors=0") || !strings.Contains(stdout, "to_add=2") {
		t.Fatalf("unexpected verify output: %q", stdout)
	}

	code, stdout, stderr = runCLI(t, "import", "--vault="+vaultPath, stmtPath)
	if code != exitOK {
		t.Fatalf("import failed: code=%d stderr=%q", code, stderr)
	}

	if !strings.Contains(stdout, "state=committed applied=2") {
		t.Fatalf("unexpected import output: %q", stdout)
	}

	batchID := extractKV(t, stdout, "batch=")

	code, stdout, stderr = runCLI(t, "import", "--vault", vaultPath, stmtPath)
	if code != exitConflict {
		t.Fatalf("expected duplicate import to exit 4, got %d (stdout=%q)", code, stdout)
	}

	if !strings.Contains(stdout, "ERROR [duplicate_artifact]") {
		t.Fatalf("expected duplicate_artifact error in stdout, got %q", stdout)
	}

	if !strings.Contains(stderr, "duplicate artifact") {
		t.Fatalf("expected duplicate artifact in stderr, got %q", stderr)
	}

	return batchID
}

func listBatchesAndTransactionsCLI(t *testing.T, vaultPath, batchID string) string {
	t.Helper()

	code, stdout, stderr := runCLI(t, "batches", "--vault", vaultPath)
	if code != exitOK {
		t.Fatalf("batches failed: code=%d stderr=%q", code, stderr)
	}

	if !strings.Contains(stdout, batchID) || !strings.Contains(stdout, "committed") {
		t.Fatalf("expected committed batch %s in batches output, got %q", batchID, stdout)
	}

	code, stdout, stderr = runCLI(t, "transactions", "--vault", vaultPath)
	if code != exitOK {
		t.Fatalf("transactions failed: code=%d stderr=%q", code, stderr)
	}

	if !strings.Contains(stdout, "WHOLE FOODS MKT #10421") {
		t.Fatalf("expected Whole Foods transaction in output, got %q", stdout)
	}

	return firstTableRowID(t, stdout)
}

func editAndRollbackCLI(t *testing.T, vaultPath, batchID, txID string) {
	t.Helper()

	code, stdout, stderr := runCLI(
		t,
		"edit",
		"--vault", vaultPath,
		"--tx", txID,
		"--field", "display_description",
		"--value", "Whole Foods Groceries",
		"--reason", "cli edit test",
	)
	if code != exitOK || !strings.Contains(stdout, "Whole Foods Groceries") {
		t.Fatalf("edit failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	code, stdout, stderr = runCLI(t, "transactions", "--vault", vaultPath)
	if code != exitOK || !strings.Contains(stdout, "display_description") {
		t.Fatalf(
			"expected override in transactions: code=%d stdout=%q stderr=%q",
			code,
			stdout,
			stderr,
		)
	}

	code, _, stderr = runCLI(t, "rollback", "--vault", vaultPath, "--batch", batchID)
	if code != exitConflict || !strings.Contains(stderr, "manual override conflict") {
		t.Fatalf("expected manual override conflict: code=%d stderr=%q", code, stderr)
	}

	code, stdout, stderr = runCLI(
		t,
		"rollback",
		"--vault", vaultPath,
		"--batch", batchID,
		"--force",
	)
	if code != exitOK || !strings.Contains(stdout, "state=rolled_back") {
		t.Fatalf("forced rollback failed: code=%d stdout=%q stderr=%q", code, stdout, stderr)
	}

	code, stdout, stderr = runCLI(t, "transactions", "--vault", vaultPath)
	if code != exitOK {
		t.Fatalf("transactions after rollback failed: code=%d stderr=%q", code, stderr)
	}

	if lines := nonEmptyLines(stdout); len(lines) != 1 {
		t.Fatalf("expected only header row after rollback, got %d lines: %q", len(lines), stdout)
	}
}

func TestParseCommandArgsEndOfFlagsDelimiter(t *testing.T) {
	t.Parallel()

	parsed, err := parseCommandArgs(
		[]string{"--vault", "/tmp/v.db", "--", "--not-a-flag", "file.json"},
		map[string]bool{"vault": true},
		nil,
	)
	if err != nil {
		t.Fatalf("parseCommandArgs: %v", err)
	}

	if got := parsed.optionalValue("vault"); got != "/tmp/v.db" {
		t.Fatalf("vault = %q, want /tmp/v.db", got)
	}

	wantPos := []string{"--not-a-flag", "file.json"}
	if !slices.Equal(parsed.pos, wantPos) {
		t.Fatalf("pos = %v, want %v", parsed.pos, wantPos)
	}
}

func extractKV(t *testing.T, output, prefix string) string {
	t.Helper()

	for field := range strings.FieldsSeq(output) {
		if val, ok := strings.CutPrefix(field, prefix); ok && val != "" {
			return val
		}
	}

	t.Fatalf("prefix %q not found in output %q", prefix, output)

	return ""
}

func firstTableRowID(t *testing.T, table string) string {
	t.Helper()

	lines := nonEmptyLines(table)
	if len(lines) < 2 {
		t.Fatalf("expected at least 2 lines in table, got %q", table)
	}

	fields := strings.Fields(lines[1])
	if len(fields) == 0 {
		t.Fatalf("empty data row in table: %q", lines[1])
	}

	return fields[0]
}

func nonEmptyLines(s string) []string {
	var out []string

	for line := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		if strings.TrimSpace(line) != "" {
			out = append(out, line)
		}
	}

	return out
}
