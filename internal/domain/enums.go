package domain

// AccountGroup classifies an account into high-level asset groups.
type AccountGroup string

// TaxBucket classifies an account's tax treatment.
type TaxBucket string

// RateType indicates whether an account's annual rate is APY or expected return.
type RateType string

// FlowBehavior classifies how a flow type affects cash flow and net worth.
type FlowBehavior string

// StubType classifies an income pay stub record.
type StubType string

// StubStatus indicates whether a pay stub record is actual or estimated.
type StubStatus string

// PayloadType identifies the typed body of an import envelope.
type PayloadType string

// BatchStateName identifies a state in the import batch lifecycle.
type BatchStateName string

// AuditSource identifies the origin of a canonical ledger mutation.
type AuditSource string

// MatchMode defines how a categorization rule matches transaction descriptions.
type MatchMode string

// IncomePeriodStatus indicates whether a monthly income period is actual or projected.
type IncomePeriodStatus string

const (
	// AccountGroupCash represents checking, savings, and cash equivalents.
	AccountGroupCash AccountGroup = "cash"
	// AccountGroupBrokerage represents taxable investment brokerage accounts.
	AccountGroupBrokerage AccountGroup = "brokerage"
	// AccountGroupRetirement represents tax-advantaged retirement accounts.
	AccountGroupRetirement AccountGroup = "retirement"

	// TaxBucketTaxable represents standard taxable accounts.
	TaxBucketTaxable TaxBucket = "taxable"
	// TaxBucketTaxDeferred represents traditional pre-tax retirement accounts.
	TaxBucketTaxDeferred TaxBucket = "tax_deferred"
	// TaxBucketTaxFree represents Roth or HSA tax-free accounts.
	TaxBucketTaxFree TaxBucket = "tax_free"

	// RateTypeAPY represents an annual percentage yield rate.
	RateTypeAPY RateType = "apy"
	// RateTypeReturn represents an expected annual investment return rate.
	RateTypeReturn RateType = "return"

	// FlowBehaviorSpending represents outflow expenses.
	FlowBehaviorSpending FlowBehavior = "spending"
	// FlowBehaviorInvested represents transfers into investment assets.
	FlowBehaviorInvested FlowBehavior = "invested"
	// FlowBehaviorNeutral represents internal transfers or non-spending movement.
	FlowBehaviorNeutral FlowBehavior = "neutral"
	// FlowBehaviorIncome represents inflows of income.
	FlowBehaviorIncome FlowBehavior = "income"

	// StubTypePaycheck represents regular payroll income.
	StubTypePaycheck StubType = "paycheck"
	// StubTypeBonus represents bonus compensation.
	StubTypeBonus StubType = "bonus"
	// StubTypePassive represents passive income (dividends, interest, rental).
	StubTypePassive StubType = "passive"

	// StubStatusActual represents a verified historical pay stub.
	StubStatusActual StubStatus = "actual"
	// StubStatusEstimated represents an estimated or projected pay stub.
	StubStatusEstimated StubStatus = "estimated"

	// PayloadTypeStatement represents a periodic account statement payload.
	PayloadTypeStatement PayloadType = "statement"
	// PayloadTypePayStubs represents a batch of pay stub records.
	PayloadTypePayStubs PayloadType = "pay_stubs"
	// PayloadTypeAccountSnapshot represents point-in-time account balances.
	PayloadTypeAccountSnapshot PayloadType = "account_snapshot"

	// BatchStateStaged indicates an artifact has been persisted but not verified.
	BatchStateStaged BatchStateName = "staged"
	// BatchStateVerified indicates verification succeeded with zero hard errors.
	BatchStateVerified BatchStateName = "verified"
	// BatchStateCommitted indicates the batch was atomically applied to the ledger.
	BatchStateCommitted BatchStateName = "committed"
	// BatchStateRejected indicates the batch failed verification or was rejected.
	BatchStateRejected BatchStateName = "rejected"
	// BatchStateRolledBack indicates a previously committed batch was reversed.
	BatchStateRolledBack BatchStateName = "rolled_back"

	// AuditSourceImport indicates a change introduced by an import batch.
	AuditSourceImport AuditSource = "import"
	// AuditSourceRule indicates a change applied by an auto-categorization rule.
	AuditSourceRule AuditSource = "rule"
	// AuditSourceManual indicates an explicit user edit.
	AuditSourceManual AuditSource = "manual"
	// AuditSourceRollback indicates a change reverted by rolling back a batch.
	AuditSourceRollback AuditSource = "rollback"

	// MatchModeContains matches when the pattern appears anywhere in text.
	MatchModeContains MatchMode = "contains"
	// MatchModePrefix matches when text starts with the pattern.
	MatchModePrefix MatchMode = "prefix"
	// MatchModeExact matches when text equals the pattern.
	MatchModeExact MatchMode = "exact"

	// IncomePeriodStatusActual represents a finalized actual monthly income period.
	IncomePeriodStatusActual IncomePeriodStatus = "actual"
	// IncomePeriodStatusProjected represents a baseline-projected monthly income period.
	IncomePeriodStatusProjected IncomePeriodStatus = "projected"
)

