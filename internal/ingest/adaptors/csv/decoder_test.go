package csv_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors"
	csvadaptor "github.com/brian-nunez/private-ledger/internal/ingest/adaptors/csv"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func mustReadFixture(t *testing.T, name string) []byte {
	t.Helper()

	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}

	return data
}

func checkingProfile() csvadaptor.MappingProfile {
	return csvadaptor.MappingProfile{
		Account: csvadaptor.AccountConfig{
			Institution:  "Chase",
			Name:         "Checking",
			MaskLast4:    "1234",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
		},
		DateLayout: csvadaptor.DateLayoutISO,
		Columns: csvadaptor.ColumnMapping{
			Date:           "Date",
			Description:    "Description",
			Amount:         "Amount",
			RunningBalance: "Balance",
			ExternalID:     "Ref",
		},
	}
}

func TestParseProfileValidAndInvalid(t *testing.T) {
	t.Parallel()

	validJSON := []byte(`{
		"account": {
			"institution": "Chase",
			"name": "Checking",
			"mask_last4": "1234",
			"account_group": "cash",
			"tax_bucket": "taxable"
		},
		"date_layout": "YYYY-MM-DD",
		"columns": {
			"date": "Date",
			"description": "Description",
			"amount": "Amount"
		}
	}`)

	prof, err := csvadaptor.ParseProfile(validJSON)
	if err != nil || prof.Account.Institution != "Chase" {
		t.Fatalf("ParseProfile valid = (%+v, %v)", prof, err)
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"empty", "   "},
		{"bad json", "{bad"},
		{"unknown field", `{"unknown":1}`},
		{"trailing data", string(validJSON) + `{}`},
		{
			"missing institution",
			`{"account":{"name":"X","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"D","description":"M","amount":"A"}}`,
		},
		{
			"missing name",
			`{"account":{"institution":"X","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"D","description":"M","amount":"A"}}`,
		},
		{
			"bad group",
			`{"account":{"institution":"X","name":"Y","account_group":"bad","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"D","description":"M","amount":"A"}}`,
		},
		{
			"bad tax bucket",
			`{"account":{"institution":"X","name":"Y","account_group":"cash","tax_bucket":"bad"},"date_layout":"YYYY-MM-DD","columns":{"date":"D","description":"M","amount":"A"}}`,
		},
		{
			"bad date layout",
			`{"account":{"institution":"X","name":"Y","account_group":"cash","tax_bucket":"taxable"},"date_layout":"DD-MM-YYYY","columns":{"date":"D","description":"M","amount":"A"}}`,
		},
		{
			"missing date col",
			`{"account":{"institution":"X","name":"Y","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"description":"M","amount":"A"}}`,
		},
		{
			"missing desc col",
			`{"account":{"institution":"X","name":"Y","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"D","amount":"A"}}`,
		},
		{
			"both amount and debit",
			`{"account":{"institution":"X","name":"Y","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"D","description":"M","amount":"A","debit":"Dr"}}`,
		},
		{
			"only debit without credit",
			`{"account":{"institution":"X","name":"Y","account_group":"cash","tax_bucket":"taxable"},"date_layout":"YYYY-MM-DD","columns":{"date":"D","description":"M","debit":"Dr"}}`,
		},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, parseErr := csvadaptor.ParseProfile([]byte(tc.raw)); !errors.Is(
				parseErr,
				csvadaptor.ErrInvalidProfile,
			) {
				t.Fatalf("ParseProfile(%s) = %v, want ErrInvalidProfile", tc.name, parseErr)
			}
		})
	}
}

func TestDecoderBuildErrors(t *testing.T) {
	t.Parallel()

	if _, err := csvadaptor.NewDecoderBuilder().Build(); !errors.Is(
		err,
		csvadaptor.ErrInvalidProfile,
	) {
		t.Fatalf("Build without profile = %v, want ErrInvalidProfile", err)
	}

	if _, err := csvadaptor.NewDecoderBuilder().
		WithProfile(csvadaptor.MappingProfile{}).
		Build(); !errors.Is(
		err,
		csvadaptor.ErrInvalidProfile,
	) {
		t.Fatalf("Build with invalid profile = %v, want ErrInvalidProfile", err)
	}
}

