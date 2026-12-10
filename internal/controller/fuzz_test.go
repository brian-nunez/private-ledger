package controller_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
)

func FuzzVerifyDoesNotStage(f *testing.F) {
	path := filepath.Join("..", "ingest", "adaptors", "jsonv1", "testdata", "v1", "statement.json")

	statement, err := os.ReadFile(path)
	if err != nil {
		f.Fatal(err)
	}

	f.Add(statement)
	f.Add([]byte("{"))

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(f.Context())
	if err != nil {
		f.Fatal(err)
	}

	f.Cleanup(func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			f.Error(closeErr)
		}
	})

	f.Fuzz(func(t *testing.T, raw []byte) {
		result, verifyErr := ctrl.Verify(t.Context(), raw, "statement.json")
		if verifyErr == nil && (result == nil || result.Report == nil) {
			t.Fatalf("successful verification returned no report: %+v", result)
		}

		batches, listErr := ctrl.ListBatches(t.Context())
		if listErr != nil || len(batches) != 0 {
			t.Fatalf("dry run changed the vault: batches=%d, error=%v", len(batches), listErr)
		}
	})
}
