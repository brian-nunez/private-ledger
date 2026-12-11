package csv_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	csvadaptor "github.com/brian-nunez/private-ledger/internal/ingest/adaptors/csv"
)

func FuzzDecodeCSV(f *testing.F) {
	f.Add([]byte("Date,Description,Amount,Balance,Ref\n2026-11-01,Coffee,($4.50),$100.00,r1\n"))
	f.Add(
		[]byte(
			"\xef\xbb\xbfDate,Description,Amount,Balance,Ref\n2026-11-02,Payroll,\"$1,234.56\",\"$1,334.56\",r2\n",
		),
	)
	f.Add([]byte("Date,Description,Amount,Balance,Ref\n2026-11-03,Bad,(-$4.50),,\n"))
	f.Add([]byte(""))

	dec, err := csvadaptor.NewDecoderBuilder().WithProfile(csvadaptor.MappingProfile{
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
	}).Build()
	if err != nil {
		f.Fatalf("Build fuzz decoder: %v", err)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if payload, decErr := dec.Decode(raw, "fuzz.csv"); decErr == nil && payload == nil {
			t.Fatal("Decode returned nil payload without error")
		}
	})
}
