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
	accounts  AccountRepository
	payStubs  PayStubRepository
	taxonomy  TaxonomyRepository
	rules     RuleRepository
	income    IncomeRepository
	replay    ReplayArtifactReader
	exporter  ExportSnapshotReader
	observers []AuditObserver
}

// Service coordinates canonical ledger reads, override-protected edits,
// rule application, rollbacks, and AuditObserver fan-out.
type Service struct {
	reader    ReadRepository
	writer    MutationRepository
	accounts  AccountRepository
	payStubs  PayStubRepository
	taxonomy  TaxonomyRepository
	rules     RuleRepository
	income    IncomeRepository
	replay    ReplayArtifactReader
	exporter  ExportSnapshotReader
	mu        sync.RWMutex
	observers []AuditObserver
}

// NewServiceBuilder returns an empty ServiceBuilder.
func NewServiceBuilder() *ServiceBuilder {
	return &ServiceBuilder{
		reader:    nil,
		writer:    nil,
		accounts:  nil,
		payStubs:  nil,
		taxonomy:  nil,
		rules:     nil,
		income:    nil,
		replay:    nil,
		exporter:  nil,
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

// WithAccounts sets the AccountRepository used for account and rate-schedule operations.
func (b *ServiceBuilder) WithAccounts(accounts AccountRepository) *ServiceBuilder {
	b.accounts = accounts

	return b
}

// WithPayStubs sets the PayStubRepository used for pay-stub queries and edits.
func (b *ServiceBuilder) WithPayStubs(payStubs PayStubRepository) *ServiceBuilder {
	b.payStubs = payStubs

	return b
}

// WithTaxonomy sets the TaxonomyRepository used for flow-type, bucket, and group operations.
func (b *ServiceBuilder) WithTaxonomy(taxonomy TaxonomyRepository) *ServiceBuilder {
	b.taxonomy = taxonomy

	return b
}

// WithRules sets the RuleRepository used for categorization rule listing and deletion.
func (b *ServiceBuilder) WithRules(rules RuleRepository) *ServiceBuilder {
	b.rules = rules

	return b
}

// WithIncome sets the IncomeRepository used for income baselines and monthly periods.
func (b *ServiceBuilder) WithIncome(income IncomeRepository) *ServiceBuilder {
	b.income = income

	return b
}

// WithReplayReader sets the ReplayArtifactReader used for deterministic replay verification.
func (b *ServiceBuilder) WithReplayReader(replay ReplayArtifactReader) *ServiceBuilder {
	b.replay = replay

	return b
}

// WithExportReader sets the ExportSnapshotReader used for lossless vault export.
func (b *ServiceBuilder) WithExportReader(exporter ExportSnapshotReader) *ServiceBuilder {
	b.exporter = exporter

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
		accounts:  resolveRepo(b.accounts, b.writer),
		payStubs:  resolveRepo(b.payStubs, b.writer),
		taxonomy:  resolveRepo(b.taxonomy, b.writer),
		rules:     resolveRepo(b.rules, b.writer),
		income:    resolveRepo(b.income, b.writer),
		replay:    resolveRepo(b.replay, b.reader),
		exporter:  resolveRepo(b.exporter, b.reader),
		mu:        sync.RWMutex{},
		observers: slices.Clone(b.observers),
	}, nil
}

func resolveRepo[T any](explicit T, fallback any) T {
	if any(explicit) != nil {
		return explicit
	}

	if inferred, ok := fallback.(T); ok {
		return inferred
	}

	return explicit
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
	if err := ValidateTransactionFilter(filter); err != nil {
		return nil, err
	}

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

// GetAccount returns a single account by ID.
func (s *Service) GetAccount(ctx context.Context, id string) (domain.Account, error) {
	acct, err := s.accounts.GetAccount(ctx, id)
	if err != nil {
		return domain.Account{}, fmt.Errorf("get account %q: %w", id, err)
	}

	return acct, nil
}

// CreateAccount validates and persists a new account, notifying observers.
func (s *Service) CreateAccount(
	ctx context.Context,
	acct domain.Account,
	reason string,
) (domain.Account, domain.AuditEvent, error) {
	if err := ValidateAccount(acct); err != nil {
		return domain.Account{}, domain.AuditEvent{}, err
	}

	created, event, err := s.accounts.CreateAccount(ctx, acct, reason)
	if err != nil {
		return domain.Account{}, domain.AuditEvent{}, fmt.Errorf("create account: %w", err)
	}

	s.notify(event)

	return created, event, nil
}

// EditAccountField validates and updates one editable account field, notifying observers.
func (s *Service) EditAccountField(
	ctx context.Context,
	accountID, field, newValue, reason string,
) (domain.AuditEvent, error) {
	if err := ValidateAccountEditableField(field); err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.accounts.EditAccountField(ctx, accountID, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf(
			"edit account %q field %q: %w",
			accountID,
			field,
			err,
		)
	}

	s.notify(event)

	return event, nil
}

// SetAccountArchived updates an account's archived flag and notifies observers.
func (s *Service) SetAccountArchived(
	ctx context.Context,
	accountID string,
	archived bool,
	reason string,
) (domain.AuditEvent, error) {
	event, err := s.accounts.SetAccountArchived(ctx, accountID, archived, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("set account %q archived: %w", accountID, err)
	}

	s.notify(event)

	return event, nil
}

// ListAccountRateSchedules returns rate schedule overrides for accountID (and
// optional year when year > 0).
func (s *Service) ListAccountRateSchedules(
	ctx context.Context,
	accountID string,
	year int,
) ([]domain.AccountRateSchedule, error) {
	schedules, err := s.accounts.ListAccountRateSchedules(ctx, accountID, year)
	if err != nil {
		return nil, fmt.Errorf("list account rate schedules for %q: %w", accountID, err)
	}

	return schedules, nil
}

// UpsertAccountRateSchedule validates and persists one monthly rate schedule override.
func (s *Service) UpsertAccountRateSchedule(
	ctx context.Context,
	sched domain.AccountRateSchedule,
	reason string,
) (domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(sched.Year, sched.Month); err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.accounts.UpsertAccountRateSchedule(ctx, sched, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("upsert account rate schedule: %w", err)
	}

	s.notify(event)

	return event, nil
}

// FillForwardAccountRate atomically upserts rate schedules for fromMonth..12.
func (s *Service) FillForwardAccountRate(
	ctx context.Context,
	accountID string,
	year, fromMonth int,
	rate domain.MicroPct,
	monthlyContrib domain.Money,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(year, fromMonth); err != nil {
		return nil, err
	}

	events, err := s.accounts.FillForwardAccountRate(
		ctx,
		accountID,
		year,
		fromMonth,
		rate,
		monthlyContrib,
		reason,
	)
	if err != nil {
		return nil, fmt.Errorf("fill forward account rate: %w", err)
	}

	for _, ev := range events {
		s.notify(ev)
	}

	return events, nil
}

// DeleteAccountRateSchedule removes a monthly rate schedule override.
func (s *Service) DeleteAccountRateSchedule(
	ctx context.Context,
	accountID string,
	year, month int,
	reason string,
) (domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.accounts.DeleteAccountRateSchedule(ctx, accountID, year, month, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete account rate schedule: %w", err)
	}

	s.notify(event)

	return event, nil
}

// GetPayStub returns a single pay stub by ID.
func (s *Service) GetPayStub(ctx context.Context, id string) (domain.PayStub, error) {
	ps, err := s.payStubs.GetPayStub(ctx, id)
	if err != nil {
		return domain.PayStub{}, fmt.Errorf("get pay stub %q: %w", id, err)
	}

	return ps, nil
}

// ListPayStubsFiltered returns pay stubs matching filter ordered by pay_date DESC, id ASC.
func (s *Service) ListPayStubsFiltered(
	ctx context.Context,
	filter PayStubFilter,
) ([]domain.PayStub, error) {
	stubs, err := s.payStubs.ListPayStubsFiltered(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("list pay stubs: %w", err)
	}

	return stubs, nil
}

// EditPayStubField updates one metadata field on a pay stub, pins its override,
// and notifies AuditObservers.
func (s *Service) EditPayStubField(
	ctx context.Context,
	id, field, newValue, reason string,
) (domain.AuditEvent, error) {
	if err := ValidatePayStubMetadataField(field); err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.payStubs.EditPayStubField(ctx, id, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("edit pay stub %q field %q: %w", id, field, err)
	}

	s.notify(event)

	return event, nil
}

// EditPayStubAmounts atomically updates monetary fields on a pay stub after
// verifying gross - withholdings == net, pins changed fields, and notifies observers.
func (s *Service) EditPayStubAmounts(
	ctx context.Context,
	id string,
	amounts PayStubAmounts,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ValidatePayStubAmounts(amounts); err != nil {
		return nil, err
	}

	events, err := s.payStubs.EditPayStubAmounts(ctx, id, amounts, reason)
	if err != nil {
		return nil, fmt.Errorf("edit pay stub %q amounts: %w", id, err)
	}

	for _, ev := range events {
		s.notify(ev)
	}

	return events, nil
}

// ResetPayStubOverride removes a pinned field override on a pay stub and
// notifies observers when an override was removed.
func (s *Service) ResetPayStubOverride(
	ctx context.Context,
	id, field, reason string,
) (domain.AuditEvent, error) {
	if err := ValidatePayStubEditableField(field); err != nil {
		return domain.AuditEvent{}, err
	}

	event, err := s.payStubs.ResetPayStubOverride(ctx, id, field, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("reset pay stub %q override %q: %w", id, field, err)
	}

	if event.ID != "" {
		s.notify(event)
	}

	return event, nil
}

func (s *Service) notify(event domain.AuditEvent) {
	s.mu.RLock()
	observers := slices.Clone(s.observers)
	s.mu.RUnlock()

	for _, observer := range observers {
		observer.OnAuditEvent(event)
	}
}

// ListFlowTypes returns all flow types ordered by name.
func (s *Service) ListFlowTypes(ctx context.Context) ([]domain.FlowType, error) {
	items, err := s.taxonomy.ListFlowTypes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list flow types: %w", err)
	}

	return items, nil
}

// SaveFlowType persists a custom flow type and notifies AuditObservers.
func (s *Service) SaveFlowType(
	ctx context.Context,
	ft domain.FlowType,
	reason string,
) (domain.FlowType, domain.AuditEvent, error) {
	saved, ev, err := s.taxonomy.SaveFlowType(ctx, ft, reason)
	if err != nil {
		return domain.FlowType{}, domain.AuditEvent{}, fmt.Errorf("save flow type: %w", err)
	}

	s.notify(ev)

	return saved, ev, nil
}

// DeleteFlowType removes an unused custom flow type and notifies AuditObservers.
func (s *Service) DeleteFlowType(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	ev, err := s.taxonomy.DeleteFlowType(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete flow type %q: %w", id, err)
	}

	s.notify(ev)

	return ev, nil
}

// ListBuckets returns all buckets ordered by name.
func (s *Service) ListBuckets(ctx context.Context) ([]domain.Bucket, error) {
	items, err := s.taxonomy.ListBuckets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list buckets: %w", err)
	}

	return items, nil
}

