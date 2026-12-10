package verify_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
	"github.com/brian-nunez/private-ledger/internal/verify"
)

func FuzzEvaluate(f *testing.F) {
	f.Add(
		uint8(0),
		"Amex",
		"Checking",
		"7710",
		"2026-11-01",
		"2026-11-30",
		int64(10000),
		int64(-1500),
		int64(8500),
	)
	f.Add(
		uint8(1),
		"Acme",
		"Paycheck",
		"0000",
		"2026-11-28",
		"2026-11-28",
		int64(5000),
		int64(1000),
		int64(4000),
	)
	f.Add(
		uint8(2),
		"Amex",
		"HYSA",
		"2270",
		"2026-11-30",
		"2026-11-30",
		int64(58400),
		int64(0),
		int64(58400),
	)
	f.Add(uint8(3), "", "", "abcd", "bad", "", int64(-1), int64(-1), int64(-1))

	f.Fuzz(func(
		t *testing.T,
		kind uint8,
		institution string,
		name string,
		mask string,
		startRaw string,
		endRaw string,
		a int64,
		b int64,
		c int64,
	) {
		startDate, startErr := domain.ParseDate(startRaw)
		if startErr != nil {
			startDate = domain.Date{}
		}

		endDate, endErr := domain.ParseDate(endRaw)
		if endErr != nil {
			endDate = domain.Date{}
		}

		var payload *schema.ImportPayload

		switch kind % 4 {
		case 0:
			payload = &schema.ImportPayload{
				SchemaVersion: 1,
				PayloadType:   domain.PayloadTypeStatement,
				Source:        "fuzz",
				Statement: &schema.StatementPayload{
					Account: schema.AccountRef{
						Institution:  institution,
						Name:         name,
						MaskLast4:    mask,
						AccountGroup: domain.AccountGroupCash,
						TaxBucket:    domain.TaxBucketTaxable,
					},
					Period: schema.PeriodRange{
						StartDate: startDate,
						EndDate:   endDate,
					},
					OpeningBalance: new(domain.Money(a)),
					ClosingBalance: new(domain.Money(c)),
					Transactions: []schema.StatementTransaction{
						{
							PostedDate:  startDate,
							Description: name,
							Amount:      domain.Money(b),
						},
					},
				},
			}
		case 1:
			payload = &schema.ImportPayload{
				SchemaVersion: 1,
				PayloadType:   domain.PayloadTypePayStubs,
				Source:        "fuzz",
				PayStubs: &schema.PayStubsPayload{
					Records: []schema.PayStubRecord{
						{
							PayDate:    startDate,
							Source:     institution,
							StubType:   domain.StubTypePaycheck,
							Status:     domain.StubStatusActual,
							Gross:      domain.Money(a),
							FederalTax: domain.Money(b),
							Net:        domain.Money(c),
							ExternalID: mask,
						},
					},
				},
			}
		case 2:
			payload = &schema.ImportPayload{
				SchemaVersion: 1,
				PayloadType:   domain.PayloadTypeAccountSnapshot,
				Source:        "fuzz",
				AccountSnapshot: &schema.AccountSnapshotPayload{
					AsOfDate: startDate,
					Accounts: []schema.AccountSnapshotEntry{
						{
							Institution:  institution,
							Name:         name,
							MaskLast4:    mask,
							AccountGroup: domain.AccountGroupCash,
							TaxBucket:    domain.TaxBucketTaxable,
							RateType:     domain.RateTypeAPY,
							Balance:      domain.Money(a),
						},
					},
				},
			}
		default:
			payload = &schema.ImportPayload{
				SchemaVersion: 1,
				PayloadType:   domain.PayloadType(institution),
				Source:        "fuzz",
			}
		}

		report, err := verify.Evaluate(t.Context(), payload, newStubReader())
		if err != nil {
			t.Fatalf("Evaluate returned unexpected error: %v", err)
		}

		if report == nil {
			t.Fatal("Evaluate returned nil report without error")
		}

		if report.HasErrors() != (report.BlockingError() != nil) {
			t.Fatalf(
				"HasErrors()=%v disagrees with BlockingError()=%v",
				report.HasErrors(),
				report.BlockingError(),
			)
		}
	})
}
