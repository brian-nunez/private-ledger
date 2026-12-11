package controller

import (
	"context"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/ingest"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

type failingVaultCloser struct {
	err error
}

func (v failingVaultCloser) Close() error {
	return v.err
}

func (v failingVaultCloser) BackupTo(
	_ context.Context,
	_ string,
) (sqlitevault.BackupResult, error) {
	return sqlitevault.BackupResult{}, v.err
}

func (v failingVaultCloser) BackupDir() string {
	return ""
}

func TestWireControllerClosesVaultOnInvalidPipeline(t *testing.T) {
	t.Parallel()

	vault, err := sqlitevault.NewVaultBuilder().WithPath(":memory:").Build()
	if err != nil {
		t.Fatal(err)
	}

	if openErr := vault.Open(t.Context()); openErr != nil {
		t.Fatal(openErr)
	}

	t.Cleanup(func() {
		if closeErr := vault.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	repo, err := sqlite.NewRepository(vault)
	if err != nil {
		t.Fatal(err)
	}

	ctrl, err := NewBuilder().wireController(vault, repo, nil, nil)
	if ctrl != nil || !errors.Is(err, ingest.ErrInvalidPipelineConfig) {
		t.Fatalf(
			"wiring without a decoder = (%v, %v), want pipeline configuration error",
			ctrl,
			err,
		)
	}

	if vault.DB() != nil {
		t.Fatal("vault remains open after failed wiring")
	}
}

func TestControllerCloseReturnsVaultError(t *testing.T) {
	t.Parallel()

	closeErr := errors.New("vault close failed")
	ctrl := Controller{vault: failingVaultCloser{err: closeErr}}

	if err := ctrl.Close(); !errors.Is(err, closeErr) {
		t.Fatalf("Close() = %v, want wrapped %v", err, closeErr)
	}
}
