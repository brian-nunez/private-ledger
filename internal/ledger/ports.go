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
	AccountID       string
	BatchID         string
	DateFrom        domain.Date
	DateTo          domain.Date
	BucketID        string
	FlowTypeID      string
	MerchantGroupID string
	OnlyOverridden  bool
	Search          string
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

// IntegrityIssue reports a single integrity error or warning found during a
// deep read-only vault check.
type IntegrityIssue struct {
	Code       string
	EntityType string
	EntityID   string
	Message    string
}

// VaultIntegrityReport summarizes all read-only storage and ledger integrity
// checks against a vault.
type VaultIntegrityReport struct {
	Healthy   bool
	ChecksRun []string
	Errors    []IntegrityIssue
	Warnings  []IntegrityIssue
}

const (
	// CodeSQLiteIntegrity indicates PRAGMA integrity_check did not return "ok".
	CodeSQLiteIntegrity = "sqlite_integrity"
	// CodeForeignKeyViolation indicates PRAGMA foreign_key_check found a violation.
	CodeForeignKeyViolation = "foreign_key_violation"
	// CodeMigrationChecksumMismatch indicates schema_migrations differs from embedded SQL.
	CodeMigrationChecksumMismatch = "migration_checksum_mismatch"
	// CodeRawArtifactChecksumMismatch indicates raw_artifacts.raw_bytes does not match sha256.
	CodeRawArtifactChecksumMismatch = "raw_artifact_checksum_mismatch"
	// CodeInvalidOverrideJSON indicates malformed or unknown fields in overridden_fields_json.
	CodeInvalidOverrideJSON = "invalid_override_json"
	// CodeBatchTimestampMissing indicates a committed or rolled-back batch lacks its timestamp.
	CodeBatchTimestampMissing = "batch_timestamp_missing"
	// CodeRolledBackBatchHasRows indicates a rolled-back batch still has canonical child rows.
	CodeRolledBackBatchHasRows = "rolled_back_batch_has_rows"
	// CodeStatementPostImportDrift indicates statement balance differs from its current transactions.
	CodeStatementPostImportDrift = "statement_post_import_drift"
)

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
	CheckIntegrity(ctx context.Context) (VaultIntegrityReport, error)
}

// AccountRepository provides audited account and monthly rate-schedule storage.
type AccountRepository interface {
	GetAccount(ctx context.Context, id string) (domain.Account, error)
	CreateAccount(
		ctx context.Context,
		acct domain.Account,
		reason string,
	) (domain.Account, domain.AuditEvent, error)
	EditAccountField(
		ctx context.Context,
		accountID, field, newValue, reason string,
	) (domain.AuditEvent, error)
	SetAccountArchived(
		ctx context.Context,
		accountID string,
		archived bool,
		reason string,
	) (domain.AuditEvent, error)
	ListAccountRateSchedules(
		ctx context.Context,
		accountID string,
		year int,
	) ([]domain.AccountRateSchedule, error)
	UpsertAccountRateSchedule(
		ctx context.Context,
		sched domain.AccountRateSchedule,
		reason string,
	) (domain.AuditEvent, error)
	FillForwardAccountRate(
		ctx context.Context,
		accountID string,
		year, fromMonth int,
		rate domain.MicroPct,
		monthlyContrib domain.Money,
		reason string,
	) ([]domain.AuditEvent, error)
	DeleteAccountRateSchedule(
		ctx context.Context,
		accountID string,
		year, month int,
		reason string,
	) (domain.AuditEvent, error)
}

// PayStubFilter narrows ListPayStubsFiltered queries.
type PayStubFilter struct {
	Year     int
	Month    int
	StubType domain.StubType
	Status   domain.StubStatus
	BatchID  string
}

// PayStubAmounts holds the complete set of monetary fields for an atomic
// pay-stub amount update satisfying gross - withholdings == net.
type PayStubAmounts struct {
	Gross  domain.Money
	PreTax domain.Money
	Fed    domain.Money
	State  domain.Money
	SS     domain.Money
	Med    domain.Money
	Net    domain.Money
}

// PayStubRepository provides audited pay-stub reads, edits, and override resets.
type PayStubRepository interface {
	GetPayStub(ctx context.Context, id string) (domain.PayStub, error)
	ListPayStubsFiltered(ctx context.Context, filter PayStubFilter) ([]domain.PayStub, error)
	EditPayStubField(
		ctx context.Context,
		id, field, newValue, reason string,
	) (domain.AuditEvent, error)
	EditPayStubAmounts(
		ctx context.Context,
		id string,
		amounts PayStubAmounts,
		reason string,
	) ([]domain.AuditEvent, error)
	ResetPayStubOverride(
		ctx context.Context,
		id, field, reason string,
	) (domain.AuditEvent, error)
}

