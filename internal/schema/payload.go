// Package schema defines the canonical versioned import payload structures and
// the pure-function upcaster registry for backwards-compatible schema evolution.
package schema

import "github.com/brian-nunez/private-ledger/internal/domain"

// ImportPayload is the canonical in-memory representation of a decoded and
// upcasted import envelope.
type ImportPayload struct {
	SchemaVersion    int
	OriginalVersion  int
	PayloadType      domain.PayloadType
	Source           string
	SourceFormat     string
	ExportedAt       string
	ArtifactSHA256   string
	OriginalFilename string
	Metadata         map[string]any
	Statement        *StatementPayload
	PayStubs         *PayStubsPayload
	AccountSnapshot  *AccountSnapshotPayload
}

// AccountRef identifies an account referenced by a statement import.
type AccountRef struct {
	Institution  string
	Name         string
	MaskLast4    string
	AccountGroup domain.AccountGroup
	TaxBucket    domain.TaxBucket
}

// PeriodRange defines an inclusive calendar date window for a statement.
type PeriodRange struct {
	StartDate domain.Date
	EndDate   domain.Date
}

// StatementTransaction represents a single line item inside a StatementPayload.
type StatementTransaction struct {
	PostedDate        domain.Date
	Description       string
	Amount            domain.Money
	RunningBalance    *domain.Money
	ExternalID        string
	SuggestedFlowType string
	SuggestedGroup    string
	SuggestedBucket   string
}

// StatementPayload is the canonical body for PayloadTypeStatement.
type StatementPayload struct {
	Account            AccountRef
	Period             PeriodRange
	OpeningBalance     *domain.Money
	ClosingBalance     *domain.Money
	MarketChangeAmount *domain.Money
	APYPct             *domain.MicroPct
	Transactions       []StatementTransaction
}

// PayStubRecord represents one compensation record inside a PayStubsPayload.
type PayStubRecord struct {
	PayDate        domain.Date
	Source         string
	StubType       domain.StubType
	Status         domain.StubStatus
	Gross          domain.Money
	PreTax         domain.Money
	FederalTax     domain.Money
	StateTax       domain.Money
	SocialSecurity domain.Money
	Medicare       domain.Money
	Net            domain.Money
	ExternalID     string
}

// PayStubsPayload is the canonical body for PayloadTypePayStubs.
type PayStubsPayload struct {
	Records []PayStubRecord
}

// AccountSnapshotEntry captures point-in-time settings and balance for one account.
type AccountSnapshotEntry struct {
	Institution    string
	Name           string
	MaskLast4      string
	AccountGroup   domain.AccountGroup
	TaxBucket      domain.TaxBucket
	RateType       domain.RateType
	AnnualRate     domain.MicroPct
	Fee            domain.MicroPct
	MonthlyContrib domain.Money
	Balance        domain.Money
}

// AccountSnapshotPayload is the canonical body for PayloadTypeAccountSnapshot.
type AccountSnapshotPayload struct {
	AsOfDate domain.Date
	Accounts []AccountSnapshotEntry
}

// CurrentVersion is the latest canonical import envelope schema version.
const CurrentVersion = 1
