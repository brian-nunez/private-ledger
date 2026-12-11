package sqlite_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestRepositoryTaxonomyFlowTypesBucketsAndGroups(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	// Presets exist and cannot be deleted.
	flowTypes, err := repo.ListFlowTypes(ctx)
	if err != nil || len(flowTypes) != 4 {
		t.Fatalf("ListFlowTypes = (%d, %v), want 4 presets", len(flowTypes), err)
	}

	if _, err = repo.DeleteFlowType(
		ctx,
		"ft_expense",
		"del preset",
	); !errors.Is(
		err,
		domain.ErrConflict,
	) {
		t.Fatalf("DeleteFlowType(preset) = %v, want ErrConflict", err)
	}

	buckets, err := repo.ListBuckets(ctx)
	if err != nil || len(buckets) != 10 {
		t.Fatalf("ListBuckets = (%d, %v), want 10 presets", len(buckets), err)
	}

	if _, err = repo.DeleteBucket(
		ctx,
		"bkt_food",
		"del preset",
	); !errors.Is(
		err,
		domain.ErrConflict,
	) {
		t.Fatalf("DeleteBucket(preset) = %v, want ErrConflict", err)
	}

	// Custom flow type create + delete.
	ft, _, err := repo.SaveFlowType(ctx, domain.FlowType{
		Name: "Reimbursement", Behavior: domain.FlowBehaviorNeutral,
	}, "custom ft")
	if err != nil || ft.ID == "" || ft.IsPreset {
		t.Fatalf("SaveFlowType = (%+v, %v)", ft, err)
	}

	if _, err = repo.DeleteFlowType(ctx, ft.ID, "unused"); err != nil {
		t.Fatalf("DeleteFlowType(custom): %v", err)
	}
}

func TestRepositoryTaxonomyBucketsAndMerchantGroups(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	// Custom bucket + merchant group in-use guard + delete.
	bkt, _, err := repo.SaveBucket(ctx, domain.Bucket{Name: "Pets"}, "custom bucket")
	if err != nil || bkt.ID == "" {
		t.Fatalf("SaveBucket = (%+v, %v)", bkt, err)
	}

	if err = repo.SaveMerchantGroup(ctx, domain.MerchantGroup{
		ID: "mg_chewy", BucketID: bkt.ID, Name: "Chewy",
	}); err != nil {
		t.Fatalf("SaveMerchantGroup: %v", err)
	}

	groups, err := repo.ListMerchantGroups(ctx)
	if err != nil || len(groups) != 1 || groups[0].Name != "Chewy" {
		t.Fatalf("ListMerchantGroups = (%+v, %v)", groups, err)
	}

	if _, err = repo.DeleteBucket(ctx, bkt.ID, "in use"); !errors.Is(err, domain.ErrConflict) {
		t.Fatalf("DeleteBucket(in-use) = %v, want ErrConflict", err)
	}

	if _, err = repo.DeleteMerchantGroup(ctx, "mg_chewy", "del group"); err != nil {
		t.Fatalf("DeleteMerchantGroup: %v", err)
	}

	if _, err = repo.DeleteBucket(ctx, bkt.ID, "now unused"); err != nil {
		t.Fatalf("DeleteBucket(unused): %v", err)
	}
}