func TestDecodeCheckingCreditCardAndDebitCreditFixtures(t *testing.T) {
	t.Parallel()

	// 1. Checking fixture with $, commas, ($45.20), running balance, external_id, and BOM.
	dec := mustBuildCSVDecoder(t, checkingProfile())

	if dec.Format() != csvadaptor.FormatName {
		t.Fatalf("Format() = %q, want %q", dec.Format(), csvadaptor.FormatName)
	}

	rawWithBOM := append([]byte{0xEF, 0xBB, 0xBF}, mustReadFixture(t, "checking.csv")...)

	payload, err := dec.Decode(rawWithBOM, "checking.csv")
	if err != nil {
		t.Fatalf("Decode checking: %v", err)
	}

	if payload.SourceFormat != csvadaptor.FormatName ||
		payload.SchemaVersion != schema.CurrentVersion ||
		payload.PayloadType != domain.PayloadTypeStatement ||
		payload.ArtifactSHA256 != domain.SHA256Hex(rawWithBOM) {
		t.Fatalf("unexpected envelope metadata: %+v", payload)
	}

	txs := payload.Statement.Transactions
	if len(txs) != 3 || txs[0].Amount != 350_000 || txs[1].Amount != -4_520 ||
		txs[2].Amount != -12_050 ||
		*txs[0].RunningBalance != 550_000 ||
		txs[1].ExternalID != "ref-2" {
		t.Fatalf("unexpected checking transactions: %+v", txs)
	}
}

func TestDecodeCreditCardAndDebitCreditFixtures(t *testing.T) {
	t.Parallel()

	// Credit card fixture (MM/DD/YYYY, invert_sign: true).
	ccDec := mustBuildCSVDecoder(t, csvadaptor.MappingProfile{
		Account: csvadaptor.AccountConfig{
			Institution:  "Amex",
			Name:         "Gold",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
		},
		DateLayout: csvadaptor.DateLayoutUS,
		InvertSign: true,
		Columns: csvadaptor.ColumnMapping{
			Date:        "Transaction Date",
			Description: "Merchant",
			Amount:      "Charge",
		},
	})

	ccPayload, err := ccDec.Decode(mustReadFixture(t, "credit_card.csv"), "credit_card.csv")
	if err != nil {
		t.Fatalf("Decode cc: %v", err)
	}

	ccTxs := ccPayload.Statement.Transactions
	if len(ccTxs) != 2 || ccTxs[0].Amount != -675 || ccTxs[1].Amount != 50_000 ||
		ccTxs[0].PostedDate.String() != "2026-11-02" {
		t.Fatalf("unexpected cc transactions: %+v", ccTxs)
	}

	// Debit/Credit split fixture (YYYY/MM/DD).
	dcDec := mustBuildCSVDecoder(t, csvadaptor.MappingProfile{
		Account: csvadaptor.AccountConfig{
			Institution:  "BofA",
			Name:         "Checking",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
		},
		DateLayout: csvadaptor.DateLayoutSlash,
		InvertSign: true,
		Columns: csvadaptor.ColumnMapping{
			Date:        "Posted",
			Description: "Memo",
			Debit:       "Debit",
			Credit:      "Credit",
		},
	})

	dcPayload, err := dcDec.Decode(mustReadFixture(t, "debit_credit.csv"), "debit_credit.csv")
	if err != nil {
		t.Fatalf("Decode dc: %v", err)
	}

	// InvertSign flips debit (-8240 -> +8240) and credit (+210000 -> -210000).
	dcTxs := dcPayload.Statement.Transactions
	if len(dcTxs) != 2 || dcTxs[0].Amount != 8_240 || dcTxs[1].Amount != -210_000 {
		t.Fatalf("unexpected dc transactions: %+v", dcTxs)
	}
}

func mustBuildCSVDecoder(t *testing.T, prof csvadaptor.MappingProfile) *csvadaptor.Decoder {
	t.Helper()

	dec, err := csvadaptor.NewDecoderBuilder().WithProfile(prof).Build()
	if err != nil {
		t.Fatalf("Build csv decoder: %v", err)
	}

	return dec
}

