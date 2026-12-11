package domain

// Account represents a financial account tracked in the canonical ledger.
type Account struct {
	ID             string
	Institution    string
	Name           string
	MaskLast4      string
	AccountGroup   AccountGroup
	Management     AccountManagement
	TaxBucket      TaxBucket
	RateType       RateType
	AnnualRate     MicroPct
	Fee            MicroPct
	MonthlyContrib Money
	CurrentBalance Money
	Archived       bool
	CreatedAt      string
	UpdatedAt      string
}

// AccountRateSchedule represents a per-month rate and contribution override
// for an account.
type AccountRateSchedule struct {
	AccountID      string
	Year           int
	Month          int
	Rate           MicroPct
	MonthlyContrib Money
}

// Statement represents a periodic statement imported for an account.
type Statement struct {
	ID             string
	AccountID      string
	BatchID        string
	PeriodStart    Date
	PeriodEnd      Date
	OpeningBalance *Money
	ClosingBalance *Money
	Reconciled     bool
	CreatedAt      string
}

// Transaction represents a canonical ledger transaction line item.
type Transaction struct {
	ID                 string
	AccountID          string
	StatementID        string
	BatchID            string
	PostedDate         Date
	RawDescription     string
	DisplayDescription string
	Amount             Money
	RunningBalance     *Money
	FlowTypeID         string
	MerchantGroupID    string
	BucketID           string
	DedupeFingerprint  string
	OverriddenFields   []string
	CreatedAt          string
	UpdatedAt          string
}

// PayStub represents an imported or estimated compensation record.
type PayStub struct {
	ID                string
	BatchID           string
	PayDate           Date
	Source            string
	StubType          StubType
	Status            StubStatus
	Gross             Money
	PreTax            Money
	Fed               Money
	State             Money
	SS                Money
	Med               Money
	Net               Money
	DedupeFingerprint string
	OverriddenFields  []string
	CreatedAt         string
	UpdatedAt         string
}

// IncomeBaseline stores annual compensation assumptions used to project
// future monthly income periods and verify OASDI wage caps.
type IncomeBaseline struct {
	Year             int
	BaseSalary       Money
	AnnualBonus      Money
	BonusMonth       int
	PaychecksPerYear int
	FedRate          MicroPct
	StateRate        MicroPct
	SSRate           MicroPct
	SSWageCap        Money
	MedRate          MicroPct
	PreTaxAnnual     Money
}

// MonthlyIncomePeriod stores one calendar month of actual or projected income
// and tax withholdings.
type MonthlyIncomePeriod struct {
	Year             int
	Month            int
	Status           IncomePeriodStatus
	PaychecksCount   int
	Pay              Money
	Bonus            Money
	Passive          Money
	PreTax           Money
	Fed              Money
	State            Money
	SS               Money
	Med              Money
	OverriddenFields []string
}

// FlowType categorizes the cash-flow behavior of a transaction.
type FlowType struct {
	ID       string
	Name     string
	Behavior FlowBehavior
	IsPreset bool
}

// Bucket groups merchants and spending into high-level categories.
type Bucket struct {
	ID       string
	Name     string
	IsPreset bool
}

// MerchantGroup associates normalized merchants with a Bucket.
type MerchantGroup struct {
	ID       string
	BucketID string
	Name     string
}

// CategorizationRule automatically assigns flow types, merchant groups, and
// buckets to matching transactions.
type CategorizationRule struct {
	ID              string
	Priority        int
	Pattern         string
	MatchMode       MatchMode
	FlowTypeID      string
	MerchantGroupID string
	BucketID        string
	Enabled         bool
}

// RawArtifact represents an immutable raw import file stored in Layer 1.
type RawArtifact struct {
	SHA256           string
	SourceFormat     string
	SchemaVersion    int
	OriginalFilename string
	RawBytes         []byte
	ProfileJSON      string
	CreatedAt        string
}

// ImportBatch tracks the lifecycle state of a single import operation.
type ImportBatch struct {
	ID             string
	State          BatchStateName
	SourceFormat   string
	SchemaVersion  int
	ArtifactSHA256 string
	SummaryJSON    string
	CreatedAt      string
	CommittedAt    string
	RolledBackAt   string
}

// AuditEvent records a field-level mutation to a canonical ledger entity.
type AuditEvent struct {
	ID         string
	EntityType string
	EntityID   string
	FieldName  string
	OldValue   string
	NewValue   string
	Reason     string
	Source     AuditSource
	BatchID    string
	CreatedAt  string
}

// ContributionCap defines one annual cap for a named account contribution.
type ContributionCap struct {
	Year      int
	Label     string
	AccountID string
	AnnualCap Money
}
