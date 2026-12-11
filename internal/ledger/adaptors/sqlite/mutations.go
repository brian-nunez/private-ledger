package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

// EditTransactionField atomically updates one editable transaction field, pins
// that field in overridden_fields_json, and inserts a manual audit event.
func (r *Repository) EditTransactionField(
	ctx context.Context,
	txID, field, newValue, reason string,
) (domain.AuditEvent, error) {
	editField, selectErr := r.selectFieldEdit(field)
	if selectErr != nil {
		return domain.AuditEvent{}, selectErr
	}

	var event domain.AuditEvent

	err := r.withTx(ctx, "edit transaction field", func(txCtx context.Context, tx *sql.Tx) error {
		current, err := getTransactionTx(txCtx, tx, txID)
		if err != nil {
			return err
		}

		now := nowUTC()

		oldVal, err := editField(txCtx, tx, current, newValue, now)
		if err != nil {
			return err
		}

		pinned := ledger.PinField(current.OverriddenFields, field)

		if _, err = tx.ExecContext(
			txCtx,
			`UPDATE transactions SET overridden_fields_json = ?, updated_at = ? WHERE id = ?`,
			storedOverrideFields(pinned),
			now,
			txID,
		); err != nil {
			return fmt.Errorf("pin overridden field: %w", err)
		}

		event, err = r.insertAuditEventTx(txCtx, tx, domain.AuditEvent{
			ID:         "",
			EntityType: entityTransaction,
			EntityID:   txID,
			FieldName:  field,
			OldValue:   oldVal,
			NewValue:   newValue,
			Reason:     reason,
			Source:     domain.AuditSourceManual,
			BatchID:    "",
			CreatedAt:  now,
		})

		return err
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

// ResetTransactionOverride atomically unpins field from overridden_fields_json
// and inserts a manual audit event.
func (r *Repository) ResetTransactionOverride(
	ctx context.Context,
	txID, field, reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidateEditableField(field); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate field: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(
		ctx,
		"reset transaction override",
		func(txCtx context.Context, tx *sql.Tx) error {
			ev, resetErr := r.resetTransactionOverrideTx(txCtx, tx, txID, field, reason)
			if resetErr != nil {
				return resetErr
			}

			event = ev

			return nil
		},
	)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) resetTransactionOverrideTx(
	ctx context.Context,
	tx *sql.Tx,
	txID, field, reason string,
) (domain.AuditEvent, error) {
	current, err := getTransactionTx(ctx, tx, txID)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return r.resetEntityOverrideTx(
		ctx,
		tx,
		entityTransaction,
		`UPDATE transactions SET overridden_fields_json = ?, updated_at = ? WHERE id = ?`,
		txID,
		current.OverriddenFields,
		field,
		reason,
	)
}

func (r *Repository) resetEntityOverrideTx(
	ctx context.Context,
	tx *sql.Tx,
	entityType, updateSQL, entityID string,
	currentOverrides []string,
	field, reason string,
) (domain.AuditEvent, error) {
	unpinned, removed := ledger.UnpinField(currentOverrides, field)
	if !removed {
		var empty domain.AuditEvent

		return empty, nil
	}

	now := nowUTC()
	if _, err := tx.ExecContext(
		ctx,
		updateSQL,
		storedOverrideFields(unpinned),
		now,
		entityID,
	); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("reset overridden field: %w", err)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityType,
		EntityID:   entityID,
		FieldName:  field,
		OldValue:   overrideResetOld,
		NewValue:   overrideResetNew,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  now,
	})
}

// ApplyRules evaluates all enabled categorization rules in priority order
// across all transactions, skipping any field pinned in overridden_fields_json.
func (r *Repository) ApplyRules(ctx context.Context) (ledger.RuleApplyResult, error) {
	var result ledger.RuleApplyResult

	err := r.withTx(ctx, "apply rules", func(txCtx context.Context, tx *sql.Tx) error {
		res, applyErr := r.applyRulesTx(txCtx, tx, "", nowUTC())
		if applyErr != nil {
			return applyErr
		}

		result = res

		return nil
	})
	if err != nil {
		return ledger.RuleApplyResult{}, err
	}

	return result, nil
}

// SaveCategorizationRule inserts or updates a categorization rule.
func (r *Repository) SaveCategorizationRule(
	ctx context.Context,
	rule domain.CategorizationRule,
) error {
	db, err := r.db()
	if err != nil {
		return err
	}

	if !rule.MatchMode.Valid() {
		return fmt.Errorf("match_mode %q: %w", rule.MatchMode, domain.ErrInvalidEnum)
	}

	if strings.TrimSpace(rule.Pattern) == "" {
		return fmt.Errorf("rule pattern: %w", domain.ErrEmptyField)
	}

	if strings.TrimSpace(rule.FlowTypeID) == "" &&
		strings.TrimSpace(rule.MerchantGroupID) == "" &&
		strings.TrimSpace(rule.BucketID) == "" {
		return fmt.Errorf("rule requires at least one target field: %w", domain.ErrEmptyField)
	}

	if rule.ID == "" {
		rule.ID, err = r.newID()
		if err != nil {
			return fmt.Errorf("generate rule id: %w", err)
		}
	}

	const query = `
INSERT INTO categorization_rules (
	id, priority, pattern, match_mode, flow_type_id, merchant_group_id, bucket_id, enabled
) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	priority = excluded.priority,
	pattern = excluded.pattern,
	match_mode = excluded.match_mode,
	flow_type_id = excluded.flow_type_id,
	merchant_group_id = excluded.merchant_group_id,
	bucket_id = excluded.bucket_id,
	enabled = excluded.enabled`

	if _, err = db.ExecContext(
		ctx,
		query,
		rule.ID,
		rule.Priority,
		rule.Pattern,
		string(rule.MatchMode),
		nullableString(rule.FlowTypeID),
		nullableString(rule.MerchantGroupID),
		nullableString(rule.BucketID),
		boolToSQLInt(rule.Enabled),
	); err != nil {
		return fmt.Errorf("save categorization rule: %w", err)
	}

	return nil
}

// SaveMerchantGroup inserts or updates a merchant group.
func (r *Repository) SaveMerchantGroup(
	ctx context.Context,
	group domain.MerchantGroup,
) error {
	db, err := r.db()
	if err != nil {
		return err
	}

	if strings.TrimSpace(group.Name) == "" {
		return fmt.Errorf("merchant group name: %w", domain.ErrEmptyField)
	}

	if strings.TrimSpace(group.BucketID) == "" {
		group.BucketID = defaultBucketID
	}

	if group.ID == "" {
		group.ID, err = r.newID()
		if err != nil {
			return fmt.Errorf("generate merchant group id: %w", err)
		}
	}

	const query = `
INSERT INTO merchant_groups (id, bucket_id, name)
VALUES (?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	bucket_id = excluded.bucket_id,
	name = excluded.name`

	if _, err = db.ExecContext(ctx, query, group.ID, group.BucketID, group.Name); err != nil {
		return fmt.Errorf("save merchant group: %w", err)
	}

	return nil
}

func getTransactionTx(
	ctx context.Context,
	tx *sql.Tx,
	id string,
) (domain.Transaction, error) {
	const query = `
SELECT id, account_id, statement_id, batch_id, posted_date,
       raw_description, display_description, amount_cents, running_balance_cents,
       flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM transactions
WHERE id = ?`

	rec, err := scanTransaction(tx.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Transaction{}, fmt.Errorf("transaction %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get transaction %q in tx: %w", id, err)
	}

	return rec, nil
}

type transactionFieldEdit func(
	ctx context.Context, tx *sql.Tx, current domain.Transaction, newValue, now string,
) (string, error)

func (r *Repository) selectFieldEdit(field string) (transactionFieldEdit, error) {
	switch field {
	case ledger.FieldDisplayDescription:
		return editDisplayDescriptionTx, nil
	case ledger.FieldAmountCents:
		return editAmountCentsTx, nil
	case ledger.FieldFlowTypeName:
		return editFlowTypeNameTx, nil
	case ledger.FieldBucketName:
		return editBucketNameTx, nil
	case ledger.FieldMerchantGroupName:
		return r.editMerchantGroupNameTx, nil
	default:
		return nil, fmt.Errorf("validate field: field %q: %w", field, ledger.ErrInvalidField)
	}
}

func editDisplayDescriptionTx(
	ctx context.Context,
	tx *sql.Tx,
	current domain.Transaction,
	newValue, now string,
) (string, error) {
	if strings.TrimSpace(newValue) == "" {
		return "", fmt.Errorf("display_description: %w", domain.ErrEmptyField)
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE transactions SET display_description = ?, updated_at = ? WHERE id = ?`,
		newValue,
		now,
		current.ID,
	); err != nil {
		return "", fmt.Errorf("update display_description: %w", err)
	}

	return current.DisplayDescription, nil
}

func editAmountCentsTx(
	ctx context.Context,
	tx *sql.Tx,
	current domain.Transaction,
	newValue, now string,
) (string, error) {
	parsed, err := strconv.ParseInt(strings.TrimSpace(newValue), decimalBase, bitSize64)
	if err != nil {
		return "", fmt.Errorf("amount_cents %q: %w", newValue, domain.ErrInvalidMoney)
	}

	if _, err = tx.ExecContext(
		ctx,
		`UPDATE transactions SET amount_cents = ?, updated_at = ? WHERE id = ?`,
		parsed,
		now,
		current.ID,
	); err != nil {
		return "", fmt.Errorf("update amount_cents: %w", err)
	}

	return strconv.FormatInt(int64(current.Amount), decimalBase), nil
}

func editFlowTypeNameTx(
	ctx context.Context,
	tx *sql.Tx,
	current domain.Transaction,
	newValue, now string,
) (string, error) {
	oldName, err := lookupNameByIDTx(ctx, tx, flowTypeLookup, current.FlowTypeID)
	if err != nil {
		return "", err
	}

	newID, err := lookupIDByNameTx(ctx, tx, flowTypeLookup, newValue)
	if err != nil {
		return "", err
	}

	if _, err = tx.ExecContext(
		ctx,
		`UPDATE transactions SET flow_type_id = ?, updated_at = ? WHERE id = ?`,
		newID,
		now,
		current.ID,
	); err != nil {
		return "", fmt.Errorf("update flow_type_id: %w", err)
	}

	return oldName, nil
}

func editBucketNameTx(
	ctx context.Context,
	tx *sql.Tx,
	current domain.Transaction,
	newValue, now string,
) (string, error) {
	oldName, err := lookupNameByIDTx(ctx, tx, bucketLookup, current.BucketID)
	if err != nil {
		return "", err
	}

	newID, err := lookupIDByNameTx(ctx, tx, bucketLookup, newValue)
	if err != nil {
		return "", err
	}

	if _, err = tx.ExecContext(
		ctx,
		`UPDATE transactions SET bucket_id = ?, updated_at = ? WHERE id = ?`,
		newID,
		now,
		current.ID,
	); err != nil {
		return "", fmt.Errorf("update bucket_id: %w", err)
	}

	return oldName, nil
}

func (r *Repository) editMerchantGroupNameTx(
	ctx context.Context,
	tx *sql.Tx,
	current domain.Transaction,
	newValue, now string,
) (string, error) {
	if strings.TrimSpace(newValue) == "" {
		return "", fmt.Errorf("merchant_group_name: %w", domain.ErrEmptyField)
	}

	oldName, err := lookupNameByIDTx(ctx, tx, merchantGroupLookup, current.MerchantGroupID)
	if err != nil {
		return "", err
	}

	newID, err := r.resolveOrCreateMerchantGroupTx(ctx, tx, newValue, current.BucketID)
	if err != nil {
		return "", err
	}

	if _, err = tx.ExecContext(
		ctx,
		`UPDATE transactions SET merchant_group_id = ?, updated_at = ? WHERE id = ?`,
		newID,
		now,
		current.ID,
	); err != nil {
		return "", fmt.Errorf("update merchant_group_id: %w", err)
	}

	return oldName, nil
}

func (r *Repository) applyRulesTx(
	ctx context.Context,
	tx *sql.Tx,
	batchFilter string,
	now string,
) (ledger.RuleApplyResult, error) {
	rules, err := listEnabledRulesTx(ctx, tx)
	if err != nil {
		return ledger.RuleApplyResult{}, err
	}

	if len(rules) == 0 {
		return ledger.RuleApplyResult{UpdatedCount: 0, Events: nil}, nil
	}

	txs, err := listTransactionsForRulesTx(ctx, tx, batchFilter)
	if err != nil {
		return ledger.RuleApplyResult{}, err
	}

	var result ledger.RuleApplyResult

	for _, item := range txs {
		matched, ok := firstMatchingRule(rules, item.RawDescription, item.DisplayDescription)
		if !ok {
			continue
		}

		updated, events, applyErr := r.applyRuleToTransactionTx(ctx, tx, item, matched, now)
		if applyErr != nil {
			return ledger.RuleApplyResult{}, applyErr
		}

		if updated {
			result.UpdatedCount++
			result.Events = append(result.Events, events...)
		}
	}

	return result, nil
}

func listEnabledRulesTx(ctx context.Context, tx *sql.Tx) ([]domain.CategorizationRule, error) {
	const query = `
SELECT id, priority, pattern, match_mode, flow_type_id, merchant_group_id, bucket_id
FROM categorization_rules
WHERE enabled = 1
ORDER BY priority ASC, id ASC`

	rows, err := tx.QueryContext(ctx, query)
	if err != nil {
		return nil, fmt.Errorf("query categorization rules: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var rules []domain.CategorizationRule

	for rows.Next() {
		var (
			rule     domain.CategorizationRule
			modeRaw  string
			flowID   sql.NullString
			groupID  sql.NullString
			bucketID sql.NullString
		)

		if scanErr := rows.Scan(
			&rule.ID,
			&rule.Priority,
			&rule.Pattern,
			&modeRaw,
			&flowID,
			&groupID,
			&bucketID,
		); scanErr != nil {
			return nil, fmt.Errorf("scan categorization rule: %w", scanErr)
		}

		rule.MatchMode = domain.MatchMode(modeRaw)
		rule.FlowTypeID = flowID.String
		rule.MerchantGroupID = groupID.String
		rule.BucketID = bucketID.String
		rule.Enabled = true
		rules = append(rules, rule)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate categorization rules: %w", err)
	}

	return rules, nil
}

func listTransactionsForRulesTx(
	ctx context.Context,
	tx *sql.Tx,
	batchFilter string,
) ([]domain.Transaction, error) {
	query := `
SELECT id, account_id, statement_id, batch_id, posted_date,
       raw_description, display_description, amount_cents, running_balance_cents,
       flow_type_id, merchant_group_id, bucket_id, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM transactions`

	var args []any

	if strings.TrimSpace(batchFilter) != "" {
		query += " WHERE batch_id = ?"

		args = append(args, batchFilter)
	}

	query += " ORDER BY posted_date ASC, id ASC"

	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query transactions for rules: %w", err)
	}

	defer func() { _ = rows.Close() }()

	var out []domain.Transaction

	for rows.Next() {
		rec, scanErr := scanTransaction(rows)
		if scanErr != nil {
			return nil, scanErr
		}

		out = append(out, rec)
	}

	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate transactions for rules: %w", err)
	}

	return out, nil
}

func firstMatchingRule(
	rules []domain.CategorizationRule,
	rawDesc, displayDesc string,
) (domain.CategorizationRule, bool) {
	for _, rule := range rules {
		if ledger.MatchRule(rule.MatchMode, rule.Pattern, rawDesc) ||
			ledger.MatchRule(rule.MatchMode, rule.Pattern, displayDesc) {
			return rule, true
		}
	}

	var zero domain.CategorizationRule

	return zero, false
}

func (r *Repository) applyRuleToTransactionTx(
	ctx context.Context,
	tx *sql.Tx,
	item domain.Transaction,
	rule domain.CategorizationRule,
	now string,
) (bool, []domain.AuditEvent, error) {
	newFlow, newGroup, newBucket, events := computeRuleChanges(item, rule, now)
	if len(events) == 0 {
		return false, nil, nil
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE transactions
		 SET flow_type_id = ?, merchant_group_id = ?, bucket_id = ?, updated_at = ?
		 WHERE id = ?`,
		nullableString(newFlow),
		nullableString(newGroup),
		nullableString(newBucket),
		now,
		item.ID,
	); err != nil {
		return false, nil, fmt.Errorf("apply rule update to transaction %q: %w", item.ID, err)
	}

	persisted := make([]domain.AuditEvent, 0, len(events))
	for _, ev := range events {
		saved, err := r.insertAuditEventTx(ctx, tx, ev)
		if err != nil {
			return false, nil, err
		}

		persisted = append(persisted, saved)
	}

	return true, persisted, nil
}

func computeRuleChanges(
	item domain.Transaction,
	rule domain.CategorizationRule,
	now string,
) (string, string, string, []domain.AuditEvent) {
	newFlow := item.FlowTypeID
	newGroup := item.MerchantGroupID
	newBucket := item.BucketID

	var events []domain.AuditEvent

	if rule.FlowTypeID != "" &&
		!ledger.IsFieldOverridden(item.OverriddenFields, ledger.FieldFlowTypeName) &&
		item.FlowTypeID != rule.FlowTypeID {
		newFlow = rule.FlowTypeID
		events = append(events, newRuleAuditEvent(
			item.ID, ledger.FieldFlowTypeName, item.FlowTypeID, newFlow, rule.ID, now,
		))
	}

	if rule.MerchantGroupID != "" &&
		!ledger.IsFieldOverridden(item.OverriddenFields, ledger.FieldMerchantGroupName) &&
		item.MerchantGroupID != rule.MerchantGroupID {
		newGroup = rule.MerchantGroupID
		events = append(events, newRuleAuditEvent(
			item.ID, ledger.FieldMerchantGroupName, item.MerchantGroupID, newGroup, rule.ID, now,
		))
	}

	if rule.BucketID != "" &&
		!ledger.IsFieldOverridden(item.OverriddenFields, ledger.FieldBucketName) &&
		item.BucketID != rule.BucketID {
		newBucket = rule.BucketID
		events = append(events, newRuleAuditEvent(
			item.ID, ledger.FieldBucketName, item.BucketID, newBucket, rule.ID, now,
		))
	}

	return newFlow, newGroup, newBucket, events
}

func newRuleAuditEvent(
	txID, field, oldVal, newVal, ruleID, now string,
) domain.AuditEvent {
	return domain.AuditEvent{
		ID:         "",
		EntityType: entityTransaction,
		EntityID:   txID,
		FieldName:  field,
		OldValue:   oldVal,
		NewValue:   newVal,
		Reason:     "rule:" + ruleID,
		Source:     domain.AuditSourceRule,
		BatchID:    "",
		CreatedAt:  now,
	}
}

type categoryLookup struct {
	table    string
	idByName string
	nameByID string
}

var (
	flowTypeLookup = categoryLookup{
		table:    "flow_types",
		idByName: "SELECT id FROM flow_types WHERE LOWER(name) = LOWER(?)",
		nameByID: "SELECT name FROM flow_types WHERE id = ?",
	}
	bucketLookup = categoryLookup{
		table:    "buckets",
		idByName: "SELECT id FROM buckets WHERE LOWER(name) = LOWER(?)",
		nameByID: "SELECT name FROM buckets WHERE id = ?",
	}
	merchantGroupLookup = categoryLookup{
		table:    "merchant_groups",
		idByName: "SELECT id FROM merchant_groups WHERE LOWER(name) = LOWER(?)",
		nameByID: "SELECT name FROM merchant_groups WHERE id = ?",
	}
)

func lookupIDByNameTx(
	ctx context.Context,
	tx *sql.Tx,
	lookup categoryLookup,
	name string,
) (string, error) {
	var id string

	err := tx.QueryRowContext(ctx, lookup.idByName, strings.TrimSpace(name)).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%s %q: %w", lookup.table, name, domain.ErrNotFound)
	}

	if err != nil {
		return "", fmt.Errorf("lookup %s by name: %w", lookup.table, err)
	}

	return id, nil
}

