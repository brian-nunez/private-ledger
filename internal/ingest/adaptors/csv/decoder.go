package csv

import (
	"bytes"
	stdcsv "encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

var _ adaptors.Decoder = (*Decoder)(nil)

// DecoderBuilder constructs a configured CSV Decoder using the Builder pattern.
type DecoderBuilder struct {
	profile    MappingProfile
	hasProfile bool
}

// Decoder parses strict profile-mapped CSV statements into canonical
// schema.ImportPayload values.
type Decoder struct {
	profile     MappingProfile
	profileJSON string
}

// NewDecoderBuilder returns an empty CSV DecoderBuilder.
func NewDecoderBuilder() *DecoderBuilder {
	return &DecoderBuilder{
		profile: MappingProfile{
			Account: AccountConfig{
				Institution:  "",
				Name:         "",
				MaskLast4:    "",
				AccountGroup: "",
				TaxBucket:    "",
			},
			DateLayout: "",
			InvertSign: false,
			Columns: ColumnMapping{
				Date:           "",
				Description:    "",
				Amount:         "",
				Debit:          "",
				Credit:         "",
				RunningBalance: "",
				ExternalID:     "",
			},
		},
		hasProfile: false,
	}
}

// WithProfile sets the MappingProfile used to decode CSV rows.
func (b *DecoderBuilder) WithProfile(profile MappingProfile) *DecoderBuilder {
	b.profile = profile
	b.hasProfile = true

	return b
}

// Build validates the configured MappingProfile and returns a ready Decoder.
func (b *DecoderBuilder) Build() (*Decoder, error) {
	if !b.hasProfile {
		return nil, fmt.Errorf("mapping profile is required: %w", ErrInvalidProfile)
	}

	if err := b.profile.Validate(); err != nil {
		return nil, err
	}

	raw, err := json.Marshal(b.profile)

	return &Decoder{profile: b.profile, profileJSON: string(raw)}, errors.Join(err)
}

// ProfileJSON returns the validated mapping used to interpret CSV bytes.
func (d *Decoder) ProfileJSON() string {
	return d.profileJSON
}

// WithProfileJSON constructs a decoder from an artifact’s stored mapping.
func (d *Decoder) WithProfileJSON(raw string) (adaptors.Decoder, error) {
	profile, err := ParseProfile([]byte(raw))
	if err != nil {
		return nil, err
	}

	return NewDecoderBuilder().WithProfile(profile).Build()
}

// Format returns the adapter's source format identifier ("csv").
func (d *Decoder) Format() string {
	return FormatName
}

// Decode strictly parses raw CSV bytes using the configured MappingProfile
// into a canonical schema.ImportPayload of type statement.
func (d *Decoder) Decode(raw []byte, originalFilename string) (*schema.ImportPayload, error) {
	if d.profileJSON == "" {
		return nil, fmt.Errorf("CSV mapping profile is required: %w", ErrInvalidProfile)
	}

	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("empty csv input: %w", ErrInvalidCSV)
	}

	sha := domain.SHA256Hex(raw)
	content := bytes.TrimPrefix(raw, []byte{0xEF, 0xBB, 0xBF})

	reader := stdcsv.NewReader(bytes.NewReader(content))
	reader.FieldsPerRecord = 0

	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("row 1 header: %w: %w", ErrInvalidCSV, err)
	}

	cols, err := resolveHeaderIndices(header, d.profile)
	if err != nil {
		return nil, err
	}

	txs, period, err := d.readAllRows(reader, cols)
	if err != nil {
		return nil, err
	}

	return &schema.ImportPayload{
		SchemaVersion:    schema.CurrentVersion,
		OriginalVersion:  schema.CurrentVersion,
		PayloadType:      domain.PayloadTypeStatement,
		SourceFormat:     FormatName,
		Source:           "csv:" + originalFilename,
		ExportedAt:       "",
		OriginalFilename: originalFilename,
		ArtifactSHA256:   sha,
		Metadata:         nil,
		Statement: &schema.StatementPayload{
			Account: schema.AccountRef{
				Institution:  d.profile.Account.Institution,
				Name:         d.profile.Account.Name,
				MaskLast4:    d.profile.Account.MaskLast4,
				AccountGroup: d.profile.Account.AccountGroup,
				TaxBucket:    d.profile.Account.TaxBucket,
			},
			Period:             period,
			OpeningBalance:     nil,
			ClosingBalance:     nil,
			MarketChangeAmount: nil,
			APYPct:             nil,
			Transactions:       txs,
		},
		PayStubs:        nil,
		AccountSnapshot: nil,
	}, nil
}

