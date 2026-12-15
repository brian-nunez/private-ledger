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

// GetPayStub returns a single pay stub by ID or domain.ErrNotFound.
func (r *Repository) GetPayStub(ctx context.Context, id string) (domain.PayStub, error) {
	db, err := r.db()
	if err != nil {
		return domain.PayStub{}, err
	}

	return getPayStubQuery(ctx, db, id)
}

func getPayStubQuery(ctx context.Context, q rowQuerier, id string) (domain.PayStub, error) {
	const query = `
SELECT id, batch_id, pay_date, source, stub_type, status,
       gross_cents, pre_tax_cents, fed_cents, state_cents,
       ss_cents, med_cents, net_cents, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM pay_stubs
WHERE id = ?`

	ps, err := scanPayStub(q.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.PayStub{}, fmt.Errorf("pay stub %q: %w", id, domain.ErrNotFound)
	}

	if err != nil {
		return domain.PayStub{}, fmt.Errorf("query pay stub %q: %w", id, err)
	}

	return ps, nil
}

// ListPayStubsFiltered returns pay stubs matching filter ordered by pay_date DESC, id ASC.
func (r *Repository) ListPayStubsFiltered(
	ctx context.Context,
	filter ledger.PayStubFilter,
) ([]domain.PayStub, error) {
	db, err := r.db()
	if err != nil {
		return nil, err
	}

	query, args := buildListPayStubsQuery(filter)

	return readRows(ctx, db, "pay stubs", query, scanPayStub, args...)
}

func buildListPayStubsQuery(filter ledger.PayStubFilter) (string, []any) {
	var (
		clauses []string
		args    []any
	)

	if filter.Year > 0 {
		clauses = append(clauses, `substr(pay_date, 1, 4) = ?`)
		args = append(args, fmt.Sprintf("%04d", filter.Year))
	}

	if filter.Month > 0 {
		clauses = append(clauses, `substr(pay_date, 6, 2) = ?`)
		args = append(args, fmt.Sprintf("%02d", filter.Month))
	}

	if filter.StubType != "" {
		clauses = append(clauses, `stub_type = ?`)
		args = append(args, string(filter.StubType))
	}

	if filter.Status != "" {
		clauses = append(clauses, `status = ?`)
		args = append(args, string(filter.Status))
	}

	if filter.BatchID != "" {
		clauses = append(clauses, `batch_id = ?`)
		args = append(args, filter.BatchID)
	}

	query := `
SELECT id, batch_id, pay_date, source, stub_type, status,
       gross_cents, pre_tax_cents, fed_cents, state_cents,
       ss_cents, med_cents, net_cents, dedupe_fingerprint,
       overridden_fields_json, created_at, updated_at
FROM pay_stubs`

	if len(clauses) > 0 {
		query += " WHERE " + strings.Join(clauses, " AND ")
	}

	query += " ORDER BY pay_date DESC, id ASC"

	return query, args
}

// EditPayStubField atomically updates a metadata field on a pay stub, pins it
// in overridden_fields_json, and emits a manual audit event.
func (r *Repository) EditPayStubField(
	ctx context.Context,
	id, field, newValue, reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidatePayStubMetadataField(field); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate pay stub field: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(ctx, "edit pay stub field", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		event, txErr = r.editPayStubFieldTx(txCtx, tx, id, field, newValue, reason)

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) editPayStubFieldTx(
	ctx context.Context,
	tx *sql.Tx,
	id, field, newValue, reason string,
) (domain.AuditEvent, error) {
	current, err := getPayStubQuery(ctx, tx, id)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	oldVal, query, err := resolvePayStubMetadataEdit(current, field, newValue)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	pinned := ledger.PinField(current.OverriddenFields, field)
	now := nowUTC()

	if _, err = tx.ExecContext(
		ctx,
		query,
		newValue,
		storedOverrideFields(pinned),
		now,
		id,
	); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("update pay stub %s: %w", field, err)
	}

	if field != ledger.PayStubFieldSource &&
		(current.Status == domain.StubStatusActual || field == ledger.PayStubFieldStatus && newValue == string(domain.StubStatusActual)) {
		if err = r.syncEditedStubTx(ctx, tx, current, reason); err != nil {
			return domain.AuditEvent{}, err
		}
	}

	return r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
		ID:         "",
		EntityType: entityPayStub,
		EntityID:   id,
		FieldName:  field,
		OldValue:   oldVal,
		NewValue:   newValue,
		Reason:     reason,
		Source:     domain.AuditSourceManual,
		BatchID:    "",
		CreatedAt:  now,
	})
}

func resolvePayStubMetadataEdit(
	current domain.PayStub,
	field, newValue string,
) (string, string, error) {
	switch field {
	case ledger.PayStubFieldSource:
		if strings.TrimSpace(newValue) == "" {
			return "", "", fmt.Errorf("pay stub source: %w", domain.ErrEmptyField)
		}

		return current.Source,
			`UPDATE pay_stubs SET source = ?, overridden_fields_json = ?, updated_at = ? WHERE id = ?`,
			nil
	case ledger.PayStubFieldStubType:
		if !domain.StubType(newValue).Valid() {
			return "", "", fmt.Errorf("stub_type %q: %w", newValue, domain.ErrInvalidEnum)
		}

		return string(current.StubType),
			`UPDATE pay_stubs SET stub_type = ?, overridden_fields_json = ?, updated_at = ? WHERE id = ?`,
			nil
	default:
		if !domain.StubStatus(newValue).Valid() {
			return "", "", fmt.Errorf("status %q: %w", newValue, domain.ErrInvalidEnum)
		}

		return string(current.Status),
			`UPDATE pay_stubs SET status = ?, overridden_fields_json = ?, updated_at = ? WHERE id = ?`,
			nil
	}
}

