package controller_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestPayStubBreakdownUsesExactStoredWithholding(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	importForOverview(t, ctrl, readGoldenFixture(t, "pay_stubs.json"), "pay.json")

	views, err := ctrl.ListPayStubBreakdowns(t.Context(), ledger.PayStubFilter{})
	if err != nil || len(views) == 0 || views[0].TotalFICA != views[0].SS+views[0].Med {
		t.Fatalf("pay stub breakdown=%+v, %v", views, err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err = ctrl.ListPayStubBreakdowns(t.Context(), ledger.PayStubFilter{}); err == nil {
		t.Fatal("read succeeded after closing vault")
	}
}

func TestAccountManagementEditsPersistAndAudit(t *testing.T) {
	t.Parallel()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(func() { _ = ctrl.Close() })

	importForOverview(t, ctrl, readGoldenFixture(t, "account_snapshot.json"), "account.json")

	accounts, err := ctrl.ListAccounts(t.Context())
	if err != nil || len(accounts) != 1 ||
		accounts[0].Management != domain.AccountManagementUnspecified {
		t.Fatalf("initial accounts=%+v, %v", accounts, err)
	}

	id := accounts[0].ID

	event, err := ctrl.EditAccountField(
		t.Context(),
		id,
		ledger.AccountFieldManagement,
		"managed",
		"advisor",
	)
	if err != nil || event.NewValue != "managed" || event.OldValue != "" {
		t.Fatalf("management audit=%+v, %v", event, err)
	}

	after, err := ctrl.GetAccount(t.Context(), id)
	if err != nil || after.Management != domain.AccountManagementManaged {
		t.Fatalf("updated account=%+v, %v", after, err)
	}

	if _, err = ctrl.EditAccountField(
		t.Context(),
		id,
		ledger.AccountFieldManagement,
		"invalid",
		"",
	); !errors.Is(
		err,
		domain.ErrInvalidEnum,
	) {
		t.Fatalf("invalid management error=%v", err)
	}
}