func lookupNameByIDTx(
	ctx context.Context,
	tx *sql.Tx,
	lookup categoryLookup,
	id string,
) (string, error) {
	if strings.TrimSpace(id) == "" {
		return "", nil
	}

	var name string

	err := tx.QueryRowContext(ctx, lookup.nameByID, id).Scan(&name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("lookup %s name by id: %w", lookup.table, err)
	}

	return name, nil
}

func (r *Repository) resolveOrCreateMerchantGroupTx(
	ctx context.Context,
	tx *sql.Tx,
	name, bucketID string,
) (string, error) {
	trimmed := strings.TrimSpace(name)

	existingID, err := lookupIDByNameTx(ctx, tx, merchantGroupLookup, trimmed)
	if err == nil {
		return existingID, nil
	}

	if !errors.Is(err, domain.ErrNotFound) {
		return "", err
	}

	id, err := r.newID()
	if err != nil {
		return "", fmt.Errorf("generate merchant group id: %w", err)
	}

	targetBucket := strings.TrimSpace(bucketID)
	if targetBucket == "" {
		targetBucket = defaultBucketID
	}

	if _, err = tx.ExecContext(
		ctx,
		`INSERT INTO merchant_groups (id, bucket_id, name) VALUES (?, ?, ?)`,
		id,
		targetBucket,
		trimmed,
	); err != nil {
		return "", fmt.Errorf("create merchant group %q: %w", trimmed, err)
	}

	return id, nil
}

