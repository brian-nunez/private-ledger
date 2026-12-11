package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

const (
	entityFlowType           = "flow_type"
	entityBucket             = "bucket"
	entityMerchantGroup      = "merchant_group"
	entityCategorizationRule = "categorization_rule"
)

// ListFlowTypes returns all flow types ordered by name.
func (r *Repository) ListFlowTypes(ctx context.Context) ([]domain.FlowType, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `SELECT id, name, behavior, is_preset FROM flow_types ORDER BY name ASC, id ASC`

	return readRows(ctx, db, "flow types", query, scanFlowType)
}

func scanFlowType(s rowScanner) (domain.FlowType, error) {
	var (
		ft       domain.FlowType
		behavior string
		isPreset int
	)

	if err := s.Scan(&ft.ID, &ft.Name, &behavior, &isPreset); err != nil {
		return domain.FlowType{}, fmt.Errorf("scan flow type: %w", err)
	}

	ft.Behavior = domain.FlowBehavior(behavior)
	ft.IsPreset = isPreset == sqlBoolTrue

	return ft, nil
}

// SaveFlowType persists a custom flow type (is_preset = 0) and records a
// manual audit event.
func (r *Repository) SaveFlowType(
	ctx context.Context,
	ft domain.FlowType,
	reason string,
) (domain.FlowType, domain.AuditEvent, error) {
	if strings.TrimSpace(ft.Name) == "" {
		return domain.FlowType{}, domain.AuditEvent{}, fmt.Errorf(
			"flow type name: %w",
			domain.ErrEmptyField,
		)
	}

	if !ft.Behavior.Valid() {
		return domain.FlowType{}, domain.AuditEvent{}, fmt.Errorf(
			"flow type behavior %q: %w",
			ft.Behavior,
			domain.ErrInvalidEnum,
		)
	}

	var (
		saved domain.FlowType
		event domain.AuditEvent
	)

	err := r.withTx(ctx, "save flow type", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		saved, event, txErr = r.saveFlowTypeTx(txCtx, tx, ft, reason)

		return txErr
	})
	if err != nil {
		return domain.FlowType{}, domain.AuditEvent{}, err
	}

	return saved, event, nil
}

func (r *Repository) saveFlowTypeTx(
	ctx context.Context,
	tx *sql.Tx,
	ft domain.FlowType,
	reason string,
) (domain.FlowType, domain.AuditEvent, error) {
	if ft.ID == "" {
		id, idErr := r.newID()
		if idErr != nil {
			return domain.FlowType{}, domain.AuditEvent{}, fmt.Errorf(
				"generate flow type id: %w",
				idErr,
			)
		}

		ft.ID = id
	}

	ft.IsPreset = false

	const query = `
INSERT INTO flow_types (id, name, behavior, is_preset)
VALUES (?, ?, ?, 0)
ON CONFLICT(id) DO UPDATE SET name = excluded.name, behavior = excluded.behavior
WHERE flow_types.is_preset = 0`

	if _, err := tx.ExecContext(ctx, query, ft.ID, ft.Name, string(ft.Behavior)); err != nil {
		return domain.FlowType{}, domain.AuditEvent{}, fmt.Errorf("save flow type: %w", err)
	}

	ev, err := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityFlowType,
		EntityID:   ft.ID,
		FieldName:  "flow_type",
		OldValue:   "",
		NewValue:   ft.Name,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
	if err != nil {
		return domain.FlowType{}, domain.AuditEvent{}, err
	}

	return ft, ev, nil
}