// TaxonomyRepository provides audited CRUD for flow types, buckets, and
// merchant groups with preset and referential-integrity delete guards.
type TaxonomyRepository interface {
	ListFlowTypes(ctx context.Context) ([]domain.FlowType, error)
	SaveFlowType(
		ctx context.Context,
		ft domain.FlowType,
		reason string,
	) (domain.FlowType, domain.AuditEvent, error)
	DeleteFlowType(ctx context.Context, id, reason string) (domain.AuditEvent, error)
	ListBuckets(ctx context.Context) ([]domain.Bucket, error)
	SaveBucket(
		ctx context.Context,
		b domain.Bucket,
		reason string,
	) (domain.Bucket, domain.AuditEvent, error)
	DeleteBucket(ctx context.Context, id, reason string) (domain.AuditEvent, error)
	ListMerchantGroups(ctx context.Context) ([]domain.MerchantGroup, error)
	DeleteMerchantGroup(ctx context.Context, id, reason string) (domain.AuditEvent, error)
}

// RuleRepository provides categorization rule listing, deletion, and
// rule-from-transaction creation.
type RuleRepository interface {
	ListCategorizationRules(ctx context.Context) ([]domain.CategorizationRule, error)
	DeleteCategorizationRule(ctx context.Context, id, reason string) (domain.AuditEvent, error)
	CreateRuleFromTransaction(
		ctx context.Context,
		txID, pattern string,
		mode domain.MatchMode,
		priority int,
		reason string,
	) (domain.CategorizationRule, domain.AuditEvent, error)
}

// IncomeRepository provides audited persistence for annual income baselines
// and monthly income periods.
type IncomeRepository interface {
	GetIncomeBaseline(ctx context.Context, year int) (domain.IncomeBaseline, bool, error)
	UpsertIncomeBaseline(
		ctx context.Context,
		baseline domain.IncomeBaseline,
		reason string,
	) (domain.AuditEvent, error)
	ListMonthlyIncomePeriods(ctx context.Context, year int) ([]domain.MonthlyIncomePeriod, error)
	SetMonthlyIncomeStatus(
		ctx context.Context,
		year, month int,
		status domain.IncomePeriodStatus,
		reason string,
	) (domain.AuditEvent, error)
	EditMonthlyIncomeField(
		ctx context.Context,
		year, month int,
		field, newValue, reason string,
	) (domain.AuditEvent, error)
	ResetMonthlyIncomeOverride(
		ctx context.Context,
		year, month int,
		field, reason string,
	) (domain.AuditEvent, error)
	ApplyBaselineToProjectedMonths(
		ctx context.Context,
		year int,
		reason string,
	) ([]domain.AuditEvent, error)
	SyncMonthlyPeriodFromPayStubs(
		ctx context.Context,
		year, month int,
		reason string,
	) ([]domain.AuditEvent, error)
}

// CommittedBatchArtifact pairs a committed ImportBatch with its immutable
// RawArtifact for deterministic replay verification.
type CommittedBatchArtifact struct {
	Batch    domain.ImportBatch
	Artifact domain.RawArtifact
}

// ReplayArtifactReader loads committed batches and their raw artifacts in
// deterministic chronological replay order (committed_at ASC, id ASC).
type ReplayArtifactReader interface {
	ListCommittedBatchesWithArtifacts(ctx context.Context) ([]CommittedBatchArtifact, error)
}

// AccountSnapshotChange preserves the prior state needed to reverse a snapshot.
type AccountSnapshotChange struct {
	ID                          string
	BatchID                     string
	AccountID                   string
	Action                      string
	PreviousBalance             *domain.Money
	PreviousAnnualRate          *domain.MicroPct
	PreviousFee                 *domain.MicroPct
	PreviousMonthlyContribution *domain.Money
	PreviousRateType            *string
	PreviousAccountGroup        *string
	PreviousTaxBucket           *string
	NewBalance                  domain.Money
	CreatedAt                   string
}

// VaultSnapshot holds a complete, deterministically ordered read-only copy of
// every canonical table (and optionally Layer 1 raw_artifacts) for lossless export.
type VaultSnapshot struct {
	AccountSnapshotChanges []AccountSnapshotChange
	Accounts               []domain.Account
	ContributionCaps       []domain.ContributionCap
	AccountRateSchedules   []domain.AccountRateSchedule
	Statements             []domain.Statement
	Transactions           []domain.Transaction
	PayStubs               []domain.PayStub
	IncomeBaselines        []domain.IncomeBaseline
	MonthlyIncomePeriods   []domain.MonthlyIncomePeriod
	FlowTypes              []domain.FlowType
	Buckets                []domain.Bucket
	MerchantGroups         []domain.MerchantGroup
	CategorizationRules    []domain.CategorizationRule
	ImportBatches          []domain.ImportBatch
	AuditEvents            []domain.AuditEvent
	RawArtifacts           []domain.RawArtifact
}