type resolvedColumns struct {
	dateIdx    int
	descIdx    int
	amountIdx  int
	debitIdx   int
	creditIdx  int
	balanceIdx int
	extIDIdx   int
}

type requiredHeaderTarget struct {
	name string
	dest *int
}

func resolveHeaderIndices(header []string, profile MappingProfile) (resolvedColumns, error) {
	byName, err := indexHeaderNames(header)
	if err != nil {
		return resolvedColumns{}, err
	}

	res := resolvedColumns{
		dateIdx: -1, descIdx: -1, amountIdx: -1,
		debitIdx: -1, creditIdx: -1, balanceIdx: -1, extIDIdx: -1,
	}

	required := []requiredHeaderTarget{
		{name: profile.Columns.Date, dest: &res.dateIdx},
		{name: profile.Columns.Description, dest: &res.descIdx},
	}

	if profile.isSplitDebitCredit() {
		required = append(
			required,
			requiredHeaderTarget{name: profile.Columns.Debit, dest: &res.debitIdx},
			requiredHeaderTarget{name: profile.Columns.Credit, dest: &res.creditIdx},
		)
	} else {
		required = append(required, requiredHeaderTarget{
			name: profile.Columns.Amount,
			dest: &res.amountIdx,
		})
	}

	for _, req := range required {
		idx, ok := byName[strings.TrimSpace(req.name)]
		if !ok {
			return resolvedColumns{}, fmt.Errorf(
				"row 1 missing required header %q: %w",
				req.name,
				ErrInvalidCSV,
			)
		}

		*req.dest = idx
	}

	if optErr := resolveOptionalHeader(
		byName,
		profile.Columns.RunningBalance,
		&res.balanceIdx,
	); optErr != nil {
		return resolvedColumns{}, optErr
	}

	if optErr := resolveOptionalHeader(
		byName,
		profile.Columns.ExternalID,
		&res.extIDIdx,
	); optErr != nil {
		return resolvedColumns{}, optErr
	}

	return res, nil
}

func indexHeaderNames(header []string) (map[string]int, error) {
	byName := make(map[string]int, len(header))
	for i, col := range header {
		trimmed := strings.TrimSpace(col)
		if _, dup := byName[trimmed]; dup {
			return nil, fmt.Errorf("row 1 duplicate header %q: %w", trimmed, ErrInvalidCSV)
		}

		byName[trimmed] = i
	}

	return byName, nil
}

func resolveOptionalHeader(byName map[string]int, colName string, dest *int) error {
	trimmed := strings.TrimSpace(colName)
	if trimmed == "" {
		return nil
	}

	idx, ok := byName[trimmed]
	if !ok {
		return fmt.Errorf("row 1 missing configured header %q: %w", colName, ErrInvalidCSV)
	}

	*dest = idx

	return nil
}

func (d *Decoder) readAllRows(
	reader *stdcsv.Reader,
	cols resolvedColumns,
) ([]schema.StatementTransaction, schema.PeriodRange, error) {
	var (
		txs     []schema.StatementTransaction
		minDate domain.Date
		maxDate domain.Date
	)

	for rowNum := 2; ; rowNum++ {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}

		if err != nil {
			return nil, schema.PeriodRange{}, fmt.Errorf(
				"row %d: %w: %w",
				rowNum,
				ErrInvalidCSV,
				err,
			)
		}

		tx, err := d.parseRow(rowNum, record, cols)
		if err != nil {
			return nil, schema.PeriodRange{}, err
		}

		if minDate.IsZero() || tx.PostedDate.Before(minDate) {
			minDate = tx.PostedDate
		}

		if maxDate.IsZero() || tx.PostedDate.After(maxDate) {
			maxDate = tx.PostedDate
		}

		txs = append(txs, tx)
	}

	if len(txs) == 0 {
		return nil, schema.PeriodRange{}, fmt.Errorf(
			"csv contains zero transaction rows: %w",
			ErrInvalidCSV,
		)
	}

	return txs, schema.PeriodRange{StartDate: minDate, EndDate: maxDate}, nil
}