// Valid reports whether g is a recognized AccountGroup.
func (g AccountGroup) Valid() bool {
	switch g {
	case AccountGroupCash, AccountGroupBrokerage, AccountGroupRetirement:
		return true
	default:
		return false
	}
}

// Valid reports whether b is a recognized TaxBucket.
func (b TaxBucket) Valid() bool {
	switch b {
	case TaxBucketTaxable, TaxBucketTaxDeferred, TaxBucketTaxFree:
		return true
	default:
		return false
	}
}

// Valid reports whether r is a recognized RateType.
func (r RateType) Valid() bool {
	switch r {
	case RateTypeAPY, RateTypeReturn:
		return true
	default:
		return false
	}
}

// Valid reports whether f is a recognized FlowBehavior.
func (f FlowBehavior) Valid() bool {
	switch f {
	case FlowBehaviorSpending, FlowBehaviorInvested, FlowBehaviorNeutral, FlowBehaviorIncome:
		return true
	default:
		return false
	}
}

// Valid reports whether s is a recognized StubType.
func (s StubType) Valid() bool {
	switch s {
	case StubTypePaycheck, StubTypeBonus, StubTypePassive:
		return true
	default:
		return false
	}
}

// Valid reports whether s is a recognized StubStatus.
func (s StubStatus) Valid() bool {
	switch s {
	case StubStatusActual, StubStatusEstimated:
		return true
	default:
		return false
	}
}

// Valid reports whether p is a recognized PayloadType.
func (p PayloadType) Valid() bool {
	switch p {
	case PayloadTypeStatement, PayloadTypePayStubs, PayloadTypeAccountSnapshot:
		return true
	default:
		return false
	}
}

// Valid reports whether b is a recognized BatchStateName.
func (b BatchStateName) Valid() bool {
	switch b {
	case BatchStateStaged,
		BatchStateVerified,
		BatchStateCommitted,
		BatchStateRejected,
		BatchStateRolledBack:
		return true
	default:
		return false
	}
}

// Valid reports whether a is a recognized AuditSource.
func (a AuditSource) Valid() bool {
	switch a {
	case AuditSourceImport, AuditSourceRule, AuditSourceManual, AuditSourceRollback:
		return true
	default:
		return false
	}
}

// Valid reports whether m is a recognized MatchMode.
func (m MatchMode) Valid() bool {
	switch m {
	case MatchModeContains, MatchModePrefix, MatchModeExact:
		return true
	default:
		return false
	}
}

// Valid reports whether s is a recognized IncomePeriodStatus.
func (s IncomePeriodStatus) Valid() bool {
	switch s {
	case IncomePeriodStatusActual, IncomePeriodStatusProjected:
		return true
	default:
		return false
	}
}

// AccountManagement distinguishes managed and self-directed investment accounts.
type AccountManagement string

// Account management classifications use an empty value for unspecified accounts.
const (
	AccountManagementUnspecified  AccountManagement = ""
	AccountManagementManaged      AccountManagement = "managed"
	AccountManagementSelfDirected AccountManagement = "self_directed"
)

// Valid reports whether an account management classification is recognized.
func (m AccountManagement) Valid() bool {
	switch m {
	case AccountManagementUnspecified, AccountManagementManaged, AccountManagementSelfDirected:
		return true
	default:
		return false
	}
}
