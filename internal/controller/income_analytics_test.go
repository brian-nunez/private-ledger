package controller_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestControllerIncomeAndProjectionsUsePersistedInputs(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	importForOverview(t, ctrl, readGoldenFixture(t, "account_snapshot.json"), "accounts.json")

	if _, err = ctrl.UpsertIncomeBaseline(t.Context(), domain.IncomeBaseline{
		Year:             2026,
		BaseSalary:       12_000_000,
		BonusMonth:       12,
		PaychecksPerYear: 12,
		SSWageCap:        15_000_000,
	}, "set baseline"); err != nil {
		t.Fatal(err)
	}

	summary, err := ctrl.GetIncomeSummary(t.Context(), 2026)
	if err != nil || summary.OASDICapStatus.WageCap != 15_000_000 {
		t.Fatalf("income summary=%+v, %v", summary, err)
	}

	projections, err := ctrl.ComputeProjections(t.Context(), 2026, 1, 1)
	if err != nil || len(projections) != 1 || projections[0].Total <= 5_840_000 {
		t.Fatalf("projections=%+v, %v", projections, err)
	}
}

func TestControllerReportsIncomeAndProjectionErrors(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if _, err = ctrl.GetIncomeSummary(t.Context(), 0); !errors.Is(err, domain.ErrInvalidDate) {
		t.Fatalf("income validation error=%v", err)
	}

	if _, err = ctrl.ComputeProjections(
		t.Context(),
		2026,
		0,
		1,
	); !errors.Is(
		err,
		domain.ErrInvalidDate,
	) {
		t.Fatalf("projection validation error=%v", err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err = ctrl.GetIncomeSummary(t.Context(), 2026); err == nil {
		t.Fatal("income read succeeded with the vault closed")
	}

	if _, err = ctrl.ComputeProjections(t.Context(), 2026, 1, 1); err == nil {
		t.Fatal("projection read succeeded with the vault closed")
	}
}