func (d *Decoder) parseRow(
	rowNum int,
	record []string,
	cols resolvedColumns,
) (schema.StatementTransaction, error) {
	postedDate, err := parseCSVDate(record[cols.dateIdx], d.profile.DateLayout)
	if err != nil {
		return schema.StatementTransaction{}, fmt.Errorf(
			"row %d column %q: %w",
			rowNum,
			d.profile.Columns.Date,
			err,
		)
	}

	desc := strings.TrimSpace(record[cols.descIdx])
	if desc == "" {
		return schema.StatementTransaction{}, fmt.Errorf(
			"row %d column %q is empty: %w",
			rowNum,
			d.profile.Columns.Description,
			ErrInvalidCSV,
		)
	}

	amount, err := d.parseRowAmount(rowNum, record, cols)
	if err != nil {
		return schema.StatementTransaction{}, err
	}

	balVal, hasBal, err := parseOptionalBalance(
		rowNum,
		record,
		cols.balanceIdx,
		d.profile.Columns.RunningBalance,
	)
	if err != nil {
		return schema.StatementTransaction{}, err
	}

	var runningBal *domain.Money
	if hasBal {
		runningBal = &balVal
	}

	extID := ""
	if cols.extIDIdx >= 0 {
		extID = strings.TrimSpace(record[cols.extIDIdx])
	}

	return schema.StatementTransaction{
		PostedDate:        postedDate,
		Description:       desc,
		Amount:            amount,
		RunningBalance:    runningBal,
		ExternalID:        extID,
		SuggestedFlowType: "",
		SuggestedGroup:    "",
		SuggestedBucket:   "",
	}, nil
}

func (d *Decoder) parseRowAmount(
	rowNum int,
	record []string,
	cols resolvedColumns,
) (domain.Money, error) {
	if !d.profile.isSplitDebitCredit() {
		amt, err := parseCSVAmount(record[cols.amountIdx])
		if err != nil {
			return 0, fmt.Errorf(
				"row %d column %q: %w",
				rowNum,
				d.profile.Columns.Amount,
				err,
			)
		}

		if d.profile.InvertSign {
			amt = -amt
		}

		return amt, nil
	}

	return d.parseDebitCreditAmount(rowNum, record, cols)
}

func (d *Decoder) parseDebitCreditAmount(
	rowNum int,
	record []string,
	cols resolvedColumns,
) (domain.Money, error) {
	debitRaw := strings.TrimSpace(record[cols.debitIdx])
	creditRaw := strings.TrimSpace(record[cols.creditIdx])

	if (debitRaw == "" && creditRaw == "") || (debitRaw != "" && creditRaw != "") {
		return 0, fmt.Errorf(
			"row %d must populate exactly one of %q or %q: %w",
			rowNum,
			d.profile.Columns.Debit,
			d.profile.Columns.Credit,
			ErrInvalidCSV,
		)
	}

	var amt domain.Money

	if debitRaw != "" {
		parsed, err := parseCSVAmount(debitRaw)
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf(
				"row %d column %q invalid debit %q: %w",
				rowNum,
				d.profile.Columns.Debit,
				debitRaw,
				ErrInvalidCSV,
			)
		}

		amt = -parsed
	} else {
		parsed, err := parseCSVAmount(creditRaw)
		if err != nil || parsed < 0 {
			return 0, fmt.Errorf(
				"row %d column %q invalid credit %q: %w",
				rowNum,
				d.profile.Columns.Credit,
				creditRaw,
				ErrInvalidCSV,
			)
		}

		amt = parsed
	}

	if d.profile.InvertSign {
		amt = -amt
	}

	return amt, nil
}

