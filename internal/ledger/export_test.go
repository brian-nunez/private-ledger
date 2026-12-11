package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type stubExportReader struct {
	snap ledger.VaultSnapshot
	err  error
}

func (s *stubExportReader) ReadVaultSnapshot(
	_ context.Context,
	_ bool,
) (ledger.VaultSnapshot, error) {
	return s.snap, s.err
}

func TestServiceReadVaultSnapshot(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	baseRepo := &stubRepo{}
	exp := &stubExportReader{}

	svc, err := ledger.NewServiceBuilder().
		WithReader(baseRepo).
		WithWriter(baseRepo).
		WithExportReader(exp).
		Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	if _, snapErr := svc.ReadVaultSnapshot(ctx, true); snapErr != nil {
		t.Fatalf("ReadVaultSnapshot: %v", snapErr)
	}

	boom := errors.New("snapshot failed")
	exp.err = boom

	if _, snapErr := svc.ReadVaultSnapshot(ctx, false); !errors.Is(snapErr, boom) {
		t.Fatalf("expected boom error, got %v", snapErr)
	}

	d1, err := domain.ParseDate("2026-11-20")
	if err != nil {
		t.Fatalf("ParseDate d1: %v", err)
	}

	d2, err := domain.ParseDate("2026-11-01")
	if err != nil {
		t.Fatalf("ParseDate d2: %v", err)
	}

	if _, txErr := svc.ListTransactions(ctx, ledger.TransactionFilter{
		DateFrom: d1,
		DateTo:   d2,
	}); !errors.Is(txErr, domain.ErrInvalidDate) {
		t.Fatalf("expected ErrInvalidDate on inverted range, got %v", txErr)
	}
}