// ExportSnapshotReader loads a consistent read-only VaultSnapshot for lossless export.
type ExportSnapshotReader interface {
	ReadVaultSnapshot(ctx context.Context, includeRawArtifacts bool) (VaultSnapshot, error)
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

	// PayStubFieldSource is the editable pay-stub source field.
	PayStubFieldSource = "source"
	// PayStubFieldStubType is the editable pay-stub stub_type field.
	PayStubFieldStubType = "stub_type"
	// PayStubFieldStatus is the editable pay-stub status field.
	PayStubFieldStatus = "status"
	// PayStubFieldGrossCents is the editable pay-stub gross_cents field.
	PayStubFieldGrossCents = "gross_cents"
	// PayStubFieldPreTaxCents is the editable pay-stub pre_tax_cents field.
	PayStubFieldPreTaxCents = "pre_tax_cents"
	// PayStubFieldFedCents is the editable pay-stub fed_cents field.
	PayStubFieldFedCents = "fed_cents"
	// PayStubFieldStateCents is the editable pay-stub state_cents field.
	PayStubFieldStateCents = "state_cents"
	// PayStubFieldSSCents is the editable pay-stub ss_cents field.
	PayStubFieldSSCents = "ss_cents"
	// PayStubFieldMedCents is the editable pay-stub med_cents field.
	PayStubFieldMedCents = "med_cents"
	// PayStubFieldNetCents is the editable pay-stub net_cents field.
	PayStubFieldNetCents = "net_cents"

	// AccountFieldInstitution is the editable account institution field.
	AccountFieldInstitution = "institution"
	// AccountFieldName is the editable account name field.
	AccountFieldName = "name"
	// AccountFieldMaskLast4 is the editable account mask_last4 field.
	AccountFieldMaskLast4 = "mask_last4"
	// AccountFieldAccountGroup is the editable account account_group field.
	AccountFieldAccountGroup = "account_group"
	// AccountFieldManagement is the editable account management field.
	AccountFieldManagement = "management"
	// AccountFieldTaxBucket is the editable account tax_bucket field.
	AccountFieldTaxBucket = "tax_bucket"
	// AccountFieldRateType is the editable account rate_type field.
	AccountFieldRateType = "rate_type"
	// AccountFieldAnnualRateMicroPct is the editable account annual_rate_micro_pct field.
	AccountFieldAnnualRateMicroPct = "annual_rate_micro_pct"
	// AccountFieldFeeMicroPct is the editable account fee_micro_pct field.
	AccountFieldFeeMicroPct = "fee_micro_pct"
	// AccountFieldMonthlyContribCents is the editable account monthly_contrib_cents field.
	AccountFieldMonthlyContribCents = "monthly_contrib_cents"
	// AccountFieldCurrentBalanceCents is the editable account current_balance_cents field.
	AccountFieldCurrentBalanceCents = "current_balance_cents"

	// IncomePeriodFieldPaychecksCount is the editable monthly paychecks_count field.
	IncomePeriodFieldPaychecksCount = "paychecks_count"
	// IncomePeriodFieldPayCents is the editable monthly pay_cents field.
	IncomePeriodFieldPayCents = "pay_cents"
	// IncomePeriodFieldBonusCents is the editable monthly bonus_cents field.
	IncomePeriodFieldBonusCents = "bonus_cents"
	// IncomePeriodFieldPassiveCents is the editable monthly passive_cents field.
	IncomePeriodFieldPassiveCents = "passive_cents"
	// IncomePeriodFieldPreTaxCents is the editable monthly pre_tax_cents field.
	IncomePeriodFieldPreTaxCents = "pre_tax_cents"
	// IncomePeriodFieldFedCents is the editable monthly fed_cents field.
	IncomePeriodFieldFedCents = "fed_cents"
	// IncomePeriodFieldStateCents is the editable monthly state_cents field.
	IncomePeriodFieldStateCents = "state_cents"
	// IncomePeriodFieldSSCents is the editable monthly ss_cents field.
	IncomePeriodFieldSSCents = "ss_cents"
	// IncomePeriodFieldMedCents is the editable monthly med_cents field.
	IncomePeriodFieldMedCents = "med_cents"
)

var (
	// ErrInvalidField indicates an unsupported editable ledger field name.
	ErrInvalidField = errors.New("invalid editable field")
	// ErrInvalidConfig indicates a missing dependency on ServiceBuilder.
	ErrInvalidConfig = errors.New("invalid ledger service configuration")
)

// SnapshotBalance pairs a committed snapshot change with its original artifact.
type SnapshotBalance struct {
	AccountID string
	BatchID   string
	Balance   domain.Money
	Raw       []byte
}

// OverviewSnapshot holds the canonical rows and snapshot changes read together.
type OverviewSnapshot struct {
	VaultSnapshot

	SnapshotBalances []SnapshotBalance
}

// OverviewReader reads a consistent view of records needed by overview analytics.
type OverviewReader interface {
	ReadOverviewSnapshot(ctx context.Context) (OverviewSnapshot, error)
}

// ContributionCapWriter atomically saves a limitConfig and its audit event.
type ContributionCapWriter interface {
	SaveContributionCap(
		ctx context.Context,
		limitConfig domain.ContributionCap,
		reason string,
	) (domain.AuditEvent, error)
}