// SaveBucket persists a custom bucket and notifies AuditObservers.
func (s *Service) SaveBucket(
	ctx context.Context,
	b domain.Bucket,
	reason string,
) (domain.Bucket, domain.AuditEvent, error) {
	saved, ev, err := s.taxonomy.SaveBucket(ctx, b, reason)
	if err != nil {
		return domain.Bucket{}, domain.AuditEvent{}, fmt.Errorf("save bucket: %w", err)
	}

	s.notify(ev)

	return saved, ev, nil
}

// DeleteBucket removes an unused custom bucket and notifies AuditObservers.
func (s *Service) DeleteBucket(ctx context.Context, id, reason string) (domain.AuditEvent, error) {
	ev, err := s.taxonomy.DeleteBucket(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete bucket %q: %w", id, err)
	}

	s.notify(ev)

	return ev, nil
}

// ListMerchantGroups returns all merchant groups ordered by name.
func (s *Service) ListMerchantGroups(ctx context.Context) ([]domain.MerchantGroup, error) {
	items, err := s.taxonomy.ListMerchantGroups(ctx)
	if err != nil {
		return nil, fmt.Errorf("list merchant groups: %w", err)
	}

	return items, nil
}

// DeleteMerchantGroup removes an unused merchant group and notifies AuditObservers.
func (s *Service) DeleteMerchantGroup(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	ev, err := s.taxonomy.DeleteMerchantGroup(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete merchant group %q: %w", id, err)
	}

	s.notify(ev)

	return ev, nil
}

