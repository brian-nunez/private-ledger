package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

type nthFailWriter struct {
	failOn int
	writes int
	buf    bytes.Buffer
}

func (w *nthFailWriter) Write(p []byte) (int, error) {
	w.writes++
	if w.writes == w.failOn {
		return 0, errors.New("write failed")
	}

	return w.buf.Write(p)
}

func TestParseArgsBoolAndErrors(t *testing.T) {
	t.Parallel()

	boolCases := []struct {
		arg  string
		want bool
	}{
		{arg: "--force", want: true},
		{arg: "--force=true", want: true},
		{arg: "--force=1", want: true},
		{arg: "--force=false", want: false},
		{arg: "--force=0", want: false},
	}

	for _, tc := range boolCases {
		parsed, err := parseCommandArgs([]string{tc.arg}, nil, map[string]bool{"force": true})
		if err != nil {
			t.Fatalf("parseCommandArgs(%q): %v", tc.arg, err)
		}

		if got := parsed.flagBool("force"); got != tc.want {
			t.Fatalf("flagBool(%q) = %v, want %v", tc.arg, got, tc.want)
		}
	}

	if _, err := parseCommandArgs(
		[]string{"--force=maybe"},
		nil,
		map[string]bool{"force": true},
	); !errors.Is(err, errUnknownFlag) {
		t.Fatalf("invalid bool value err = %v, want errUnknownFlag", err)
	}

	if _, err := parseCommandArgs(
		[]string{"--vault"},
		map[string]bool{"vault": true},
		nil,
	); !errors.Is(err, errMissingValue) {
		t.Fatalf("missing flag value err = %v, want errMissingValue", err)
	}
}

func TestHelpAndUsageWriterErrors(t *testing.T) {
	t.Parallel()

	for _, helpArg := range []string{"help", "-h", "--help"} {
		code, stdout, stderr := runCLI(t, helpArg)
		if code != exitOK || !strings.Contains(stdout, "usage: ledger") || stderr != "" {
			t.Fatalf("help %q = (%d, %q, %q)", helpArg, code, stdout, stderr)
		}
	}

	var emptyOut, emptyErr bytes.Buffer
	if code := run(t.Context(), nil, &emptyOut, &emptyErr); code != exitUsage ||
		strings.Contains(emptyErr.String(), "error:") {
		t.Fatalf("empty args = (%d, %q)", code, emptyErr.String())
	}

	failOut := &nthFailWriter{failOn: 1}

	var errBuf bytes.Buffer
	if code := run(t.Context(), []string{"help"}, failOut, &errBuf); code != exitError ||
		!strings.Contains(errBuf.String(), "write usage") {
		t.Fatalf("help write fail = (%d, %q)", code, errBuf.String())
	}

	failErr := &nthFailWriter{failOn: 1}
	if code := run(t.Context(), nil, &emptyOut, failErr); code != exitUsage ||
		!strings.Contains(failErr.buf.String(), "write usage") {
		t.Fatalf("empty args stderr fail = (%d, %q)", code, failErr.buf.String())
	}
}

