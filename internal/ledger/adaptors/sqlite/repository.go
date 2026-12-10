// Package sqlite implements the SQLite storage adapter bridging domain and
// ledger ports to sqlitevault using explicit raw SQL queries.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
	"github.com/brian-nunez/private-ledger/internal/storage/sqlitevault"
)

// Repository adapts a sqlitevault.Vault to PrivateLedger's canonical ledger,
// verification reader, and ingestion batch persistence ports.
type Repository struct {
	vault *sqlitevault.Vault
}

const (
	defaultBucketID    = "bkt_other"
	entityTransaction  = "transaction"
	entityImportBatch  = "import_batch"
	emptyJSONList      = "[]"
	decimalBase        = 10
	bitSize64          = 64
	sqlBoolTrue        = 1
	sqlBoolFalse       = 0
	overrideResetOld   = "overridden"
	overrideResetNew   = "reset"
	txOccKeySeparator  = "\x00"
	defaultSummaryJSON = "{}"
)

var (
	_ ledger.ReadRepository     = (*Repository)(nil)
	_ ledger.MutationRepository = (*Repository)(nil)
)

// NewRepository constructs a SQLite Repository backed by an open Vault.
func NewRepository(vault *sqlitevault.Vault) (*Repository, error) {
	if vault == nil {
		return nil, fmt.Errorf("sqlite vault is required: %w", ledger.ErrInvalidConfig)
	}

	return &Repository{vault: vault}, nil
}

func (r *Repository) db() (*sql.DB, error) {
	db := r.vault.DB()
	if db == nil {
		return nil, fmt.Errorf(
			"sqlite repository requires open vault: %w",
			sqlitevault.ErrVaultNotOpen,
		)
	}

	return db, nil
}

func (r *Repository) withTx(
	ctx context.Context,
	op string,
	fn func(ctx context.Context, tx *sql.Tx) error,
) error {
	if err := r.vault.WithTx(ctx, fn); err != nil {
		return fmt.Errorf("%s: %w", op, err)
	}

	return nil
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}

func encodeOverriddenFields(fields []string) (string, error) {
	if len(fields) == 0 {
		return emptyJSONList, nil
	}

	raw, err := json.Marshal(fields)
	if err != nil {
		return "", fmt.Errorf("marshal overridden fields: %w", err)
	}

	return string(raw), nil
}

func decodeOverriddenFields(raw string) ([]string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == emptyJSONList {
		return nil, nil
	}

	var fields []string
	if err := json.Unmarshal([]byte(trimmed), &fields); err != nil {
		return nil, fmt.Errorf("unmarshal overridden fields: %w", err)
	}

	return fields, nil
}

func nullableString(val string) sql.NullString {
	if strings.TrimSpace(val) == "" {
		return sql.NullString{String: "", Valid: false}
	}

	return sql.NullString{String: val, Valid: true}
}

func nullableMoney(val *domain.Money) sql.NullInt64 {
	if val == nil {
		return sql.NullInt64{Int64: 0, Valid: false}
	}

	return sql.NullInt64{Int64: int64(*val), Valid: true}
}

func moneyPtrFromNull(val sql.NullInt64) *domain.Money {
	if !val.Valid {
		return nil
	}

	m := domain.Money(val.Int64)

	return &m
}

func boolToSQLInt(b bool) int {
	if b {
		return sqlBoolTrue
	}

	return sqlBoolFalse
}

func insertAuditEventTx(
	ctx context.Context,
	tx *sql.Tx,
	event domain.AuditEvent,
) (domain.AuditEvent, error) {
	if event.ID == "" {
		id, err := domain.NewID()
		if err != nil {
			return domain.AuditEvent{}, fmt.Errorf("generate audit event id: %w", err)
		}

		event.ID = id
	}

	if event.CreatedAt == "" {
		event.CreatedAt = nowUTC()
	}

	const query = `
INSERT INTO audit_events (
	id, entity_type, entity_id, field_name, old_value, new_value,
	reason, source, batch_id, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	_, err := tx.ExecContext(
		ctx,
		query,
		event.ID,
		event.EntityType,
		event.EntityID,
		event.FieldName,
		event.OldValue,
		event.NewValue,
		event.Reason,
		string(event.Source),
		nullableString(event.BatchID),
		event.CreatedAt,
	)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("insert audit event: %w", err)
	}

	return event, nil
}