// ListCategorizationRules returns all categorization rules ordered by priority ASC, id ASC.
func (s *Service) ListCategorizationRules(
	ctx context.Context,
) ([]domain.CategorizationRule, error) {
	items, err := s.rules.ListCategorizationRules(ctx)
	if err != nil {
		return nil, fmt.Errorf("list categorization rules: %w", err)
	}

	return items, nil
}

// DeleteCategorizationRule deletes a categorization rule and notifies AuditObservers.
func (s *Service) DeleteCategorizationRule(
	ctx context.Context,
	id, reason string,
) (domain.AuditEvent, error) {
	ev, err := s.rules.DeleteCategorizationRule(ctx, id, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf("delete categorization rule %q: %w", id, err)
	}

	s.notify(ev)

	return ev, nil
}

// CreateRuleFromTransaction creates a categorization rule copying a
// transaction's taxonomy assignments and notifies AuditObservers.
func (s *Service) CreateRuleFromTransaction(
	ctx context.Context,
	txID, pattern string,
	mode domain.MatchMode,
	priority int,
	reason string,
) (domain.CategorizationRule, domain.AuditEvent, error) {
	rule, ev, err := s.rules.CreateRuleFromTransaction(ctx, txID, pattern, mode, priority, reason)
	if err != nil {
		return domain.CategorizationRule{}, domain.AuditEvent{}, fmt.Errorf(
			"create rule from transaction %q: %w",
			txID,
			err,
		)
	}

	s.notify(ev)

	return rule, ev, nil
}

