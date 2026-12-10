package sqlite_test

import (
	"errors"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/ledger/adaptors/sqlite"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

func TestEditTransactionFieldRejectsInvalidValues(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")
	tests := []struct {
		field string
		value string
		want  error
	}{
		{"raw_description", "edited", ledger.ErrInvalidField},
		{ledger.FieldDisplayDescription, " ", domain.ErrEmptyField},
		{ledger.FieldMerchantGroupName, " ", domain.ErrEmptyField},
		{ledger.FieldAmountCents, "1.25", domain.ErrInvalidMoney},
		{ledger.FieldFlowTypeName, "unknown", domain.ErrNotFound},
		{ledger.FieldBucketName, "unknown", domain.ErrNotFound},
	}

	for _, tc := range tests {
		t.Run(tc.field, func(t *testing.T) {
			t.Parallel()

			event, err := repo.EditTransactionField(t.Context(), id, tc.field, tc.value, "")
			if !errors.Is(err, tc.want) || event.ID != "" {
				t.Fatalf("edit = %+v, %v, want %v", event, err, tc.want)
			}
		})
	}
}

func TestTransactionMutationsRejectMissingRecords(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)

	_, err := repo.EditTransactionField(
		t.Context(), "missing", ledger.FieldAmountCents, "1", "correction",
	)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("edit missing transaction = %v, want ErrNotFound", err)
	}

	_, err = repo.ResetTransactionOverride(t.Context(), "missing", ledger.FieldAmountCents, "")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("reset missing transaction = %v, want ErrNotFound", err)
	}

	_, err = repo.ResetTransactionOverride(t.Context(), "missing", "raw_description", "")
	if !errors.Is(err, ledger.ErrInvalidField) {
		t.Fatalf("reset immutable field = %v, want ErrInvalidField", err)
	}
}

func TestEditTransactionFieldRollsBackOnSQLiteFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		field string
		value string
		sql   string
		want  string
	}{
		{
			ledger.FieldDisplayDescription,
			"Clarify",
			"UPDATE OF display_description ON transactions",
			"update display_description",
		},
		{
			ledger.FieldAmountCents, "1", "UPDATE OF amount_cents ON transactions",
			"update amount_cents",
		},
		{
			ledger.FieldFlowTypeName, "Transfer", "UPDATE OF flow_type_id ON transactions",
			"update flow_type_id",
		},
		{
			ledger.FieldBucketName, "Travel", "UPDATE OF bucket_id ON transactions",
			"update bucket_id",
		},
		{
			ledger.FieldMerchantGroupName,
			"New Group",
			"UPDATE OF merchant_group_id ON transactions",
			"update merchant_group_id",
		},
		{
			ledger.FieldMerchantGroupName, "New Group", "INSERT ON merchant_groups",
			"create merchant group",
		},
		{
			ledger.FieldAmountCents, "1", "UPDATE OF overridden_fields_json ON transactions",
			"pin overridden field",
		},
		{ledger.FieldAmountCents, "1", "INSERT ON audit_events", "insert audit event"},
	}

	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			id := commitSampleStatement(t, repo, "batch", "sha")
			execWriteFixture(t, vault, "CREATE TRIGGER reject_edit BEFORE "+tc.sql+
				" BEGIN SELECT RAISE(ABORT, 'rejected'); END")

			_, err := repo.EditTransactionField(t.Context(), id, tc.field, tc.value, "correction")
			requireWriteError(t, err, tc.want)
			assertOriginalTransaction(t, repo, id)
		})
	}
}

func assertOriginalTransaction(t *testing.T, repo *sqlite.Repository, id string) {
	t.Helper()

	tx, err := repo.GetTransaction(t.Context(), id)
	if err != nil {
		t.Fatalf("load original transaction: %v", err)
	}

	if tx.Amount != -18460 || tx.DisplayDescription != "WHOLE FOODS MKT #10421" ||
		tx.FlowTypeID != "ft_expense" || tx.BucketID != "bkt_food" || len(tx.OverriddenFields) != 0 {
		t.Fatalf("transaction changed after failed edit: %+v", tx)
	}
}