func TestCommandValidationAndOpenErrors(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	vaultPath := filepath.Join(tmpDir, "vault.db")
	missingFile := filepath.Join(tmpDir, "missing.json")
	stmtPath := goldenFixturePath(t, "statement.json")

	badJSON := filepath.Join(tmpDir, "bad.json")
	if err := os.WriteFile(badJSON, []byte("not-json"), 0o600); err != nil {
		t.Fatalf("write bad json: %v", err)
	}

	cases := []struct {
		name        string
		args        []string
		wantContain string
	}{
		{
			name:        "verify unknown flag",
			args:        []string{"verify", "--bad"},
			wantContain: "unknown flag",
		},
		{
			name:        "verify missing vault",
			args:        []string{"verify", stmtPath},
			wantContain: "missing required flag",
		},
		{
			name:        "verify extra pos",
			args:        []string{"verify", "--vault", vaultPath, stmtPath, "extra"},
			wantContain: "unexpected positional",
		},
		{
			name:        "verify missing file",
			args:        []string{"verify", "--vault", vaultPath, missingFile},
			wantContain: "read input file",
		},
		{
			name:        "verify bad vault",
			args:        []string{"verify", "--vault", tmpDir, stmtPath},
			wantContain: "open vault",
		},
		{
			name:        "verify bad json",
			args:        []string{"verify", "--vault", vaultPath, badJSON},
			wantContain: "verify command",
		},
		{
			name:        "import unknown flag",
			args:        []string{"import", "--bad"},
			wantContain: "unknown flag",
		},
		{
			name:        "import missing file arg",
			args:        []string{"import", "--vault", vaultPath},
			wantContain: "missing required argument",
		},
		{
			name:        "import missing file",
			args:        []string{"import", "--vault", vaultPath, missingFile},
			wantContain: "read input file",
		},
		{
			name:        "import bad vault",
			args:        []string{"import", "--vault", tmpDir, stmtPath},
			wantContain: "open vault",
		},
		{
			name:        "batches missing vault",
			args:        []string{"batches"},
			wantContain: "missing required flag",
		},
		{
			name:        "batches extra pos",
			args:        []string{"batches", "--vault", vaultPath, "extra"},
			wantContain: "unexpected positional",
		},
		{
			name:        "batches bad vault",
			args:        []string{"batches", "--vault", tmpDir},
			wantContain: "open vault",
		},
		{
			name:        "transactions unknown flag",
			args:        []string{"transactions", "--bad"},
			wantContain: "unknown flag",
		},
		{
			name:        "transactions missing vault",
			args:        []string{"transactions"},
			wantContain: "missing required flag",
		},
		{
			name:        "transactions bad vault",
			args:        []string{"transactions", "--vault", tmpDir},
			wantContain: "open vault",
		},
		{name: "edit unknown flag", args: []string{"edit", "--bad"}, wantContain: "unknown flag"},
		{
			name:        "edit extra pos",
			args:        []string{"edit", "--vault", vaultPath, "extra"},
			wantContain: "unexpected positional",
		},
		{name: "edit missing vault", args: []string{"edit"}, wantContain: "--vault"},
		{
			name:        "edit missing tx",
			args:        []string{"edit", "--vault", vaultPath},
			wantContain: "--tx",
		},
		{
			name:        "edit missing field",
			args:        []string{"edit", "--vault", vaultPath, "--tx", "t1"},
			wantContain: "--field",
		},
		{
			name:        "edit missing value",
			args:        []string{"edit", "--vault", vaultPath, "--tx", "t1", "--field", "memo"},
			wantContain: "--value",
		},
		{
			name: "edit bad vault",
			args: []string{
				"edit",
				"--vault",
				tmpDir,
				"--tx",
				"t1",
				"--field",
				"memo",
				"--value",
				"x",
			},
			wantContain: "open vault",
		},
		{
			name: "edit missing tx record",
			args: []string{
				"edit",
				"--vault",
				vaultPath,
				"--tx",
				"no-such-tx",
				"--field",
				"display_description",
				"--value",
				"x",
			},
			wantContain: "edit transaction",
		},
		{
			name:        "rollback unknown flag",
			args:        []string{"rollback", "--bad"},
			wantContain: "unknown flag",
		},
		{
			name:        "rollback extra pos",
			args:        []string{"rollback", "--vault", vaultPath, "extra"},
			wantContain: "unexpected positional",
		},
		{name: "rollback missing vault", args: []string{"rollback"}, wantContain: "--vault"},
		{
			name:        "rollback missing batch",
			args:        []string{"rollback", "--vault", vaultPath},
			wantContain: "--batch",
		},
		{
			name:        "rollback bad vault",
			args:        []string{"rollback", "--vault", tmpDir, "--batch", "b1"},
			wantContain: "open vault",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			subVault := filepath.Join(t.TempDir(), "vault.db")
			args := make([]string, len(tc.args))

			for i, a := range tc.args {
				if a == vaultPath {
					args[i] = subVault
				} else {
					args[i] = a
				}
			}

			code, _, stderr := runCLI(t, args...)
			if code == exitOK || !strings.Contains(stderr, tc.wantContain) {
				t.Fatalf(
					"args=%v got code=%d stderr=%q, want substring %q",
					args,
					code,
					stderr,
					tc.wantContain,
				)
			}
		})
	}
}

