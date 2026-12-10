package jsonv1

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

type moneyString domain.Money

type rateString domain.MicroPct

type dateString domain.Date

type envelopeDTO struct {
	SchemaVersion int             `json:"schema_version"`
	PayloadType   string          `json:"payload_type"`
	Source        string          `json:"source"`
	ExportedAt    string          `json:"exported_at"`
	Metadata      map[string]any  `json:"metadata"`
	Payload       json.RawMessage `json:"payload"`
}

type accountRefDTO struct {
	Institution  string `json:"institution"`
	Name         string `json:"name"`
	MaskLast4    string `json:"mask_last4"`
	AccountGroup string `json:"account_group"`
	TaxBucket    string `json:"tax_bucket"`
}

type periodDTO struct {
	StartDate *dateString `json:"start_date"`
	EndDate   *dateString `json:"end_date"`
}

type statementTxDTO struct {
	PostedDate        *dateString  `json:"posted_date"`
	Description       string       `json:"description"`
	Amount            *moneyString `json:"amount"`
	RunningBalance    *moneyString `json:"running_balance"`
	ExternalID        string       `json:"external_id"`
	SuggestedFlowType string       `json:"suggested_flow_type"`
	SuggestedGroup    string       `json:"suggested_group"`
	SuggestedBucket   string       `json:"suggested_bucket"`
}

type statementDTO struct {
	Account            *accountRefDTO   `json:"account"`
	Period             *periodDTO       `json:"period"`
	OpeningBalance     *moneyString     `json:"opening_balance"`
	ClosingBalance     *moneyString     `json:"closing_balance"`
	MarketChangeAmount *moneyString     `json:"market_change_amount"`
	APYPct             *rateString      `json:"apy_pct"`
	Transactions       []statementTxDTO `json:"transactions"`
}

type payStubRecordDTO struct {
	PayDate        *dateString  `json:"pay_date"`
	Source         string       `json:"source"`
	StubType       string       `json:"stub_type"`
	Status         string       `json:"status"`
	Gross          *moneyString `json:"gross"`
	PreTax         *moneyString `json:"pre_tax"`
	FederalTax     *moneyString `json:"federal_tax"`
	StateTax       *moneyString `json:"state_tax"`
	SocialSecurity *moneyString `json:"social_security"`
	Medicare       *moneyString `json:"medicare"`
	Net            *moneyString `json:"net"`
	ExternalID     string       `json:"external_id"`
}

type payStubsDTO struct {
	Records []payStubRecordDTO `json:"records"`
}

type accountSnapshotEntryDTO struct {
	Institution    string       `json:"institution"`
	Name           string       `json:"name"`
	MaskLast4      string       `json:"mask_last4"`
	AccountGroup   string       `json:"account_group"`
	TaxBucket      string       `json:"tax_bucket"`
	RateType       string       `json:"rate_type"`
	AnnualRatePct  *rateString  `json:"annual_rate_pct"`
	FeePct         *rateString  `json:"fee_pct"`
	MonthlyContrib *moneyString `json:"monthly_contrib"`
	Balance        *moneyString `json:"balance"`
}

type accountSnapshotDTO struct {
	AsOfDate *dateString               `json:"as_of_date"`
	Accounts []accountSnapshotEntryDTO `json:"accounts"`
}

func (m *moneyString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return fmt.Errorf("money value must be a JSON string: %w", domain.ErrInvalidMoney)
	}

	var raw string
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return fmt.Errorf("unmarshal money string: %w", domain.ErrInvalidMoney)
	}

	parsed, err := domain.ParseMoney(raw)
	if err != nil {
		return fmt.Errorf("parse money %q: %w", raw, err)
	}

	*m = moneyString(parsed)

	return nil
}

func (r *rateString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return fmt.Errorf("rate value must be a JSON string: %w", domain.ErrInvalidRate)
	}

	var raw string
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return fmt.Errorf("unmarshal rate string: %w", domain.ErrInvalidRate)
	}

	parsed, err := domain.ParseMicroPct(raw)
	if err != nil {
		return fmt.Errorf("parse rate %q: %w", raw, err)
	}

	*r = rateString(parsed)

	return nil
}

func (d *dateString) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return fmt.Errorf("date value must be a JSON string: %w", domain.ErrInvalidDate)
	}

	var raw string
	if err := json.Unmarshal(trimmed, &raw); err != nil {
		return fmt.Errorf("unmarshal date string: %w", domain.ErrInvalidDate)
	}

	parsed, err := domain.ParseDate(raw)
	if err != nil {
		return fmt.Errorf("parse date %q: %w", raw, err)
	}

	*d = dateString(parsed)

	return nil
}
