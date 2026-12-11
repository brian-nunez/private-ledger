package controller_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestControllerPayStubsEditConflictAndRollback(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	raw := readGoldenFixture(t, "pay_stubs.json")

	impRes, err := ctrl.Import(ctx, raw, "pay_stubs.json")
	if err != nil {
		t.Fatalf("import pay_stubs: %v", err)
	}

	stubs, err := ctrl.ListPayStubs(ctx, ledger.PayStubFilter{BatchID: impRes.Batch.ID})
	if err != nil || len(stubs) == 0 {
		t.Fatalf("ListPayStubs = (%d, %v)", len(stubs), err)
	}

	stubID := stubs[0].ID

	if _, err = ctrl.GetPayStub(ctx, stubID); err != nil {
		t.Fatalf("GetPayStub: %v", err)
	}

	if _, err = ctrl.EditPayStubField(
		ctx,
		stubID,
		ledger.PayStubFieldSource,
		"Updated Employer",
		"fix",
	); err != nil {
		t.Fatalf("EditPayStubField: %v", err)
	}

	if _, err = ctrl.EditPayStubAmounts(ctx, stubID, ledger.PayStubAmounts{
		Gross:  stubs[0].Gross + 100,
		PreTax: stubs[0].PreTax,
		Fed:    stubs[0].Fed,
		State:  stubs[0].State,
		SS:     stubs[0].SS,
		Med:    stubs[0].Med,
		Net:    stubs[0].Net + 100,
	}, "bonus adj"); err != nil {
		t.Fatalf("EditPayStubAmounts: %v", err)
	}

	// Rollback without force is blocked by pay-stub overrides.
	if _, err = ctrl.Rollback(
		ctx,
		impRes.Batch.ID,
		false,
	); !errors.Is(
		err,
		domain.ErrManualOverrideConflict,
	) {
		t.Fatalf("rollback with pay-stub overrides = %v, want ErrManualOverrideConflict", err)
	}

	// Reset all overrides -> rollback without force now succeeds.
	for _, field := range []string{
		ledger.PayStubFieldSource,
		ledger.PayStubFieldGrossCents,
		ledger.PayStubFieldNetCents,
	} {
		if _, err = ctrl.ResetPayStubOverride(ctx, stubID, field, "clear"); err != nil {
			t.Fatalf("ResetPayStubOverride(%s): %v", field, err)
		}
	}

	if _, err = ctrl.Rollback(ctx, impRes.Batch.ID, false); err != nil {
		t.Fatalf("rollback after clearing pay-stub overrides: %v", err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	assertClosedPayStubErrors(t, ctrl, stubID)
}

func assertClosedPayStubErrors(t *testing.T, ctrl *controller.Controller, stubID string) {
	t.Helper()

	ctx := t.Context()

	if _, err := ctrl.GetPayStub(ctx, stubID); err == nil {
		t.Error("expected GetPayStub error on closed vault")
	}

	if _, err := ctrl.ListPayStubs(ctx, ledger.PayStubFilter{}); err == nil {
		t.Error("expected ListPayStubs error on closed vault")
	}

	if _, err := ctrl.EditPayStubField(
		ctx,
		stubID,
		ledger.PayStubFieldSource,
		"X",
		"r",
	); err == nil {
		t.Error("expected EditPayStubField error on closed vault")
	}

	if _, err := ctrl.EditPayStubAmounts(
		ctx,
		stubID,
		ledger.PayStubAmounts{Gross: 10, Net: 10},
		"r",
	); err == nil {
		t.Error("expected EditPayStubAmounts error on closed vault")
	}

	if _, err := ctrl.ResetPayStubOverride(
		ctx,
		stubID,
		ledger.PayStubFieldSource,
		"r",
	); err == nil {
		t.Error("expected ResetPayStubOverride error on closed vault")
	}
}