func TestResetOverridePreservesPinOnFailure(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")
	mustEditField(t, repo, id, ledger.FieldAmountCents, "-18400", "correction")
	execWriteFixture(t, vault, `CREATE TRIGGER reject_reset BEFORE UPDATE OF overridden_fields_json
		ON transactions BEGIN SELECT RAISE(ABORT, 'reset rejected'); END`)

	_, err := repo.ResetTransactionOverride(t.Context(), id, ledger.FieldAmountCents, "")
	requireWriteError(t, err, "reset overridden field")

	tx, err := repo.GetTransaction(t.Context(), id)
	if err != nil || !ledger.IsFieldOverridden(tx.OverriddenFields, ledger.FieldAmountCents) {
		t.Fatalf("override lost after failed reset: %+v, %v", tx, err)
	}
}

func TestManualEditResolvesExistingMerchantGroup(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")

	group := domain.MerchantGroup{Name: "Groceries"}
	if err := repo.SaveMerchantGroup(t.Context(), group); err != nil {
		t.Fatalf("save merchant group: %v", err)
	}

	event, err := repo.EditTransactionField(
		t.Context(), id, ledger.FieldMerchantGroupName, " groceries ", "normalize",
	)
	if err != nil || event.OldValue != "Whole Foods" {
		t.Fatalf("edit merchant group: %+v, %v", event, err)
	}

	event, err = repo.EditTransactionField(
		t.Context(), id, ledger.FieldMerchantGroupName, "Groceries", "reuse",
	)
	if err != nil || event.OldValue != "Groceries" {
		t.Fatalf("reuse merchant group: %+v, %v", event, err)
	}
}

func writeRule() domain.CategorizationRule {
	return domain.CategorizationRule{
		Pattern: "whole foods", MatchMode: domain.MatchModeContains, Enabled: true,
		FlowTypeID: "ft_transfer", BucketID: "bkt_travel",
	}
}

func TestSaveCategorizationRuleValidatesAndPropagatesSQLiteErrors(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	invalidMode := writeRule()
	invalidMode.MatchMode = "invalid"
	invalidPattern := writeRule()
	invalidPattern.Pattern = " "
	badTarget := writeRule()
	badTarget.BucketID = "missing"

	if err := repo.SaveCategorizationRule(
		t.Context(),
		invalidMode,
	); !errors.Is(
		err,
		domain.ErrInvalidEnum,
	) {
		t.Fatalf("save rule with invalid mode: %v", err)
	}

	if err := repo.SaveCategorizationRule(
		t.Context(),
		invalidPattern,
	); !errors.Is(
		err,
		domain.ErrEmptyField,
	) {
		t.Fatalf("save rule with empty pattern: %v", err)
	}

	requireWriteError(
		t,
		repo.SaveCategorizationRule(t.Context(), badTarget),
		"save categorization rule",
	)

	if err := vault.Close(); err != nil {
		t.Fatalf("close vault: %v", err)
	}

	if err := repo.SaveCategorizationRule(
		t.Context(),
		writeRule(),
	); !errors.Is(
		err,
		sqlitevault.ErrVaultNotOpen,
	) {
		t.Fatalf("save rule in closed vault: %v", err)
	}
}

func TestSaveMerchantGroupValidatesAndPropagatesSQLiteErrors(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	emptyName := domain.MerchantGroup{Name: " "}
	badTarget := domain.MerchantGroup{Name: "Unknown", BucketID: "missing"}

	if err := repo.SaveMerchantGroup(
		t.Context(),
		emptyName,
	); !errors.Is(
		err,
		domain.ErrEmptyField,
	) {
		t.Fatalf("save group with empty name: %v", err)
	}

	requireWriteError(t, repo.SaveMerchantGroup(t.Context(), badTarget), "save merchant group")

	if err := vault.Close(); err != nil {
		t.Fatalf("close vault: %v", err)
	}

	if err := repo.SaveMerchantGroup(
		t.Context(),
		badTarget,
	); !errors.Is(
		err,
		sqlitevault.ErrVaultNotOpen,
	) {
		t.Fatalf("save group in closed vault: %v", err)
	}
}

func TestRulesMatchDisplayDescriptionAndAreIdempotent(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")

	mustEditField(t, repo, id, ledger.FieldDisplayDescription, "Paris groceries", "clarify")

	rule := writeRule()
	rule.Pattern = "paris"

	if err := repo.SaveCategorizationRule(t.Context(), rule); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	applyRulesAndCheckCount(t, repo, 1, 2)
	applyRulesAndCheckCount(t, repo, 0, 0)

	tx, err := repo.GetTransaction(t.Context(), id)
	if err != nil || tx.FlowTypeID != rule.FlowTypeID || tx.BucketID != rule.BucketID {
		t.Fatalf("rule did not categorize transaction: %+v, %v", tx, err)
	}
}