// GetIncomeBaseline returns the annual IncomeBaseline for year if present.
func (s *Service) GetIncomeBaseline(
	ctx context.Context,
	year int,
) (domain.IncomeBaseline, bool, error) {
	baseline, found, err := s.income.GetIncomeBaseline(ctx, year)
	if err != nil {
		return domain.IncomeBaseline{}, false, fmt.Errorf("get income baseline %d: %w", year, err)
	}

	return baseline, found, nil
}

// UpsertIncomeBaseline validates and persists an annual IncomeBaseline and
// notifies AuditObservers.
func (s *Service) UpsertIncomeBaseline(
	ctx context.Context,
	baseline domain.IncomeBaseline,
	reason string,
) (domain.AuditEvent, error) {
	if err := ValidateIncomeBaseline(baseline); err != nil {
		return domain.AuditEvent{}, err
	}

	ev, err := s.income.UpsertIncomeBaseline(ctx, baseline, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf(
			"upsert income baseline %d: %w",
			baseline.Year,
			err,
		)
	}

	s.notify(ev)

	return ev, nil
}

// ListMonthlyIncomePeriods returns all monthly income periods for year ordered by month ASC.
func (s *Service) ListMonthlyIncomePeriods(
	ctx context.Context,
	year int,
) ([]domain.MonthlyIncomePeriod, error) {
	items, err := s.income.ListMonthlyIncomePeriods(ctx, year)
	if err != nil {
		return nil, fmt.Errorf("list monthly income periods %d: %w", year, err)
	}

	return items, nil
}

// SetMonthlyIncomeStatus transitions a monthly income period between Projected
// and Actual states and notifies AuditObservers.
func (s *Service) SetMonthlyIncomeStatus(
	ctx context.Context,
	year, month int,
	status domain.IncomePeriodStatus,
	reason string,
) (domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, err
	}

	if !status.Valid() {
		return domain.AuditEvent{}, fmt.Errorf(
			"monthly income status %q: %w",
			status,
			domain.ErrInvalidEnum,
		)
	}

	ev, err := s.income.SetMonthlyIncomeStatus(ctx, year, month, status, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf(
			"set monthly income status %04d-%02d: %w",
			year,
			month,
			err,
		)
	}

	s.notify(ev)

	return ev, nil
}