// EditPayStubAmounts validates gross - withholdings == net, atomically updates
// monetary columns, pins all changed fields, and records one audit event per
// changed field.
func (r *Repository) EditPayStubAmounts(
	ctx context.Context,
	id string,
	amounts ledger.PayStubAmounts,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ledger.ValidatePayStubAmounts(amounts); err != nil {
		return nil, fmt.Errorf("validate pay stub amounts: %w", err)
	}

	var events []domain.AuditEvent

	err := r.withTx(ctx, "edit pay stub amounts", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		events, txErr = r.editPayStubAmountsTx(txCtx, tx, id, amounts, reason)

		return txErr
	})
	if err != nil {
		return nil, err
	}

	return events, nil
}

func (r *Repository) editPayStubAmountsTx(
	ctx context.Context,
	tx *sql.Tx,
	id string,
	amounts ledger.PayStubAmounts,
	reason string,
) ([]domain.AuditEvent, error) {
	current, err := getPayStubQuery(ctx, tx, id)
	if err != nil {
		return nil, err
	}

	diffs := diffPayStubAmounts(current, amounts)
	if len(diffs) == 0 {
		return nil, nil
	}

	pinned := current.OverriddenFields
	for _, d := range diffs {
		pinned = ledger.PinField(pinned, d.field)
	}

	now := nowUTC()

	if err = updatePayStubAmountsRowTx(ctx, tx, id, amounts, pinned, now); err != nil {
		return nil, err
	}

	events := make([]domain.AuditEvent, 0, len(diffs))
	for _, d := range diffs {
		ev, evErr := r.insertAuditEventTx(ctx, tx, domain.AuditEvent{
			ID:         "",
			EntityType: entityPayStub,
			EntityID:   id,
			FieldName:  d.field,
			OldValue:   strconv.FormatInt(int64(d.oldVal), decimalBase),
			NewValue:   strconv.FormatInt(int64(d.newVal), decimalBase),
			Reason:     reason,
			Source:     domain.AuditSourceManual,
			BatchID:    "",
			CreatedAt:  now,
		})
		if evErr != nil {
			return nil, evErr
		}

		events = append(events, ev)
	}

	if current.Status == domain.StubStatusActual {
		if err = r.syncEditedStubTx(ctx, tx, current, reason); err != nil {
			return nil, err
		}
	}

	return events, nil
}

func updatePayStubAmountsRowTx(
	ctx context.Context,
	tx *sql.Tx,
	id string,
	amounts ledger.PayStubAmounts,
	pinned []string,
	now string,
) error {
	const query = `
UPDATE pay_stubs
SET gross_cents = ?, pre_tax_cents = ?, fed_cents = ?, state_cents = ?,
    ss_cents = ?, med_cents = ?, net_cents = ?,
    overridden_fields_json = ?, updated_at = ?
WHERE id = ?`

	if _, err := tx.ExecContext(
		ctx,
		query,
		int64(amounts.Gross),
		int64(amounts.PreTax),
		int64(amounts.Fed),
		int64(amounts.State),
		int64(amounts.SS),
		int64(amounts.Med),
		int64(amounts.Net),
		storedOverrideFields(pinned),
		now,
		id,
	); err != nil {
		return fmt.Errorf("update pay stub amounts: %w", err)
	}

	return nil
}

type payStubMoneyDiff struct {
	field  string
	oldVal domain.Money
	newVal domain.Money
}

func diffPayStubAmounts(current domain.PayStub, next ledger.PayStubAmounts) []payStubMoneyDiff {
	candidates := []payStubMoneyDiff{
		{ledger.PayStubFieldGrossCents, current.Gross, next.Gross},
		{ledger.PayStubFieldPreTaxCents, current.PreTax, next.PreTax},
		{ledger.PayStubFieldFedCents, current.Fed, next.Fed},
		{ledger.PayStubFieldStateCents, current.State, next.State},
		{ledger.PayStubFieldSSCents, current.SS, next.SS},
		{ledger.PayStubFieldMedCents, current.Med, next.Med},
		{ledger.PayStubFieldNetCents, current.Net, next.Net},
	}

	var diffs []payStubMoneyDiff

	for _, c := range candidates {
		if c.oldVal != c.newVal {
			diffs = append(diffs, c)
		}
	}

	return diffs
}

// ResetPayStubOverride removes a pinned field override on a pay stub and
// records a manual audit event. If field is not pinned, it returns an empty
// AuditEvent and nil error without writing to storage.
func (r *Repository) ResetPayStubOverride(
	ctx context.Context,
	id, field, reason string,
) (domain.AuditEvent, error) {
	if err := ledger.ValidatePayStubEditableField(field); err != nil {
		return domain.AuditEvent{}, fmt.Errorf("validate pay stub field: %w", err)
	}

	var event domain.AuditEvent

	err := r.withTx(ctx, "reset pay stub override", func(txCtx context.Context, tx *sql.Tx) error {
		var txErr error

		event, txErr = r.resetPayStubOverrideTx(txCtx, tx, id, field, reason)

		return txErr
	})
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return event, nil
}

func (r *Repository) resetPayStubOverrideTx(
	ctx context.Context,
	tx *sql.Tx,
	id, field, reason string,
) (domain.AuditEvent, error) {
	current, err := getPayStubQuery(ctx, tx, id)
	if err != nil {
		return domain.AuditEvent{}, err
	}

	return r.resetEntityOverrideTx(
		ctx,
		tx,
		entityPayStub,
		`UPDATE pay_stubs SET overridden_fields_json = ?, updated_at = ? WHERE id = ?`,
		id,
		current.OverriddenFields,
		field,
		reason,
	)
}
