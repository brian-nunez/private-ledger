package sqlitevault_test

import (
	"os"
	"path/filepath"
	"testing"
)

// Mutating path validation can turn invalid SQLite DSNs into relative lock paths.
func TestMain(m *testing.M) {
	original, err := os.Getwd()
	if err != nil {
		panic(err)
	}

	dir, err := os.MkdirTemp("", "vault-tests-*")
	if err != nil {
		panic(err)
	}

	defer func() {
		if cleanupErr := os.RemoveAll(dir); cleanupErr != nil {
			panic(cleanupErr)
		}
	}()

	if err = os.CopyFS(filepath.Join(dir, "migrations"), os.DirFS("migrations")); err != nil {
		panic(err)
	}

	if err = os.Chdir(dir); err != nil {
		panic(err)
	}

	defer func() {
		if restoreErr := os.Chdir(original); restoreErr != nil {
			panic(restoreErr)
		}
	}()

	m.Run()
}