// DeleteFlowType removes a custom flow type if it is not a preset and not
// referenced by any transaction or categorization rule.
func (r *Repository) DeleteFlowType(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	var event domain.AuditEvent

	err := r.withTx(ctx, "delete flow type", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		event, txErr = r.deleteFlowTypeTx(txCtx, tx, id, reason)

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) deleteFlowTypeTx(
	ctx context.Context,
	tx *sql.Tx,
	id, reason string,
) (domain.AuditEvent, error) {
	var (
		name     string
		isPreset int
		refs     int
	)

	const checkQuery = `
SELECT
	name,
	is_preset,
	(SELECT COUNT(1) FROM transactions WHERE flow_type_id = ?) +
	(SELECT COUNT(1) FROM categorization_rules WHERE flow_type_id = ?)
FROM flow_types
WHERE id = ?`

	err := tx.QueryRowContext(ctx, checkQuery, id, id, id).Scan(&name, &isPreset, &refs)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AuditEvent{}, fmt.Errorf("flow type %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("check flow type references: %w", err)
	}

	if isPreset == sqlBoolTrue || refs > 0 {
		return domain.AuditEvent{}, fmt.Errorf(
			"flow type %q is preset or in use (%d refs): %w",
			id,
			refs,
			domain.ErrConflict,
		)
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM flow_types WHERE id = ?`, id); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete flow type: %w", err)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityFlowType,
		EntityID:   id,
		FieldName:  "flow_type",
		OldValue:   name,
		NewValue:   auditValueDeleted,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

// ListBuckets returns all buckets ordered by name.
func (r *Repository) ListBuckets(ctx context.Context) ([]domain.Bucket, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `SELECT id, name, is_preset FROM buckets ORDER BY name ASC, id ASC`

	return readRows(ctx, db, "buckets", query, scanBucket)
}

func scanBucket(s rowScanner) (domain.Bucket, error) {
	var (
		b        domain.Bucket
		isPreset int
	)

	if err := s.Scan(&b.ID, &b.Name, &isPreset); err != nil {
		return domain.Bucket{}, fmt.Errorf("scan bucket: %w", err)
	}

	b.IsPreset = isPreset == sqlBoolTrue

	return b, nil
}

// SaveBucket persists a custom bucket (is_preset = 0) and records an audit event.
func (r *Repository) SaveBucket(
	ctx context.Context,
	b domain.Bucket,
	reason string,
) (domain.Bucket, domain.AuditEvent, error) {
	if strings.TrimSpace(b.Name) == "" {
		return domain.Bucket{}, domain.AuditEvent{}, fmt.Errorf(
			"bucket name: %w",
			domain.ErrEmptyField,
		)
	}

	var (
		saved domain.Bucket
		event domain.AuditEvent
	)

	err := r.withTx(ctx, "save bucket", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		saved, event, txErr = r.saveBucketTx(txCtx, tx, b, reason)

		return txErr
	})
	if err != nil {
		return domain.Bucket{}, domain.AuditEvent{}, err
	}

	return saved, event, nil
}

func (r *Repository) saveBucketTx(
	ctx context.Context,
	tx *sql.Tx,
	b domain.Bucket,
	reason string,
) (domain.Bucket, domain.AuditEvent, error) {
	if b.ID == "" {
		id, idErr := r.newID()
		if idErr != nil {
			return domain.Bucket{}, domain.AuditEvent{}, fmt.Errorf("generate bucket id: %w", idErr)
		}

		b.ID = id
	}

	b.IsPreset = false

	const query = `
INSERT INTO buckets (id, name, is_preset)
VALUES (?, ?, 0)
ON CONFLICT(id) DO UPDATE SET name = excluded.name
WHERE buckets.is_preset = 0`

	if _, err := tx.ExecContext(ctx, query, b.ID, b.Name); err != nil {
		return domain.Bucket{}, domain.AuditEvent{}, fmt.Errorf("save bucket: %w", err)
	}

	ev, err := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityBucket,
		EntityID:   b.ID,
		FieldName:  "bucket",
		OldValue:   "",
		NewValue:   b.Name,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
	if err != nil {
		return domain.Bucket{}, domain.AuditEvent{}, err
	}

	return b, ev, nil
}

// DeleteBucket removes a custom bucket if it is not a preset and not referenced.
func (r *Repository) DeleteBucket(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	var event domain.AuditEvent

	err := r.withTx(ctx, "delete bucket", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		event, txErr = r.deleteBucketTx(txCtx, tx, id, reason)

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) deleteBucketTx(
	ctx context.Context,
	tx *sql.Tx,
	id, reason string,
) (domain.AuditEvent, error) {
	var (
		name     string
		isPreset int
		refs     int
	)

	const checkQuery = `
SELECT
	name,
	is_preset,
	(SELECT COUNT(1) FROM merchant_groups WHERE bucket_id = ?) +
	(SELECT COUNT(1) FROM transactions WHERE bucket_id = ?) +
	(SELECT COUNT(1) FROM categorization_rules WHERE bucket_id = ?)
FROM buckets
WHERE id = ?`

	err := tx.QueryRowContext(ctx, checkQuery, id, id, id, id).Scan(&name, &isPreset, &refs)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AuditEvent{}, fmt.Errorf("bucket %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("check bucket references: %w", err)
	}

	if isPreset == sqlBoolTrue || refs > 0 {
		return domain.AuditEvent{}, fmt.Errorf(
			"bucket %q is preset or in use (%d refs): %w",
			id,
			refs,
			domain.ErrConflict,
		)
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM buckets WHERE id = ?`, id); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete bucket: %w", err)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityBucket,
		EntityID:   id,
		FieldName:  "bucket",
		OldValue:   name,
		NewValue:   auditValueDeleted,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

// ListMerchantGroups returns all merchant groups ordered by name.
func (r *Repository) ListMerchantGroups(ctx context.Context) ([]domain.MerchantGroup, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `SELECT id, bucket_id, name FROM merchant_groups ORDER BY name ASC, id ASC`

	return readRows(ctx, db, "merchant groups", query, scanMerchantGroup)
}

func scanMerchantGroup(s rowScanner) (domain.MerchantGroup, error) {
	var mg domain.MerchantGroup
	if err := s.Scan(&mg.ID, &mg.BucketID, &mg.Name); err != nil {
		return domain.MerchantGroup{}, fmt.Errorf("scan merchant group: %w", err)
	}

	return mg, nil
}

// DeleteMerchantGroup removes a merchant group if unreferenced by rules or transactions.
func (r *Repository) DeleteMerchantGroup(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	var event domain.AuditEvent

	err := r.withTx(ctx, "delete merchant group", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		event, txErr = r.deleteMerchantGroupTx(txCtx, tx, id, reason)

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) deleteMerchantGroupTx(
	ctx context.Context,
	tx *sql.Tx,
	id, reason string,
) (domain.AuditEvent, error) {
	var (
		name string
		refs int
	)

	const checkQuery = `
SELECT
	name,
	(SELECT COUNT(1) FROM transactions WHERE merchant_group_id = ?) +
	(SELECT COUNT(1) FROM categorization_rules WHERE merchant_group_id = ?)
FROM merchant_groups
WHERE id = ?`

	err := tx.QueryRowContext(ctx, checkQuery, id, id, id).Scan(&name, &refs)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.AuditEvent{}, fmt.Errorf("merchant group %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("check merchant group references: %w", err)
	}

	if refs > 0 {
		return domain.AuditEvent{}, fmt.Errorf(
			"merchant group %q is in use (%d refs): %w",
			id,
			refs,
			domain.ErrConflict,
		)
	}

	if _, err = tx.ExecContext(ctx, `DELETE FROM merchant_groups WHERE id = ?`, id); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete merchant group: %w", err)
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityMerchantGroup,
		EntityID:   id,
		FieldName:  "merchant_group",
		OldValue:   name,
		NewValue:   auditValueDeleted,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
}

// ListCategorizationRules returns all categorization rules ordered by priority ASC, id ASC.
func (r *Repository) ListCategorizationRules(
	ctx context.Context,
) ([]domain.CategorizationRule, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	const query = `
SELECT id, priority, pattern, match_mode,
       COALESCE(flow_type_id, ''), COALESCE(merchant_group_id, ''),
       COALESCE(bucket_id, ''), enabled
FROM categorization_rules
ORDER BY priority ASC, id ASC`

	return readRows(ctx, db, "categorization rules", query, scanCategorizationRule)
}

func scanCategorizationRule(s rowScanner) (domain.CategorizationRule, error) {
	var (
		rule    domain.CategorizationRule
		mode    string
		enabled int
	)

	if err := s.Scan(
		&rule.ID,
		&rule.Priority,
		&rule.Pattern,
		&mode,
		&rule.FlowTypeID,
		&rule.MerchantGroupID,
		&rule.BucketID,
		&enabled,
	); err != nil {
		return domain.CategorizationRule{}, fmt.Errorf("scan categorization rule: %w", err)
	}

	rule.MatchMode = domain.MatchMode(mode)
	rule.Enabled = enabled == sqlBoolTrue

	return rule, nil
}

// DeleteCategorizationRule deletes a categorization rule by ID and records an audit event.
func (r *Repository) DeleteCategorizationRule(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	var event domain.AuditEvent

	err := r.withTx(
		ctx,
		"delete categorization rule",
		func(txCtx context.Context, tx *sql.Tx) error {
			var pattern string

			delErr := tx.QueryRowContext(
				txCtx,
				`DELETE FROM categorization_rules WHERE id = ? RETURNING pattern`,
				id,
			).Scan(&pattern)
			if errors.Is(delErr, sql.ErrNoRows) {
				return fmt.Errorf("categorization rule %q: %w", id, domain.ErrNotFound)
			}

			if delErr != nil {
				return fmt.Errorf("delete categorization rule: %w", delErr)
			}

			ev, evErr := r.insertAuditEventTx(txCtx, tx, domain.AuditEvent{
				ID:         "",
				EntityType: entityCategorizationRule,
				EntityID:   id,
				FieldName:  "categorization_rule",
				OldValue:   pattern,
				NewValue:   auditValueDeleted,
				Reason:     reason,
				Source:     domain.AuditSourceManual,
				BatchID:    "",
				CreatedAt:  nowUTC(),
			})
			if evErr != nil {
				return evErr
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

// CreateRuleFromTransaction creates a categorization rule copying the source
// transaction's taxonomy assignments and records an audit event.
func (r *Repository) CreateRuleFromTransaction(
	ctx context.Context,
	txID, pattern string,
	mode domain.MatchMode,
	priority int,
	reason string,
) (domain.CategorizationRule, domain.AuditEvent, error) {
	if strings.TrimSpace(pattern) == "" {
		return domain.CategorizationRule{}, domain.AuditEvent{}, fmt.Errorf(
			"rule pattern: %w",
			domain.ErrEmptyField,
		)
	}

	if !mode.Valid() {
		return domain.CategorizationRule{}, domain.AuditEvent{}, fmt.Errorf(
			"match_mode %q: %w",
			mode,
			domain.ErrInvalidEnum,
		)
	}

	var (
		created domain.CategorizationRule
		event   domain.AuditEvent
	)

	err := r.withTx(
		ctx,
		"create rule from transaction",
		func(txCtx context.Context, tx *sql.Tx) error {
			var txErr error

			created, event, txErr = r.createRuleFromTx(
				txCtx,
				tx,
				txID,
				pattern,
				mode,
				priority,
				reason,
			)

			return txErr
		},
	)
	if err != nil {
		return domain.CategorizationRule{}, domain.AuditEvent{}, err
	}

	return created, event, nil
}

func (r *Repository) createRuleFromTx(
	ctx context.Context,
	tx *sql.Tx,
	txID, pattern string,
	mode domain.MatchMode,
	priority int,
	reason string,
) (domain.CategorizationRule, domain.AuditEvent, error) {
	srcTx, err := getTransactionTx(ctx, tx, txID)
	if err != nil {
		return domain.CategorizationRule{}, domain.AuditEvent{}, err
	}

	if srcTx.FlowTypeID == "" && srcTx.MerchantGroupID == "" && srcTx.BucketID == "" {
		return domain.CategorizationRule{}, domain.AuditEvent{}, fmt.Errorf(
			"transaction %q has no taxonomy assigned: %w",
			txID,
			domain.ErrEmptyField,
		)
	}

	ruleID, err := r.newID()
	if err != nil {
		return domain.CategorizationRule{}, domain.AuditEvent{}, fmt.Errorf(
			"generate rule id: %w",
			err,
		)
	}

	rule := domain.CategorizationRule{
		ID:              ruleID,
		Priority:        priority,
		Pattern:         pattern,
		MatchMode:       mode,
		FlowTypeID:      srcTx.FlowTypeID,
		MerchantGroupID: srcTx.MerchantGroupID,
		BucketID:        srcTx.BucketID,
		Enabled:         true,
	}

	if err = insertRuleRowTx(ctx, tx, rule); err != nil {
		return domain.CategorizationRule{}, domain.AuditEvent{}, err
	}

	ev, err := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityCategorizationRule,
		EntityID:   rule.ID,
		FieldName:  "categorization_rule",
		OldValue:   "",
		NewValue:   rule.Pattern,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  nowUTC(),
	})
	if err != nil {
		return domain.CategorizationRule{}, domain.AuditEvent{}, err
	}

	return rule, ev, nil
}

func insertRuleRowTx(ctx context.Context, tx *sql.Tx, rule domain.CategorizationRule) error {
	const query = `
INSERT INTO categorization_rules (
	id, priority, pattern, match_mode, flow_type_id, merchant_group_id, bucket_id, enabled
) VALUES (?, ?, ?, ?, ?, ?, ?, 1)`

	if _, err := tx.ExecContext(
		ctx,
		query,
		rule.ID,
		rule.Priority,
		rule.Pattern,
		string(rule.MatchMode),
		nullableString(rule.FlowTypeID),
		nullableString(rule.MerchantGroupID),
		nullableString(rule.BucketID),
	); err != nil {
		return fmt.Errorf("insert rule from tx: %w", err)
	}

	return nil
}