func TestCommandWriterFailuresAndHelpers(t *testing.T) {
	t.Parallel()

	if got := cellOrDash(""); got != emptyCell {
		t.Fatalf("cellOrDash(\"\") = %q, want %q", got, emptyCell)
	}

	if got := cellOrDash("   "); got != emptyCell {
		t.Fatalf("cellOrDash(\"   \") = %q, want %q", got, emptyCell)
	}

	if got := cellOrDash("flow_income"); got != "flow_income" {
		t.Fatalf("cellOrDash(\"flow_income\") = %q, want flow_income", got)
	}

	if err := writeReport(&bytes.Buffer{}, nil); err != nil {
		t.Fatalf("writeReport(nil): %v", err)
	}

	report := &controller.VerificationReport{
		Errors: []verify.Issue{
			{Code: "e1", Field: "f1", Message: "err msg"},
		},
		Warnings: []verify.Issue{
			{Code: "w1", Field: "f2", Message: "warn msg"},
		},
		Conflicts: []verify.Conflict{
			{Kind: "manual_override", EntityID: "tx1", Message: "conflict msg"},
		},
	}

	var reportOut bytes.Buffer
	if err := writeReport(&reportOut, report); err != nil {
		t.Fatalf("writeReport full: %v", err)
	}

	for _, want := range []string{"ERROR [e1]", "WARN [w1]", "CONFLICT [manual_override]"} {
		if !strings.Contains(reportOut.String(), want) {
			t.Fatalf("report missing %q: %q", want, reportOut.String())
		}
	}

	for failOn := 1; failOn <= 4; failOn++ {
		if err := writeReport(&nthFailWriter{failOn: failOn}, report); err == nil {
			t.Fatalf("writeReport with failOn=%d expected error", failOn)
		}
	}
}

func TestCommandStdoutWriteErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	vaultPath := filepath.Join(t.TempDir(), "vault.db")
	stmtPath := goldenFixturePath(t, "statement.json")
	payStubsPath := goldenFixturePath(t, "pay_stubs.json")

	if err := runVerify(
		ctx,
		formatTable,
		[]string{"--vault", vaultPath, payStubsPath},
		&nthFailWriter{failOn: 1},
	); err == nil {
		t.Fatal("expected runVerify write error")
	}

	if err := runImport(
		ctx,
		formatTable,
		[]string{"--vault", vaultPath, stmtPath},
		&nthFailWriter{failOn: 1},
	); err == nil {
		t.Fatal("expected runImport write error")
	}

	if err := runBatches(
		ctx,
		formatTable,
		[]string{"--vault", vaultPath},
		&nthFailWriter{failOn: 1},
	); err == nil {
		t.Fatal("expected runBatches flush error")
	}

	if err := runTransactions(
		ctx,
		formatTable,
		[]string{"--vault", vaultPath},
		&nthFailWriter{failOn: 1},
	); err == nil {
		t.Fatal("expected runTransactions flush error")
	}

	var txBuf bytes.Buffer
	if err := runTransactions(
		ctx,
		formatTable,
		[]string{"--vault", vaultPath},
		&txBuf,
	); err != nil {
		t.Fatalf("runTransactions: %v", err)
	}

	lines := nonEmptyLines(txBuf.String())
	if len(lines) < 2 {
		t.Fatalf("expected transaction rows, got %q", txBuf.String())
	}

	rowFields := strings.Fields(lines[1])
	if rowFields[len(rowFields)-1] != emptyCell {
		t.Fatalf(
			"expected emptyCell %q in overrides column, got row %q",
			emptyCell,
			lines[1],
		)
	}

	txID := firstTableRowID(t, txBuf.String())

	if err := runEdit(
		ctx,
		formatTable,
		[]string{
			"--vault",
			vaultPath,
			"--tx",
			txID,
			"--field",
			"display_description",
			"--value",
			"Edited",
		},
		&nthFailWriter{failOn: 1},
	); err == nil {
		t.Fatal("expected runEdit write error")
	}

	var batchBuf bytes.Buffer
	if err := runBatches(ctx, formatTable, []string{"--vault", vaultPath}, &batchBuf); err != nil {
		t.Fatalf("runBatches: %v", err)
	}

	batchID := firstTableRowID(t, batchBuf.String())

	if err := runRollback(
		ctx,
		formatTable,
		[]string{"--vault", vaultPath, "--batch", batchID, "--force"},
		&nthFailWriter{failOn: 1},
	); err == nil {
		t.Fatal("expected runRollback write error")
	}
}