func applyRulesAndCheckCount(t *testing.T, repo *sqlite.Repository, updated, audits int) {
	t.Helper()

	result, err := repo.ApplyRules(t.Context())
	if err != nil || result.UpdatedCount != updated || len(result.Events) != audits {
		t.Fatalf(
			"apply rules = %+v, %v, want %d updates and %d audits",
			result,
			err,
			updated,
			audits,
		)
	}
}

func TestRulesSkipUnmatchedTransactions(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	commitSampleStatement(t, repo, "batch", "sha")

	rule := writeRule()
	rule.Pattern = "unmatched"

	if err := repo.SaveCategorizationRule(t.Context(), rule); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	applyRulesAndCheckCount(t, repo, 0, 0)
}

func TestApplyRulesRollsBackOnFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		sql  string
		want string
	}{
		{
			"rules query", "ALTER TABLE categorization_rules RENAME TO unavailable_rules",
			"query categorization rules",
		},
		{
			"transaction query", "ALTER TABLE transactions RENAME TO unavailable_transactions",
			"query transactions for rules",
		},
		{
			"transaction scan", "UPDATE transactions SET overridden_fields_json = 'invalid'",
			"unmarshal overridden fields",
		},
		{"transaction update", `CREATE TRIGGER reject_rule BEFORE UPDATE ON transactions
			BEGIN SELECT RAISE(ABORT, 'rejected'); END`, "apply rule update"},
		{"audit insert", `CREATE TRIGGER reject_rule BEFORE INSERT ON audit_events
			BEGIN SELECT RAISE(ABORT, 'rejected'); END`, "insert audit event"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			id := commitSampleStatement(t, repo, "batch", "sha")

			if err := repo.SaveCategorizationRule(t.Context(), writeRule()); err != nil {
				t.Fatalf("save rule: %v", err)
			}

			execWriteFixture(t, vault, tc.sql)

			result, err := repo.ApplyRules(t.Context())
			requireWriteError(t, err, tc.want)

			if result.UpdatedCount != 0 || len(result.Events) != 0 {
				t.Fatalf("apply rules returned partial results: %+v", result)
			}

			if tc.name == "audit insert" || tc.name == "transaction update" {
				assertOriginalTransaction(t, repo, id)
			}
		})
	}
}

func TestEditFieldFailsOnCorruptedTransaction(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")
	execWriteFixture(t, vault, "UPDATE transactions SET overridden_fields_json = 'invalid'")

	_, err := repo.EditTransactionField(t.Context(), id, ledger.FieldAmountCents, "300", "")
	requireWriteError(t, err, "unmarshal overridden fields")
}

func TestCategorizationWritesPreserveStateOnIDFailure(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		call func(*testing.T, *sqlite.Repository) error
	}{
		{"save rule", func(t *testing.T, repo *sqlite.Repository) error {
			t.Helper()

			failReadEntropy(repo, 0)

			return repo.SaveCategorizationRule(t.Context(), writeRule())
		}},
		{"save merchant group", func(t *testing.T, repo *sqlite.Repository) error {
			t.Helper()

			failReadEntropy(repo, 0)

			return repo.SaveMerchantGroup(t.Context(), domain.MerchantGroup{Name: "Groceries"})
		}},
		{"edit merchant group", func(t *testing.T, repo *sqlite.Repository) error {
			t.Helper()

			id := commitSampleStatement(t, repo, "batch", "sha")

			failReadEntropy(repo, 0)

			_, err := repo.EditTransactionField(
				t.Context(), id, ledger.FieldMerchantGroupName, "New Group", "reclassify",
			)

			assertOriginalTransaction(t, repo, id)

			return err
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			repo, _ := openWriteRepo(t)

			if err := tc.call(t, repo); !errors.Is(err, errReadEntropy) {
				t.Fatalf("write after ID failure = %v, want entropy error", err)
			}
		})
	}
}

func TestTransactionEditPreservesLookupErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		table string
		field string
		value string
		clear string
		want  string
	}{
		{"flow_types", ledger.FieldFlowTypeName, "Transfer", "", "lookup flow_types name by id"},
		{"buckets", ledger.FieldBucketName, "Travel", "", "lookup buckets name by id"},
		{
			"merchant_groups", ledger.FieldMerchantGroupName, "Groceries", "",
			"lookup merchant_groups name by id",
		},
		{
			"flow_types", ledger.FieldFlowTypeName, "Transfer",
			"UPDATE transactions SET flow_type_id = NULL", "lookup flow_types by name",
		},
		{
			"merchant_groups", ledger.FieldMerchantGroupName, "Groceries",
			"UPDATE transactions SET merchant_group_id = NULL", "lookup merchant_groups by name",
		},
	}

	for _, tc := range tests {
		t.Run(tc.want, func(t *testing.T) {
			t.Parallel()

			repo, vault := openWriteRepo(t)
			id := commitSampleStatement(t, repo, "batch", "sha")

			if tc.clear != "" {
				execWriteFixture(t, vault, tc.clear)
			}

			execWriteFixture(t, vault, "ALTER TABLE "+tc.table+" RENAME TO unavailable_categories")

			_, err := repo.EditTransactionField(t.Context(), id, tc.field, tc.value, "correction")
			requireWriteError(t, err, tc.want)
		})
	}
}

func TestEditMerchantGroupDefaultsToOtherBucket(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")

	execWriteFixture(t, vault, "UPDATE transactions SET bucket_id = NULL, merchant_group_id = NULL")

	event, err := repo.EditTransactionField(
		t.Context(), id, ledger.FieldMerchantGroupName, "  Groceries  ", "correction",
	)
	if err != nil || event.OldValue != "" {
		t.Fatalf("edit unassigned merchant group: %+v, %v", event, err)
	}

	var name, bucket string

	err = vault.DB().QueryRowContext(t.Context(), `
SELECT merchant_groups.name, merchant_groups.bucket_id
FROM transactions JOIN merchant_groups ON transactions.merchant_group_id = merchant_groups.id
WHERE transactions.id = ?`, id).Scan(&name, &bucket)
	if err != nil || name != "Groceries" || bucket != "bkt_other" {
		t.Fatalf("merchant group = %q, %q, %v, want Groceries in bkt_other", name, bucket, err)
	}
}

func TestApplyRulesChangesMerchantGroupAndRespectsItsPin(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")
	group := domain.MerchantGroup{ID: "mg_groceries", Name: "Groceries"}

	if err := repo.SaveMerchantGroup(t.Context(), group); err != nil {
		t.Fatalf("save target group: %v", err)
	}

	rule := writeRule()
	rule.MerchantGroupID = group.ID

	if err := repo.SaveCategorizationRule(t.Context(), rule); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	applyRulesAndCheckCount(t, repo, 1, 3)
	applyRulesAndCheckCount(t, repo, 0, 0)

	mustEditField(t, repo, id, ledger.FieldMerchantGroupName, "Whole Foods", "manual")

	applyRulesAndCheckCount(t, repo, 0, 0)

	tx, err := repo.GetTransaction(t.Context(), id)
	if err != nil || tx.MerchantGroupID == group.ID ||
		!ledger.IsFieldOverridden(tx.OverriddenFields, ledger.FieldMerchantGroupName) {
		t.Fatalf("rule touched pinned merchant group: %+v, %v", tx, err)
	}
}

func TestApplyRulesRejectsInvalidRulePriority(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	if err := repo.SaveCategorizationRule(t.Context(), writeRule()); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	execWriteFixture(t, vault, "UPDATE categorization_rules SET priority = 'bad priority'")

	_, err := repo.ApplyRules(t.Context())
	requireWriteError(t, err, "scan categorization rule")
}

func TestApplyRulesReportsErrorAfterFirstRule(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	execWriteFixture(t, vault, `
INSERT INTO categorization_rules (id, priority, pattern, match_mode)
VALUES ('first', 1, 'match', 'exact'), ('later', 2, 'match', 'exact');
CREATE INDEX rule_order_test ON categorization_rules (enabled, priority, id);
ALTER TABLE categorization_rules RENAME TO saved_rules;
CREATE VIEW categorization_rules AS
SELECT id, priority, match_mode, flow_type_id, merchant_group_id, bucket_id, enabled,
       CASE id WHEN 'later' THEN abs(-9223372036854775808) ELSE pattern END AS pattern
FROM saved_rules;
`)

	result, err := repo.ApplyRules(t.Context())
	requireWriteError(t, err, "iterate categorization rules")

	if result.UpdatedCount != 0 || len(result.Events) != 0 {
		t.Fatalf("apply rules returned partial results: %+v", result)
	}
}

