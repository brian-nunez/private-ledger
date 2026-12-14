package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCLIExportKindsAndOutputFile(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	vault := filepath.Join(dir, "vault.db")
	runCLIExpectJSONOK(
		t,
		"import",
		"import",
		"--format",
		"json",
		"--vault",
		vault,
		goldenFixturePath(t, "statement.json"),
	)

	for _, kind := range []string{"accounts", "transactions", "statements", "pay-stubs", "batches", "audit"} {
		code, stdout, stderr := runCLI(t, "export", "--vault", vault, "--kind", kind)
		if code != exitOK || !json.Valid([]byte(stdout)) || stderr != "" {
			t.Fatalf("export %s: code=%d stdout=%q stderr=%q", kind, code, stdout, stderr)
		}
	}

	dest := filepath.Join(dir, "bundle.json")
	runCLIExpectJSONOK(
		t,
		"export",
		"export",
		"--format",
		"json",
		"--vault",
		vault,
		"--kind",
		"bundle",
		"--include-raw",
		"--out",
		dest,
	)

	bundle, err := os.ReadFile(dest)
	if err != nil || !json.Valid(bundle) {
		t.Fatalf("exported bundle: %v, bytes=%q", err, bundle)
	}
}

func TestPublishExportKeepsDestinationAbsentOnWriteError(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	dest := filepath.Join(dir, "export.json")
	writeErr := errors.New("disk write failed")

	err := publishExport(dest, func(tmp *os.File) error {
		return errors.Join(writeErr, tmp.Close())
	})
	if !errors.Is(err, writeErr) {
		t.Fatalf("publish returned %v, want %v", err, writeErr)
	}

	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("failed export left files in destination directory: %v (%v)", files, err)
	}
}