func TestDecodeCSVHeaderAndRowErrorCases(t *testing.T) {
	t.Parallel()

	dec, err := csvadaptor.NewDecoderBuilder().WithProfile(checkingProfile()).Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	cases := []struct {
		name    string
		csv     string
		wantSub string
	}{
		{"empty", "   ", "empty csv"},
		{"bad quote in header", "\"unterminated\n", "row 1"},
		{
			"duplicate header",
			"Date,Date,Description,Amount,Balance,Ref\n2026-11-01,2026-11-01,A,1.00,,\n",
			"duplicate header",
		},
		{
			"missing required header",
			"Date,Description,Balance,Ref\n2026-11-01,A,,\n",
			"missing required header",
		},
		{
			"missing optional balance header",
			"Date,Description,Amount,Ref\n2026-11-01,A,1.00,\n",
			"missing configured header",
		},
		{
			"missing optional extid header",
			"Date,Description,Amount,Balance\n2026-11-01,A,1.00,\n",
			"missing configured header",
		},
		{"zero rows", "Date,Description,Amount,Balance,Ref\n", "zero transaction rows"},
		{"ragged row", "Date,Description,Amount,Balance,Ref\n2026-11-01,A,1.00\n", "row 2"},
		{"bad date", "Date,Description,Amount,Balance,Ref\n2026-99-99,A,1.00,,\n", "row 2"},
		{"empty desc", "Date,Description,Amount,Balance,Ref\n2026-11-01,  ,1.00,,\n", "row 2"},
		{"empty amount", "Date,Description,Amount,Balance,Ref\n2026-11-01,A,  ,,\n", "row 2"},
		{
			"ambiguous paren minus",
			"Date,Description,Amount,Balance,Ref\n2026-11-01,A,(-$45.20),,\n",
			"row 2",
		},
		{
			"extra dollar sign",
			"Date,Description,Amount,Balance,Ref\n2026-11-01,A,$$45.20,,\n",
			"row 2",
		},
		{
			"comma in frac",
			"Date,Description,Amount,Balance,Ref\n2026-11-01,A,\"1,000.5,0\",,\n",
			"row 2",
		},
		{
			"bad comma leading",
			"Date,Description,Amount,Balance,Ref\n2026-11-01,A,\",100.00\",,\n",
			"row 2",
		},
		{
			"bad comma group",
			"Date,Description,Amount,Balance,Ref\n2026-11-01,A,\"1,23.00\",,\n",
			"row 2",
		},
		{
			"three frac digits",
			"Date,Description,Amount,Balance,Ref\n2026-11-01,A,12.345,,\n",
			"row 2",
		},
		{"bad balance", "Date,Description,Amount,Balance,Ref\n2026-11-01,A,10.00,bad,\n", "row 2"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, decErr := dec.Decode([]byte(tc.csv), tc.name+".csv")
			if decErr == nil || !strings.Contains(decErr.Error(), tc.wantSub) {
				t.Fatalf("Decode(%s) err = %v, want substring %q", tc.name, decErr, tc.wantSub)
			}
		})
	}
}