func parseOptionalBalance(
	rowNum int,
	record []string,
	balanceIdx int,
	colName string,
) (domain.Money, bool, error) {
	if balanceIdx < 0 {
		return 0, false, nil
	}

	raw := strings.TrimSpace(record[balanceIdx])
	if raw == "" {
		return 0, false, nil
	}

	bal, err := parseCSVAmount(raw)
	if err != nil {
		return 0, false, fmt.Errorf("row %d column %q: %w", rowNum, colName, err)
	}

	return bal, true, nil
}

func parseCSVDate(raw, layout string) (domain.Date, error) {
	const datePartsCount = 3

	trimmed := strings.TrimSpace(raw)

	var iso string

	switch layout {
	case DateLayoutISO:
		iso = trimmed
	case DateLayoutUS:
		parts := strings.Split(trimmed, "/")
		if len(parts) != datePartsCount {
			return domain.Date{}, fmt.Errorf(
				"date %q does not match %s: %w",
				trimmed,
				layout,
				domain.ErrInvalidDate,
			)
		}

		iso = parts[2] + "-" + parts[0] + "-" + parts[1]
	default:
		parts := strings.Split(trimmed, "/")
		if len(parts) != datePartsCount {
			return domain.Date{}, fmt.Errorf(
				"date %q does not match %s: %w",
				trimmed,
				layout,
				domain.ErrInvalidDate,
			)
		}

		iso = parts[0] + "-" + parts[1] + "-" + parts[2]
	}

	parsed, err := domain.ParseDate(iso)
	if err != nil {
		return domain.Date{}, fmt.Errorf("parse date %q: %w", trimmed, err)
	}

	return parsed, nil
}

func parseCSVAmount(raw string) (domain.Money, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, fmt.Errorf("empty monetary value: %w", domain.ErrInvalidMoney)
	}

	negative := false

	if strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")") {
		negative = true
		s = strings.TrimSpace(s[1 : len(s)-1])

		if strings.ContainsAny(s, "-+()") {
			return 0, fmt.Errorf("ambiguous signed parentheses %q: %w", raw, domain.ErrInvalidMoney)
		}
	} else if strings.HasPrefix(s, "-") {
		negative = true
		s = strings.TrimSpace(s[1:])
	}

	s = strings.TrimSpace(strings.TrimPrefix(s, "$"))
	if strings.ContainsAny(s, "$-+()") {
		return 0, fmt.Errorf("malformed monetary value %q: %w", raw, domain.ErrInvalidMoney)
	}

	cleaned, err := stripValidatedCommas(s, raw)
	if err != nil {
		return 0, err
	}

	money, err := domain.ParseMoney(cleaned)
	if err != nil {
		return 0, fmt.Errorf("parse amount %q: %w", raw, err)
	}

	if negative {
		money = -money
	}

	return money, nil
}

func stripValidatedCommas(s, raw string) (string, error) {
	const commaGroupLen = 3

	if !strings.Contains(s, ",") {
		return s, nil
	}

	intPart, fracPart, hasDot := strings.Cut(s, ".")
	if strings.Contains(fracPart, ",") {
		return "", fmt.Errorf("comma in fractional digits %q: %w", raw, domain.ErrInvalidMoney)
	}

	groups := strings.Split(intPart, ",")
	if len(groups[0]) == 0 || len(groups[0]) > commaGroupLen {
		return "", fmt.Errorf("invalid comma grouping %q: %w", raw, domain.ErrInvalidMoney)
	}

	for _, g := range groups[1:] {
		if len(g) != commaGroupLen {
			return "", fmt.Errorf("invalid comma grouping %q: %w", raw, domain.ErrInvalidMoney)
		}
	}

	joined := strings.Join(groups, "")
	if hasDot {
		return joined + "." + fracPart, nil
	}

	return joined, nil
}
