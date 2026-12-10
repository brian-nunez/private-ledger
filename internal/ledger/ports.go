// Package ledger defines the canonical ledger service, override-protection
// rules, audit observer contract, and storage port interfaces.
package ledger

import (
	"context"
	"errors"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// TransactionFilter narrows ListTransactions queries.
type TransactionFilter struct {
	AccountID string
	BatchID   string
}

// RuleApplyResult reports how many transactions were updated by categorization
// rules along with the emitted audit events.
type RuleApplyResult struct {
	UpdatedCount int
	Events       []domain.AuditEvent
}

// AuditObserver receives domain.AuditEvent notifications whenever canonical
// ledger mutations occur.
type AuditObserver interface {
	OnAuditEvent(event domain.AuditEvent)
}

// ReadRepository provides read-only queries over canonical ledger tables.
type ReadRepository interface {
	ListAccounts(ctx context.Context) ([]domain.Account, error)
	ListTransactions(
		ctx context.Context,
		filter TransactionFilter,
	) ([]domain.Transaction, error)
	GetTransaction(ctx context.Context, id string) (domain.Transaction, error)
	ListPayStubs(ctx context.Context) ([]domain.PayStub, error)
	ListBatches(ctx context.Context) ([]domain.ImportBatch, error)
	GetBatch(ctx context.Context, id string) (domain.ImportBatch, error)
	ListAuditEvents(
		ctx context.Context,
		entityType, entityID string,
	) ([]domain.AuditEvent, error)
}

// MutationRepository performs atomic canonical ledger mutations and audit
// logging.
type MutationRepository interface {
	EditTransactionField(
		ctx context.Context,
		txID, field, newValue, reason string,
	) (domain.AuditEvent, error)
	ResetTransactionOverride(
		ctx context.Context,
		txID, field, reason string,
	) (domain.AuditEvent, error)
	ApplyRules(ctx context.Context) (RuleApplyResult, error)
	RollbackBatch(
		ctx context.Context,
		batchID string,
		force bool,
	) (domain.AuditEvent, error)
	SaveCategorizationRule(
		ctx context.Context,
		rule domain.CategorizationRule,
	) error
	SaveMerchantGroup(
		ctx context.Context,
		group domain.MerchantGroup,
	) error
}

const (
	// FieldDisplayDescription is the editable transaction display description field.
	FieldDisplayDescription = "display_description"
	// FieldFlowTypeName is the editable transaction flow type name field.
	FieldFlowTypeName = "flow_type_name"
	// FieldMerchantGroupName is the editable transaction merchant group name field.
	FieldMerchantGroupName = "merchant_group_name"
	// FieldBucketName is the editable transaction bucket name field.
	FieldBucketName = "bucket_name"
	// FieldAmountCents is the editable transaction integer-cents amount field.
	FieldAmountCents = "amount_cents"
)

var (
	// ErrInvalidField indicates an unsupported editable ledger field name.
	ErrInvalidField = errors.New("invalid editable field")
	// ErrInvalidConfig indicates a missing dependency on ServiceBuilder.
	ErrInvalidConfig = errors.New("invalid ledger service configuration")
)