func TestApplyRulesReportsErrorAfterFirstTransaction(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	commitSampleStatement(t, repo, "batch", "sha")

	if err := repo.SaveCategorizationRule(t.Context(), writeRule()); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	execWriteFixture(t, vault, `
INSERT INTO transactions (id, account_id, batch_id, posted_date, raw_description,
                          display_description, amount_cents, dedupe_fingerprint, created_at, updated_at)
SELECT 'later', account_id, batch_id, '2026-11-27', 'later', 'later', 0, 'later', '', ''
FROM transactions LIMIT 1;
CREATE INDEX transaction_order_test ON transactions (posted_date, id);
ALTER TABLE transactions RENAME TO saved_transactions;
CREATE VIEW transactions AS
SELECT id, account_id, statement_id, batch_id, posted_date, raw_description, display_description,
       CASE id WHEN 'later' THEN abs(-9223372036854775808) ELSE amount_cents END AS amount_cents,
       running_balance_cents, flow_type_id, merchant_group_id, bucket_id,
       dedupe_fingerprint, overridden_fields_json, created_at, updated_at
FROM saved_transactions;
`)

	result, err := repo.ApplyRules(t.Context())
	requireWriteError(t, err, "iterate transactions for rules")

	if result.UpdatedCount != 0 || len(result.Events) != 0 {
		t.Fatalf("apply rules returned partial results: %+v", result)
	}
}

func TestCommitStatementAppliesRulesOnlyToItsOwnTransactions(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	existing := commitSampleStatement(t, repo, "previous", "previous-sha")

	if err := repo.SaveCategorizationRule(t.Context(), writeRule()); err != nil {
		t.Fatalf("save rule: %v", err)
	}

	stageAndVerifyBatchHelper(t, repo, "current", "current-sha")
	stmt, entries := writeStatement(t)
	entries[0].RawDescription = "Whole Foods Downtown"

	added, events, err := repo.CommitStatement(
		t.Context(),
		"current",
		writeAccount(),
		stmt,
		entries,
	)
	if err != nil || added != 1 || len(events) != 2 {
		t.Fatalf(
			"commit = (%d, %v, %v), want one transaction and two audit events",
			added,
			events,
			err,
		)
	}

	assertOriginalTransaction(t, repo, existing)
}

func TestEditFieldHandlesMissingPreviousCategory(t *testing.T) {
	t.Parallel()

	repo, vault := openWriteRepo(t)
	id := commitSampleStatement(t, repo, "batch", "sha")

	execWriteFixture(t, vault, `
PRAGMA foreign_keys = OFF;
UPDATE transactions SET flow_type_id = 'removed_category';
PRAGMA foreign_keys = ON;
`)

	event, err := repo.EditTransactionField(
		t.Context(),
		id,
		ledger.FieldFlowTypeName,
		"Transfer",
		"",
	)
	if err != nil || event.OldValue != "" || event.NewValue != "Transfer" {
		t.Fatalf("edit with missing old category = (%+v, %v)", event, err)
	}
}

func TestCommitStatementResolvesOptionalCategoryHints(t *testing.T) {
	t.Parallel()

	repo, _ := openWriteRepo(t)
	group := domain.MerchantGroup{ID: "mg_groceries", Name: "Groceries"}

	if err := repo.SaveMerchantGroup(t.Context(), group); err != nil {
		t.Fatalf("save group: %v", err)
	}

	stageAndVerifyBatchHelper(t, repo, "batch", "sha")
	stmt, entries := writeStatement(t)
	entries[0].FlowTypeID = "unused-flow"
	entries[0].BucketID = "unused-bucket"
	entries[0].MerchantGroupID = " groceries "

	added, _, err := repo.CommitStatement(t.Context(), "batch", writeAccount(), stmt, entries)
	if err != nil || added != 1 {
		t.Fatalf("commit = (%d, %v), want one transaction", added, err)
	}

	txs, err := repo.ListTransactions(t.Context(), ledger.TransactionFilter{BatchID: "batch"})
	if err != nil || len(txs) != 1 {
		t.Fatalf("list transactions = (%v, %v), want one transaction", txs, err)
	}

	tx := txs[0]
	if tx.FlowTypeID != "" || tx.BucketID != "" || tx.MerchantGroupID != group.ID {
		t.Fatalf("unexpected optional categories: %+v", tx)
	}
}
