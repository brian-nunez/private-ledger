package ledger

import (
	"context"
	"fmt"
	"slices"
	"sync"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// ServiceBuilder constructs a configured ledger Service using the Builder pattern.
type ServiceBuilder struct {
	reader    ReadRepository
	writer    MutationRepository
	observers []AuditObserver
}

// Service coordinates canonical ledger reads, override-protected edits,
// rule application, rollbacks, and AuditObserver fan-out.
type Service struct {
	reader    ReadRepository
	writer    MutationRepository
	mu        sync.RWMutex
	observers []AuditObserver
}

// NewServiceBuilder returns an empty ServiceBuilder.
func NewServiceBuilder() *ServiceBuilder {
	return &ServiceBuilder{
		reader:    nil,
		writer:    nil,
		observers: nil,
	}
}

// WithReader sets the ReadRepository used for canonical ledger queries.
func (b *ServiceBuilder) WithReader(reader ReadRepository) *ServiceBuilder {
	b.reader = reader

	return b
}

// WithWriter sets the MutationRepository used for canonical ledger writes.
func (b *ServiceBuilder) WithWriter(writer MutationRepository) *ServiceBuilder {
	b.writer = writer

	return b
}

// WithObserver registers an AuditObserver to receive emitted audit events.
func (b *ServiceBuilder) WithObserver(observer AuditObserver) *ServiceBuilder {
	if observer != nil {
		b.observers = append(b.observers, observer)
	}

	return b
}

// Build validates builder dependencies and returns a ready Service.
func (b *ServiceBuilder) Build() (*Service, error) {
	if b.reader == nil {
		return nil, fmt.Errorf("read repository is required: %w", ErrInvalidConfig)
	}

	if b.writer == nil {
		return nil, fmt.Errorf("mutation repository is required: %w", ErrInvalidConfig)
	}

	return &Service{
		reader:    b.reader,
		writer:    b.writer,
		mu:        sync.RWMutex{},
		observers: slices.Clone(b.observers),
	}, nil
}

// Subscribe registers an AuditObserver to be notified on ledger mutations.
func (s *Service) Subscribe(observer AuditObserver) {
	if observer == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if !slices.Contains(s.observers, observer) {
		s.observers = append(s.observers, observer)
	}
}

// Unsubscribe removes a previously registered AuditObserver.
func (s *Service) Unsubscribe(observer AuditObserver) {
	if observer == nil {
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.observers = slices.DeleteFunc(s.observers, func(o AuditObserver) bool {
		return o == observer
	})
}

// EditTransactionField updates a single editable transaction field, pins it in
// overridden_fields_json, records an audit event, and notifies observers.
func (s *Service) EditTransactionField(
	ctx context.Context,
	txID, field, newValue, reason string,
) (domain.AuditEvent, error) {
	if err := ValidateEditableField(field); err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.writer.EditTransactionField(ctx, txID, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("edit transaction field: %w", err)
	}

	if event.ID != "" {
		s.notify(event)
	}

	return event, nil
}

// ResetTransactionOverride removes a manual override pin from a transaction
// field, records an audit event, and notifies observers.
func (s *Service) ResetTransactionOverride(
	ctx context.Context,
	txID, field, reason string,
) (domain.AuditEvent, error) {
	if err := ValidateEditableField(field); err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.writer.ResetTransactionOverride(ctx, txID, field, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("reset transaction override: %w", err)
	}

	if event.ID != "" {
		s.notify(event)
	}

	return event, nil
}

// ApplyRules evaluates enabled categorization rules in priority order while
// skipping any fields pinned in overridden_fields_json.
func (s *Service) ApplyRules(ctx context.Context) (RuleApplyResult, error) {
	result, err := s.writer.ApplyRules(ctx)
	if err != nil {
		return RuleApplyResult{}, fmt.Errorf("apply categorization rules: %w", err)
	}

	for _, event := range result.Events {
		s.notify(event)
	}

	return result, nil
}

// RollbackBatch atomically removes records introduced by batchID and marks the
// batch rolled_back, blocking with ErrManualOverrideConflict unless force is true.
func (s *Service) RollbackBatch(
	ctx context.Context,
	batchID string,
	force bool,
) (domain.AuditEvent, error) {
	event, err := s.writer.RollbackBatch(ctx, batchID, force)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("rollback batch: %w", err)
	}

	if event.ID != "" {
		s.notify(event)
	}

	return event, nil
}

// SaveCategorizationRule persists a categorization rule.
func (s *Service) SaveCategorizationRule(
	ctx context.Context,
	rule domain.CategorizationRule,
) error {
	if err := s.writer.SaveCategorizationRule(ctx, rule); err != nil {
		return fmt.Errorf("save categorization rule: %w", err)
	}

	return nil
}

// SaveMerchantGroup persists a merchant group.
func (s *Service) SaveMerchantGroup(
	ctx context.Context,
	group domain.MerchantGroup,
) error {
	if err := s.writer.SaveMerchantGroup(ctx, group); err != nil {
		return fmt.Errorf("save merchant group: %w", err)
	}

	return nil
}

// ListAccounts returns all canonical accounts.
func (s *Service) ListAccounts(ctx context.Context) ([]domain.Account, error) {
	accounts, err := s.reader.ListAccounts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list accounts: %w", err)
	}

	return accounts, nil
}