func TestRepositoryRulesCreateFromTransactionAndGuards(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)
	seedHealthyCommittedData(t, v.DB())

	// Transaction with no taxonomy assigned fails CreateRuleFromTransaction.
	if _, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"tx_1",
		"coffee",
		domain.MatchModeContains,
		10,
		"r",
	); !errors.Is(err, domain.ErrEmptyField) {
		t.Fatalf("CreateRuleFromTransaction(unassigned) = %v, want ErrEmptyField", err)
	}

	// Assign taxonomy to tx_1, then create rule from it.
	if _, err := repo.EditTransactionField(
		ctx,
		"tx_1",
		"flow_type_name",
		"Expense",
		"set ft",
	); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.EditTransactionField(
		ctx,
		"tx_1",
		"bucket_name",
		"Food",
		"set bkt",
	); err != nil {
		t.Fatal(err)
	}

	rule, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"tx_1",
		"coffee",
		domain.MatchModeContains,
		10,
		"from tx",
	)
	if err != nil || rule.FlowTypeID != "ft_expense" || rule.BucketID != "bkt_food" {
		t.Fatalf("CreateRuleFromTransaction = (%+v, %v)", rule, err)
	}

	rules, err := repo.ListCategorizationRules(ctx)
	if err != nil || len(rules) != 1 || rules[0].ID != rule.ID {
		t.Fatalf("ListCategorizationRules = (%+v, %v)", rules, err)
	}

	// SaveCategorizationRule rejects empty targets.
	if err = repo.SaveCategorizationRule(ctx, domain.CategorizationRule{
		Pattern: "abc", MatchMode: domain.MatchModeContains, Enabled: true,
	}); !errors.Is(err, domain.ErrEmptyField) {
		t.Fatalf("SaveCategorizationRule(no targets) = %v, want ErrEmptyField", err)
	}

	if _, err = repo.DeleteCategorizationRule(ctx, rule.ID, "del"); err != nil {
		t.Fatalf("DeleteCategorizationRule: %v", err)
	}

	if _, err = repo.DeleteCategorizationRule(
		ctx,
		rule.ID,
		"missing",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("DeleteCategorizationRule(missing) = %v, want ErrNotFound", err)
	}
}

func TestRepositoryTaxonomyValidationAndNotFound(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	_, repo := openIntegrityRepo(t)

	if _, _, err := repo.SaveFlowType(
		ctx,
		domain.FlowType{Name: "  ", Behavior: domain.FlowBehaviorSpending},
		"r",
	); !errors.Is(
		err,
		domain.ErrEmptyField,
	) {
		t.Errorf("empty flow type name = %v", err)
	}

	if _, _, err := repo.SaveFlowType(
		ctx,
		domain.FlowType{Name: "X", Behavior: "bad"},
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidEnum,
	) {
		t.Errorf("bad flow type behavior = %v", err)
	}

	if _, _, err := repo.SaveBucket(
		ctx,
		domain.Bucket{Name: ""},
		"r",
	); !errors.Is(
		err,
		domain.ErrEmptyField,
	) {
		t.Errorf("empty bucket name = %v", err)
	}

	if _, err := repo.DeleteFlowType(ctx, "missing", "r"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("DeleteFlowType(missing) = %v", err)
	}

	if _, err := repo.DeleteBucket(ctx, "missing", "r"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("DeleteBucket(missing) = %v", err)
	}

	if _, err := repo.DeleteMerchantGroup(
		ctx,
		"missing",
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Errorf("DeleteMerchantGroup(missing) = %v", err)
	}

	if _, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"tx_1",
		"",
		domain.MatchModeContains,
		1,
		"r",
	); !errors.Is(
		err,
		domain.ErrEmptyField,
	) {
		t.Errorf("empty pattern = %v", err)
	}

	if _, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"tx_1",
		"p",
		"bad",
		1,
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidEnum,
	) {
		t.Errorf("bad match_mode = %v", err)
	}

	if _, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"missing",
		"p",
		domain.MatchModeContains,
		1,
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Errorf("missing tx = %v", err)
	}

	// Merchant group referenced by a rule cannot be deleted.
	if err := repo.SaveMerchantGroup(ctx, domain.MerchantGroup{
		ID: "mg_used", BucketID: "bkt_food", Name: "UsedGroup",
	}); err != nil {
		t.Fatal(err)
	}

	if err := repo.SaveCategorizationRule(ctx, domain.CategorizationRule{
		ID:              "r_mg",
		Pattern:         "used",
		MatchMode:       domain.MatchModeContains,
		MerchantGroupID: "mg_used",
		Enabled:         true,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := repo.DeleteMerchantGroup(
		ctx,
		"mg_used",
		"in use",
	); !errors.Is(
		err,
		domain.ErrConflict,
	) {
		t.Errorf("DeleteMerchantGroup(in-use) = %v, want ErrConflict", err)
	}
}
