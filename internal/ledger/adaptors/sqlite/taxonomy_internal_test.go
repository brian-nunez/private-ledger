package sqlite

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestTaxonomyAuditIDAndClosedVaultErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openInternalSnapshotRepo(t)

	ft, _, err := repo.SaveFlowType(
		ctx,
		domain.FlowType{Name: "CustomFT", Behavior: domain.FlowBehaviorSpending},
		"r",
	)
	if err != nil {
		t.Fatal(err)
	}

	bkt, _, err := repo.SaveBucket(ctx, domain.Bucket{Name: "CustomBkt"}, "r")
	if err != nil {
		t.Fatal(err)
	}

	if err = repo.SaveCategorizationRule(ctx, domain.CategorizationRule{
		ID:        "rule_del",
		Pattern:   "x",
		MatchMode: domain.MatchModeContains,
		BucketID:  bkt.ID,
		Enabled:   true,
	}); err != nil {
		t.Fatal(err)
	}

	// Failing newID covers ID generation and audit insert errors.
	origNewID := repo.newID
	repo.newID = func() (string, error) { return "", errors.New("id fail") }

	if _, _, err = repo.SaveFlowType(
		ctx,
		domain.FlowType{Name: "FT2", Behavior: domain.FlowBehaviorSpending},
		"r",
	); err == nil {
		t.Error("expected SaveFlowType newID error")
	}

	if _, _, err = repo.SaveFlowType(
		ctx,
		domain.FlowType{ID: "ft_id", Name: "FT3", Behavior: domain.FlowBehaviorSpending},
		"r",
	); err == nil {
		t.Error("expected SaveFlowType audit error")
	}

	if _, _, err = repo.SaveBucket(ctx, domain.Bucket{Name: "B2"}, "r"); err == nil {
		t.Error("expected SaveBucket newID error")
	}

	if _, _, err = repo.SaveBucket(ctx, domain.Bucket{ID: "b_id", Name: "B3"}, "r"); err == nil {
		t.Error("expected SaveBucket audit error")
	}

	if _, err = repo.DeleteCategorizationRule(ctx, "rule_del", "r"); err == nil {
		t.Error("expected DeleteCategorizationRule audit error")
	}

	repo.newID = origNewID
	_ = ft

	// Closed vault errors on List*.
	if err = v.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.ListFlowTypes(ctx); err == nil {
		t.Error("expected ListFlowTypes closed error")
	}

	if _, err = repo.ListBuckets(ctx); err == nil {
		t.Error("expected ListBuckets closed error")
	}

	if _, err = repo.ListMerchantGroups(ctx); err == nil {
		t.Error("expected ListMerchantGroups closed error")
	}

	if _, err = repo.ListCategorizationRules(ctx); err == nil {
		t.Error("expected ListCategorizationRules closed error")
	}
}

func TestTaxonomySQLTriggerDropAndScanErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openInternalSnapshotRepo(t)

	ft, _, err := repo.SaveFlowType(
		ctx,
		domain.FlowType{Name: "DelFT", Behavior: domain.FlowBehaviorSpending},
		"r",
	)
	if err != nil {
		t.Fatal(err)
	}

	bkt, _, err := repo.SaveBucket(ctx, domain.Bucket{Name: "DelBkt"}, "r")
	if err != nil {
		t.Fatal(err)
	}

	if err = repo.SaveMerchantGroup(
		ctx,
		domain.MerchantGroup{ID: "mg_del", BucketID: "bkt_food", Name: "DelMG"},
	); err != nil {
		t.Fatal(err)
	}

	// Triggers block DELETE on flow_types, buckets, merchant_groups, categorization_rules.
	for _, ddl := range []string{
		`CREATE TRIGGER blk_ft_del BEFORE DELETE ON flow_types BEGIN SELECT RAISE(ABORT, 'blk'); END`,
		`CREATE TRIGGER blk_bkt_del BEFORE DELETE ON buckets BEGIN SELECT RAISE(ABORT, 'blk'); END`,
		`CREATE TRIGGER blk_mg_del BEFORE DELETE ON merchant_groups BEGIN SELECT RAISE(ABORT, 'blk'); END`,
		`CREATE TRIGGER blk_rule_del BEFORE DELETE ON categorization_rules BEGIN SELECT RAISE(ABORT, 'blk'); END`,
	} {
		if _, err = v.DB().ExecContext(ctx, ddl); err != nil {
			t.Fatal(err)
		}
	}

	if _, err = repo.DeleteFlowType(ctx, ft.ID, "r"); err == nil {
		t.Error("expected DeleteFlowType trigger error")
	}

	if _, err = repo.DeleteBucket(ctx, bkt.ID, "r"); err == nil {
		t.Error("expected DeleteBucket trigger error")
	}

	if _, err = repo.DeleteMerchantGroup(ctx, "mg_del", "r"); err == nil {
		t.Error("expected DeleteMerchantGroup trigger error")
	}

	if err = repo.SaveCategorizationRule(ctx, domain.CategorizationRule{
		ID:        "r_blk",
		Pattern:   "x",
		MatchMode: domain.MatchModeContains,
		BucketID:  "bkt_food",
		Enabled:   true,
	}); err != nil {
		t.Fatal(err)
	}

	if _, err = repo.DeleteCategorizationRule(ctx, "r_blk", "r"); err == nil {
		t.Error("expected DeleteCategorizationRule trigger error")
	}

	// Duplicate name unique constraint error on SaveFlowType & SaveBucket.
	if _, _, err = repo.SaveFlowType(
		ctx,
		domain.FlowType{ID: "ft_dup", Name: "Expense", Behavior: domain.FlowBehaviorSpending},
		"r",
	); err == nil {
		t.Error("expected SaveFlowType duplicate name error")
	}

	if _, _, err = repo.SaveBucket(
		ctx,
		domain.Bucket{ID: "bkt_dup", Name: "Food"},
		"r",
	); err == nil {
		t.Error("expected SaveBucket duplicate name error")
	}
}

func TestTaxonomyDroppedTableErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()

	// Dropped tables cover query check errors.
	vDrop, repoDrop := openInternalSnapshotRepo(t)
	if _, err := vDrop.DB().ExecContext(ctx, "PRAGMA foreign_keys = OFF"); err != nil {
		t.Fatal(err)
	}

	for _, tbl := range []string{"flow_types", "buckets", "merchant_groups"} {
		if _, err := vDrop.DB().ExecContext(ctx, "DROP TABLE "+tbl); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := repoDrop.DeleteFlowType(ctx, "x", "r"); err == nil {
		t.Error("expected DeleteFlowType dropped table error")
	}

	if _, err := repoDrop.DeleteBucket(ctx, "x", "r"); err == nil {
		t.Error("expected DeleteBucket dropped table error")
	}

	if _, err := repoDrop.DeleteMerchantGroup(ctx, "x", "r"); err == nil {
		t.Error("expected DeleteMerchantGroup dropped table error")
	}
}

func TestTaxonomyCreateRuleFromTxAndScanErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openInternalSnapshotRepo(t)

	// Seed a transaction with taxonomy for CreateRuleFromTransaction error branches.
	for _, q := range []string{
		`INSERT INTO raw_artifacts (sha256, source_format, schema_version, original_filename, raw_bytes, created_at) VALUES ('s1', 'json_v1', 1, 'f', '{}', 'now')`,
		`INSERT INTO import_batches (id, state, source_format, schema_version, artifact_sha256, summary_json, created_at, committed_at) VALUES ('b1', 'committed', 'json_v1', 1, 's1', '{}', 'now', 'now')`,
		`INSERT INTO accounts (id, institution, name, mask_last4, account_group, tax_bucket, rate_type, created_at, updated_at) VALUES ('a1', 'Amex', 'C', '1111', 'cash', 'taxable', 'apy', 'now', 'now')`,
		`INSERT INTO transactions (id, account_id, batch_id, posted_date, raw_description, display_description, amount_cents, flow_type_id, bucket_id, dedupe_fingerprint, overridden_fields_json, created_at, updated_at) VALUES ('tx1', 'a1', 'b1', '2026-01-01', 'C', 'C', -100, 'ft_expense', 'bkt_food', 'fp1', '[]', 'now', 'now')`,
	} {
		if _, err := v.DB().ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}

	origNewID := repo.newID
	repo.newID = func() (string, error) { return "", errors.New("rule id fail") }

	if _, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"tx1",
		"c",
		domain.MatchModeContains,
		1,
		"r",
	); err == nil {
		t.Error("expected CreateRuleFromTransaction newID error")
	}

	calls := 0
	repo.newID = func() (string, error) {
		calls++
		if calls == 1 {
			return "rule_ok_1", nil
		}

		return "", errors.New("audit id fail")
	}

	if _, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"tx1",
		"c",
		domain.MatchModeContains,
		1,
		"r",
	); err == nil {
		t.Error("expected CreateRuleFromTransaction audit error")
	}

	repo.newID = origNewID

	if _, err := v.DB().
		ExecContext(ctx, `CREATE TRIGGER blk_rule_ins BEFORE INSERT ON categorization_rules BEGIN SELECT RAISE(ABORT, 'blk'); END`); err != nil {
		t.Fatal(err)
	}

	if _, _, err := repo.CreateRuleFromTransaction(
		ctx,
		"tx1",
		"c",
		domain.MatchModeContains,
		1,
		"r",
	); err == nil {
		t.Error("expected CreateRuleFromTransaction insert trigger error")
	}

	// Scan error branches for scanFlowType, scanBucket, scanMerchantGroup, scanCategorizationRule.
	boom := errors.New("scan fail")
	checkScanErr := func(name string, cols []string, row []driver.Value, fn func(rowScanner) error) {
		db := sql.OpenDB(integrityErrConnector{
			rows: &integrityErrRows{cols: cols, data: [][]driver.Value{row}, endErr: boom},
		})

		t.Cleanup(func() { _ = db.Close() })

		if err := scanIntegrityRows(ctx, db, name, "SELECT 1", nil, fn); err == nil {
			t.Errorf("%s: expected scan error", name)
		}
	}

	checkScanErr(
		"flow_type",
		[]string{"id", "name", "b", "p"},
		[]driver.Value{nil, nil, nil, "bad"},
		func(s rowScanner) error {
			_, err := scanFlowType(s)
			return err
		},
	)
	checkScanErr(
		"bucket",
		[]string{"id", "name", "p"},
		[]driver.Value{nil, nil, "bad"},
		func(s rowScanner) error {
			_, err := scanBucket(s)
			return err
		},
	)
	checkScanErr(
		"merchant_group",
		[]string{"id", "b", "n"},
		[]driver.Value{nil, nil, nil},
		func(s rowScanner) error {
			_, err := scanMerchantGroup(s)
			return err
		},
	)
	checkScanErr(
		"rule",
		[]string{"id", "p", "pat", "m", "f", "mg", "b", "e"},
		[]driver.Value{nil, "bad", nil, nil, nil, nil, nil, "bad"},
		func(s rowScanner) error {
			_, err := scanCategorizationRule(s)
			return err
		},
	)
}
