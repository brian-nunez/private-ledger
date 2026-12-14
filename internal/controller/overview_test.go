package controller_test

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestOverviewKeepsSnapshotHistoryAfterAccountRename(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().
		WithVaultPath(filepath.Join(t.TempDir(), "vault.db")).
		Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() {
		if closeErr := ctrl.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})

	first := readGoldenFixture(t, "account_snapshot.json")
	second := bytes.ReplaceAll(first, []byte("2026-11-30"), []byte("2027-01-31"))
	second = bytes.ReplaceAll(second, []byte("58400.00"), []byte("60000.00"))

	importForOverview(t, ctrl, first, "november.json")
	importForOverview(t, ctrl, second, "january.json")
	importForOverview(t, ctrl, readGoldenFixture(t, "statement.json"), "statement.json")

	renameSnapshotAccount(t, ctrl)

	out, err := ctrl.GetOverviewAnalytics(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}

	history := out.NetWorthHistory
	if len(history) != 3 || history[0].Month != 11 || history[1].Month != 12 ||
		history[2].Month != 1 {
		t.Fatalf("history months=%+v", history)
	}

	if history[0].Cash != 7_399_433 || history[1].Cash != 7_399_433 ||
		history[2].Cash != 7_559_433 {
		t.Fatalf("history cash=%+v", history)
	}

	if out.Cash.Balance != 7_559_433 || out.Total != out.Cash.Balance {
		t.Fatalf("portfolio cash=%+v total=%d", out.Cash, out.Total)
	}
}

func renameSnapshotAccount(t *testing.T, ctrl *controller.Controller) {
	t.Helper()

	accounts, err := ctrl.ListAccounts(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	for _, account := range accounts {
		if account.Name == "HYSA" {
			if _, err = ctrl.EditAccountField(
				t.Context(),
				account.ID,
				ledger.AccountFieldName,
				"Renamed HYSA",
				"rename",
			); err != nil {
				t.Fatal(err)
			}

			return
		}
	}

	t.Fatal("snapshot account missing")
}

func importForOverview(t *testing.T, ctrl *controller.Controller, raw []byte, filename string) {
	t.Helper()

	if _, err := ctrl.Import(t.Context(), raw, filename); err != nil {
		t.Fatal(err)
	}
}