// ListTransactions returns transactions matching filter.
func (s *Service) ListTransactions(
	ctx context.Context,
	filter TransactionFilter,
) ([]domain.Transaction, error) {
	txs, err := s.reader.ListTransactions(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list transactions: %w", err)
	}

	return txs, nil
}

// GetTransaction returns a single transaction by ID.
func (s *Service) GetTransaction(
	ctx context.Context,
	id string,
) (domain.Transaction, error) {
	tx, err := s.reader.GetTransaction(ctx, id)
	if err != nil {
		return domain.Transaction{}, fmt.Errorf("get transaction: %w", err)
	}

	return tx, nil
}

// ListPayStubs returns all canonical pay stubs.
func (s *Service) ListPayStubs(ctx context.Context) ([]domain.PayStub, error) {
	stubs, err := s.reader.ListPayStubs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list pay stubs: %w", err)
	}

	return stubs, nil
}

// ListBatches returns all import batches.
func (s *Service) ListBatches(ctx context.Context) ([]domain.ImportBatch, error) {
	batches, err := s.reader.ListBatches(ctx)
	if err != nil {
		return nil, fmt.Errorf("list batches: %w", err)
	}

	return batches, nil
}

// GetBatch returns a single import batch by ID.
func (s *Service) GetBatch(ctx context.Context, id string) (domain.ImportBatch, error) {
	batch, err := s.reader.GetBatch(ctx, id)
	if err != nil {
		return domain.ImportBatch{}, fmt.Errorf("get batch: %w", err)
	}

	return batch, nil
}

// ListAuditEvents returns audit events filtered by optional entityType and entityID.
func (s *Service) ListAuditEvents(
	ctx context.Context,
	entityType, entityID string,
) ([]domain.AuditEvent, error) {
	events, err := s.reader.ListAuditEvents(ctx, entityType, entityID)
	if err != nil {
		return nil, fmt.Errorf("list audit events: %w", err)
	}

	return events, nil
}

// CheckIntegrity executes read-only storage and canonical ledger integrity
// checks against the vault.
func (s *Service) CheckIntegrity(ctx context.Context) (VaultIntegrityReport, error) {
	report, err := s.reader.CheckIntegrity(ctx)
	if err != nil {
		return VaultIntegrityReport{}, fmt.Errorf("check vault integrity: %w", err)
	}

	return report, nil
}

func (s *Service) notify(event domain.AuditEvent) {
	s.mu.RLock()
	observers := slices.Clone(s.observers)
	s.mu.RUnlock()

	for _, observer := range observers {
		observer.OnAuditEvent(event)
	}
}