// EditMonthlyIncomeField validates and updates one editable monthly income
// period field, pins it as manually overridden, and notifies AuditObservers.
func (s *Service) EditMonthlyIncomeField(
	ctx context.Context,
	year, month int,
	field, newValue, reason string,
) (domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, err
	}

	if err := ValidateIncomePeriodEditableField(field); err != nil {
		return domain.AuditEvent{}, err
	}

	ev, err := s.income.EditMonthlyIncomeField(ctx, year, month, field, newValue, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf(
			"edit monthly income %04d-%02d field %q: %w",
			year,
			month,
			field,
			err,
		)
	}

	s.notify(ev)

	return ev, nil
}

// ResetMonthlyIncomeOverride unpins a manually overridden monthly income field
// and notifies AuditObservers.
func (s *Service) ResetMonthlyIncomeOverride(
	ctx context.Context,
	year, month int,
	field, reason string,
) (domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(year, month); err != nil {
		return domain.AuditEvent{}, err
	}

	if err := ValidateIncomePeriodEditableField(field); err != nil {
		return domain.AuditEvent{}, err
	}

	ev, err := s.income.ResetMonthlyIncomeOverride(ctx, year, month, field, reason)
	if err != nil {
		return domain.AuditEvent{}, fmt.Errorf(
			"reset monthly income %04d-%02d override %q: %w",
			year,
			month,
			field,
			err,
		)
	}

	s.notify(ev)

	return ev, nil
}

// ApplyBaselineToProjectedMonths recalculates unpinned fields of all projected
// months for year from the saved annual IncomeBaseline and notifies AuditObservers.
func (s *Service) ApplyBaselineToProjectedMonths(
	ctx context.Context,
	year int,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(year, 1); err != nil {
		return nil, err
	}

	events, err := s.income.ApplyBaselineToProjectedMonths(ctx, year, reason)
	if err != nil {
		return nil, fmt.Errorf("apply income baseline %d: %w", year, err)
	}

	for _, ev := range events {
		s.notify(ev)
	}

	return events, nil
}

// SyncMonthlyPeriodFromPayStubs recomputes unpinned monthly income totals from
// actual pay stubs for (year, month) and notifies AuditObservers.
func (s *Service) SyncMonthlyPeriodFromPayStubs(
	ctx context.Context,
	year, month int,
	reason string,
) ([]domain.AuditEvent, error) {
	if err := ValidateRateSchedulePeriod(year, month); err != nil {
		return nil, err
	}

	events, err := s.income.SyncMonthlyPeriodFromPayStubs(ctx, year, month, reason)
	if err != nil {
		return nil, fmt.Errorf("sync monthly income %04d-%02d from pay stubs: %w", year, month, err)
	}

	for _, ev := range events {
		s.notify(ev)
	}

	return events, nil
}

// ListCommittedBatchesWithArtifacts returns all committed batches alongside
// their immutable raw artifacts ordered by committed_at ASC, id ASC.
func (s *Service) ListCommittedBatchesWithArtifacts(
	ctx context.Context,
) ([]CommittedBatchArtifact, error) {
	items, err := s.replay.ListCommittedBatchesWithArtifacts(ctx)
	if err != nil {
		return nil, fmt.Errorf("list committed batches with artifacts: %w", err)
	}

	return items, nil
}

// ReadVaultSnapshot returns a complete, deterministically ordered read-only
// snapshot of every canonical table (and optionally raw_artifacts).
func (s *Service) ReadVaultSnapshot(
	ctx context.Context,
	includeRawArtifacts bool,
) (VaultSnapshot, error) {
	snap, err := s.exporter.ReadVaultSnapshot(ctx, includeRawArtifacts)
	if err != nil {
		return VaultSnapshot{}, fmt.Errorf("read vault snapshot: %w", err)
	}

	return snap, nil
}
