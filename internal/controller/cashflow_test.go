package controller_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestControllerSavesContributionCapAndShowsProgress(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	importForOverview(t, ctrl, readGoldenFixture(t, "statement.json"), "statement.json")

	accounts, err := ctrl.ListAccounts(t.Context())
	if err != nil || len(accounts) != 1 {
		t.Fatalf("accounts=%+v, %v", accounts, err)
	}

	limitConfig := domain.ContributionCap{
		Year:      2026,
		Label:     " HSA ",
		AccountID: accounts[0].ID,
		AnnualCap: 430_000,
	}

	event, err := ctrl.SaveContributionCap(t.Context(), limitConfig, "plan limit")
	if err != nil || event.Source != domain.AuditSourceManual || event.NewValue != "4300.00" ||
		event.Reason != "plan limit" {
		t.Fatalf("cap audit=%+v, %v", event, err)
	}

	limitConfig.AnnualCap = 450_000

	event, err = ctrl.SaveContributionCap(t.Context(), limitConfig, "revised limit")
	if err != nil || event.OldValue != "4300.00" || event.NewValue != "4500.00" {
		t.Fatalf("updated cap audit=%+v, %v", event, err)
	}

	report, err := ctrl.GetCashFlowAnalytics(t.Context(), 0)
	if err != nil || len(report.ContributionCapProgress) != 1 {
		t.Fatalf("cap report=%+v, %v", report, err)
	}

	if progress := report.ContributionCapProgress[0]; progress.Label != "HSA" ||
		progress.Remaining != 450_000 {
		t.Fatalf("cap progress=%+v", progress)
	}
}

func TestControllerRejectsInvalidCapAndCashFlowRange(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		limitConfig domain.ContributionCap
		err         error
	}{
		{domain.ContributionCap{}, domain.ErrInvalidDate},
		{domain.ContributionCap{Year: 2026}, domain.ErrEmptyField},
		{domain.ContributionCap{Year: 2026, Label: "HSA", AccountID: "missing", AnnualCap: -1}, domain.ErrInvalidMoney},
		{domain.ContributionCap{Year: 2026, Label: "HSA", AccountID: "missing"}, domain.ErrNotFound},
	} {
		if _, err = ctrl.SaveContributionCap(
			t.Context(),
			tc.limitConfig,
			"test",
		); !errors.Is(
			err,
			tc.err,
		) {
			t.Fatalf("SaveContributionCap(%+v) = %v, want %v", tc.limitConfig, err, tc.err)
		}
	}

	if _, err = ctrl.GetCashFlowAnalytics(t.Context(), -1); !errors.Is(err, domain.ErrInvalidDate) {
		t.Fatalf("cash flow invalid range error=%v", err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err = ctrl.GetCashFlowAnalytics(t.Context(), 0); err == nil {
		t.Fatal("cash flow read succeeded after closing the vault")
	}
}