func TestDecodeDebitCreditAndDateLayoutErrors(t *testing.T) {
	t.Parallel()

	// Bad US and Slash date formats.
	usDec := mustBuildCSVDecoder(t, csvadaptor.MappingProfile{
		Account: csvadaptor.AccountConfig{
			Institution:  "X",
			Name:         "Y",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
		},
		DateLayout: csvadaptor.DateLayoutUS,
		Columns:    csvadaptor.ColumnMapping{Date: "Date", Description: "Desc", Amount: "Amt"},
	})

	if _, err := usDec.Decode([]byte("Date,Desc,Amt\n2026-11-01,A,10.00\n"), "us.csv"); err == nil {
		t.Fatal("expected US date layout error")
	}

	slashDec := mustBuildCSVDecoder(t, csvadaptor.MappingProfile{
		Account: csvadaptor.AccountConfig{
			Institution:  "X",
			Name:         "Y",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
		},
		DateLayout: csvadaptor.DateLayoutSlash,
		Columns: csvadaptor.ColumnMapping{
			Date:        "Date",
			Description: "Desc",
			Debit:       "Dr",
			Credit:      "Cr",
		},
	})

	dcCases := []struct {
		name string
		csv  string
	}{
		{"bad slash date", "Date,Desc,Dr,Cr\n2026-11-01,A,10.00,\n"},
		{"both debit and credit", "Date,Desc,Dr,Cr\n2026/11/01,A,10.00,5.00\n"},
		{"neither debit nor credit", "Date,Desc,Dr,Cr\n2026/11/01,A,,\n"},
		{"negative debit", "Date,Desc,Dr,Cr\n2026/11/01,A,-10.00,\n"},
		{"negative credit", "Date,Desc,Dr,Cr\n2026/11/01,A,,-10.00\n"},
	}

	for _, tc := range dcCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			if _, err := slashDec.Decode([]byte(tc.csv), tc.name+".csv"); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}

	// Integer comma grouping without decimal point (e.g. "1,000") succeeds.
	okDec := mustBuildCSVDecoder(t, csvadaptor.MappingProfile{
		Account: csvadaptor.AccountConfig{
			Institution:  "X",
			Name:         "Y",
			AccountGroup: domain.AccountGroupCash,
			TaxBucket:    domain.TaxBucketTaxable,
		},
		DateLayout: csvadaptor.DateLayoutISO,
		Columns:    csvadaptor.ColumnMapping{Date: "Date", Description: "Desc", Amount: "Amt"},
	})

	p, err := okDec.Decode(
		[]byte("Date,Desc,Amt\n2026-11-10,Late,\"1,000\"\n2026-11-01,Early,50\n"),
		"ok.csv",
	)
	if err != nil || p.Statement.Transactions[0].Amount != 100_000 ||
		p.Statement.Period.StartDate.String() != "2026-11-01" ||
		p.Statement.Period.EndDate.String() != "2026-11-10" {
		t.Fatalf("unexpected ok decode: (%+v, %v)", p, err)
	}

	chkDec := mustBuildCSVDecoder(t, checkingProfile())

	pEmptyBal, err := chkDec.Decode(
		[]byte("Date,Description,Amount,Balance,Ref\n2026-11-01,Coffee,-4.50,,r1\n"),
		"empty-bal.csv",
	)
	if err != nil || pEmptyBal.Statement.Transactions[0].RunningBalance != nil {
		t.Fatalf("expected nil RunningBalance, got (%+v, %v)", pEmptyBal, err)
	}
}

func TestZeroCSVDecoderRequiresProfile(t *testing.T) {
	t.Parallel()

	decoder := &csvadaptor.Decoder{}
	if _, err := decoder.Decode(
		[]byte("Date,Description,Amount"),
		"statement.csv",
	); !errors.Is(
		err,
		csvadaptor.ErrInvalidProfile,
	) {
		t.Fatalf("decode without mapping: %v", err)
	}
}

func TestCSVDecoderProfileRoundTrip(t *testing.T) {
	t.Parallel()

	unconfigured := &csvadaptor.Decoder{}
	if _, err := unconfigured.WithProfileJSON(""); !errors.Is(err, csvadaptor.ErrInvalidProfile) {
		t.Fatalf("missing stored profile: %v", err)
	}

	profile := `{
		"account":{"institution":"Bank","name":"Checking","account_group":"cash","tax_bucket":"taxable"},
		"date_layout":"YYYY-MM-DD",
		"invert_sign":true,
		"columns":{"date":"Date","description":"Desc","amount":"Amt"}
	}`

	configured, err := unconfigured.WithProfileJSON(profile)
	if err != nil {
		t.Fatal(err)
	}

	profiled, ok := configured.(adaptors.ProfiledDecoder)
	if !ok {
		t.Fatal("CSV decoder does not retain its mapping")
	}

	configured, err = unconfigured.WithProfileJSON(profiled.ProfileJSON())
	if err != nil {
		t.Fatalf("decode stored profile: %v", err)
	}

	raw := []byte("Date,Desc,Amt\n2026-12-01,Payment,10.00\n")

	payload, err := configured.Decode(raw, "statement.csv")
	if err != nil || payload.SourceFormat != csvadaptor.FormatName {
		t.Fatalf("reconstructed decoder: %v, %v", payload, err)
	}
}