func resolveOptionalFlowTypeIDTx(ctx context.Context, tx *sql.Tx, hint string) (string, error) {
	trimmed := strings.TrimSpace(hint)
	if trimmed == "" {
		return "", nil
	}

	var id string

	err := tx.QueryRowContext(
		ctx,
		`SELECT id FROM flow_types WHERE id = ? OR LOWER(name) = LOWER(?) LIMIT 1`,
		trimmed,
		trimmed,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("resolve flow type %q: %w", trimmed, err)
	}

	return id, nil
}

func resolveOptionalBucketIDTx(ctx context.Context, tx *sql.Tx, hint string) (string, error) {
	trimmed := strings.TrimSpace(hint)
	if trimmed == "" {
		return "", nil
	}

	var id string

	err := tx.QueryRowContext(
		ctx,
		`SELECT id FROM buckets WHERE id = ? OR LOWER(name) = LOWER(?) LIMIT 1`,
		trimmed,
		trimmed,
	).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}

	if err != nil {
		return "", fmt.Errorf("resolve bucket %q: %w", trimmed, err)
	}

	return id, nil
}

func (r *Repository) resolveOptionalMerchantGroupIDTx(
	ctx context.Context,
	tx *sql.Tx,
	hint, bucketID string,
) (string, error) {
	trimmed := strings.TrimSpace(hint)
	if trimmed == "" {
		return "", nil
	}

	var id string

	err := tx.QueryRowContext(
		ctx,
		`SELECT id FROM merchant_groups WHERE id = ? OR LOWER(name) = LOWER(?) LIMIT 1`,
		trimmed,
		trimmed,
	).Scan(&id)
	if err == nil {
		return id, nil
	}

	if !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("resolve merchant group %q: %w", trimmed, err)
	}

	return r.resolveOrCreateMerchantGroupTx(ctx, tx, trimmed, bucketID)
}
