package controller_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestControllerTaxonomyAndRulesLifecycle(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	ft, _, err := ctrl.SaveFlowType(ctx, domain.FlowType{
		Name: "Reimb", Behavior: domain.FlowBehaviorNeutral,
	}, "create ft")
	if err != nil {
		t.Fatalf("SaveFlowType: %v", err)
	}

	if _, err = ctrl.ListFlowTypes(ctx); err != nil {
		t.Fatalf("ListFlowTypes: %v", err)
	}

	if _, err = ctrl.DeleteFlowType(ctx, ft.ID, "del ft"); err != nil {
		t.Fatalf("DeleteFlowType: %v", err)
	}

	bkt, _, err := ctrl.SaveBucket(ctx, domain.Bucket{Name: "Pets"}, "create bkt")
	if err != nil {
		t.Fatalf("SaveBucket: %v", err)
	}

	if _, err = ctrl.ListBuckets(ctx); err != nil {
		t.Fatalf("ListBuckets: %v", err)
	}

	if err = ctrl.SaveMerchantGroup(ctx, domain.MerchantGroup{
		ID: "mg_pet", BucketID: bkt.ID, Name: "Petco",
	}); err != nil {
		t.Fatalf("SaveMerchantGroup: %v", err)
	}

	if _, err = ctrl.ListMerchantGroups(ctx); err != nil {
		t.Fatalf("ListMerchantGroups: %v", err)
	}

	if _, err = ctrl.DeleteMerchantGroup(ctx, "mg_pet", "del mg"); err != nil {
		t.Fatalf("DeleteMerchantGroup: %v", err)
	}

	if _, err = ctrl.DeleteBucket(ctx, bkt.ID, "del bkt"); err != nil {
		t.Fatalf("DeleteBucket: %v", err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	assertClosedTaxonomyErrors(t, ctrl)
}

func TestControllerRulesAndApplyRules(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	ctrl, err := controller.NewBuilder().WithVaultPath(":memory:").Build(ctx)
	if err != nil {
		t.Fatalf("build controller: %v", err)
	}

	raw := readGoldenFixture(t, "statement.json")
	if _, err = ctrl.Import(ctx, raw, "statement.json"); err != nil {
		t.Fatalf("import: %v", err)
	}

	txs, err := ctrl.ListTransactions(ctx)
	if err != nil || len(txs) == 0 {
		t.Fatalf("ListTransactions = (%d, %v)", len(txs), err)
	}

	if err = ctrl.SaveCategorizationRule(ctx, domain.CategorizationRule{
		ID:         "r_dunkin",
		Priority:   5,
		Pattern:    "dunkin",
		MatchMode:  domain.MatchModeContains,
		FlowTypeID: "ft_expense",
		BucketID:   "bkt_food",
		Enabled:    true,
	}); err != nil {
		t.Fatalf("SaveCategorizationRule: %v", err)
	}

	applyRes, err := ctrl.ApplyRules(ctx)
	if err != nil || applyRes.UpdatedCount == 0 {
		t.Fatalf("ApplyRules = (%+v, %v)", applyRes, err)
	}

	if _, err = ctrl.ListCategorizationRules(ctx); err != nil {
		t.Fatalf("ListCategorizationRules: %v", err)
	}

	txs, err = ctrl.ListTransactions(ctx)
	if err != nil {
		t.Fatal(err)
	}

	ruleFromTx, _, err := ctrl.CreateRuleFromTransaction(
		ctx,
		txs[0].ID,
		"whole foods",
		domain.MatchModeContains,
		10,
		"from tx",
	)
	if err != nil {
		t.Fatalf("CreateRuleFromTransaction: %v", err)
	}

	if _, err = ctrl.DeleteCategorizationRule(ctx, ruleFromTx.ID, "del"); err != nil {
		t.Fatalf("DeleteCategorizationRule: %v", err)
	}

	if err = ctrl.Close(); err != nil {
		t.Fatal(err)
	}

	assertClosedRulesErrors(t, ctrl, txs[0].ID)
}

func assertClosedTaxonomyErrors(t *testing.T, ctrl *controller.Controller) {
	t.Helper()

	ctx := t.Context()

	if _, err := ctrl.ListFlowTypes(ctx); err == nil {
		t.Error("expected ListFlowTypes error")
	}

	if _, _, err := ctrl.SaveFlowType(
		ctx,
		domain.FlowType{Name: "A", Behavior: domain.FlowBehaviorSpending},
		"r",
	); err == nil {
		t.Error("expected SaveFlowType error")
	}

	if _, err := ctrl.DeleteFlowType(ctx, "x", "r"); err == nil {
		t.Error("expected DeleteFlowType error")
	}

	if _, err := ctrl.ListBuckets(ctx); err == nil {
		t.Error("expected ListBuckets error")
	}

	if _, _, err := ctrl.SaveBucket(ctx, domain.Bucket{Name: "A"}, "r"); err == nil {
		t.Error("expected SaveBucket error")
	}

	if _, err := ctrl.DeleteBucket(ctx, "x", "r"); err == nil {
		t.Error("expected DeleteBucket error")
	}

	if _, err := ctrl.ListMerchantGroups(ctx); err == nil {
		t.Error("expected ListMerchantGroups error")
	}

	if err := ctrl.SaveMerchantGroup(ctx, domain.MerchantGroup{Name: "A"}); err == nil {
		t.Error("expected SaveMerchantGroup error")
	}

	if _, err := ctrl.DeleteMerchantGroup(ctx, "x", "r"); err == nil {
		t.Error("expected DeleteMerchantGroup error")
	}
}

func assertClosedRulesErrors(t *testing.T, ctrl *controller.Controller, txID string) {
	t.Helper()

	ctx := t.Context()

	if _, err := ctrl.ListCategorizationRules(ctx); err == nil {
		t.Error("expected ListCategorizationRules error")
	}

	if err := ctrl.SaveCategorizationRule(ctx, domain.CategorizationRule{
		Pattern: "p", MatchMode: domain.MatchModeContains, BucketID: "bkt_food",
	}); err == nil {
		t.Error("expected SaveCategorizationRule error")
	}

	if _, err := ctrl.DeleteCategorizationRule(ctx, "r1", "r"); err == nil {
		t.Error("expected DeleteCategorizationRule error")
	}

	if _, _, err := ctrl.CreateRuleFromTransaction(
		ctx,
		txID,
		"p",
		domain.MatchModeContains,
		1,
		"r",
	); err == nil {
		t.Error("expected CreateRuleFromTransaction error")
	}

	if _, err := ctrl.ApplyRules(ctx); err == nil {
		t.Error("expected ApplyRules error")
	}
}
