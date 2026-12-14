package domain_test

import (
	"errors"
	"math"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func TestParseAndFormatMoneyValid(t *testing.T) {
	t.Parallel()

	cases := []struct {
		raw       string
		want      domain.Money
		formatted string
	}{
		{raw: "0", want: 0, formatted: "0.00"},
		{raw: "0.00", want: 0, formatted: "0.00"},
		{raw: "-0.00", want: 0, formatted: "0.00"},
		{raw: "12480.42", want: 1248042, formatted: "12480.42"},
		{raw: "-5.67", want: -567, formatted: "-5.67"},
		{raw: "-0.05", want: -5, formatted: "-0.05"},
		{raw: "0.10", want: 10, formatted: "0.10"},
		{raw: "1.5", want: 150, formatted: "1.50"},
		{raw: "100", want: 10000, formatted: "100.00"},
		{
			raw:       "92233720368547758.07",
			want:      domain.Money(math.MaxInt64),
			formatted: "92233720368547758.07",
		},
		{
			raw:       "-92233720368547758.07",
			want:      domain.Money(-math.MaxInt64),
			formatted: "-92233720368547758.07",
		},
		{
			raw:       "-92233720368547758.08",
			want:      domain.Money(math.MinInt64),
			formatted: "-92233720368547758.08",
		},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()

			got, err := domain.ParseMoney(tc.raw)
			if err != nil {
				t.Fatalf("ParseMoney(%q) unexpected error: %v", tc.raw, err)
			}

			if got != tc.want || got.Format() != tc.formatted || got.String() != tc.formatted {
				t.Fatalf("got (%d, %q), want (%d, %q)", got, got.Format(), tc.want, tc.formatted)
			}

			roundTrip, rtErr := domain.ParseMoney(got.Format())
			if rtErr != nil || roundTrip != got {
				t.Fatalf("round-trip %q failed: got %d, err %v", got.Format(), roundTrip, rtErr)
			}
		})
	}

	if domain.Money(-567).Abs() != 567 ||
		domain.Money(567).Abs() != 567 ||
		domain.Money(0).Abs() != 0 {
		t.Fatal("Money.Abs() failed")
	}
}

func TestParseMoneyInvalid(t *testing.T) {
	t.Parallel()

	invalid := []string{
		"", "-", ".", "-.", ".50", "12.", "1.234", "+1.00",
		" 1.00", "1.00 ", "1,000.00", "1.2.3", "abc",
		"92233720368547758.08", "-92233720368547758.09", "99999999999999999999.00",
	}

	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.ParseMoney(raw); !errors.Is(err, domain.ErrInvalidMoney) {
				t.Fatalf("ParseMoney(%q) err = %v, want ErrInvalidMoney", raw, err)
			}
		})
	}
}

func TestParseAndFormatMicroPctValid(t *testing.T) {
	t.Parallel()

	cases := []struct {
		raw       string
		want      domain.MicroPct
		formatted string
	}{
		{raw: "0", want: 0, formatted: "0.00"},
		{raw: "0.00", want: 0, formatted: "0.00"},
		{raw: "4.25", want: 42500, formatted: "4.25"},
		{raw: "0.35", want: 3500, formatted: "0.35"},
		{raw: "0.005", want: 50, formatted: "0.005"},
		{raw: "0.0001", want: 1, formatted: "0.0001"},
		{raw: "-1.25", want: -12500, formatted: "-1.25"},
		{
			raw:       "-922337203685477.5808",
			want:      domain.MicroPct(math.MinInt64),
			formatted: "-922337203685477.5808",
		},
	}

	for _, tc := range cases {
		t.Run(tc.raw, func(t *testing.T) {
			t.Parallel()

			got, err := domain.ParseMicroPct(tc.raw)
			if err != nil {
				t.Fatalf("ParseMicroPct(%q) unexpected error: %v", tc.raw, err)
			}

			if got != tc.want || got.Format() != tc.formatted || got.String() != tc.formatted {
				t.Fatalf("got (%d, %q), want (%d, %q)", got, got.Format(), tc.want, tc.formatted)
			}

			roundTrip, rtErr := domain.ParseMicroPct(got.Format())
			if rtErr != nil || roundTrip != got {
				t.Fatalf("round-trip %q failed: got %d, err %v", got.Format(), roundTrip, rtErr)
			}
		})
	}
}

func TestParseMicroPctInvalid(t *testing.T) {
	t.Parallel()

	invalid := []string{"", "-", ".5", "1.", "1.23456", "4.25%", "abc", "922337203685477.5808"}
	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.ParseMicroPct(raw); !errors.Is(err, domain.ErrInvalidRate) {
				t.Fatalf("ParseMicroPct(%q) err = %v, want ErrInvalidRate", raw, err)
			}
		})
	}
}

func TestParseDateValidAndComparisons(t *testing.T) {
	t.Parallel()

	var zero domain.Date
	if !zero.IsZero() || zero.String() != "" {
		t.Fatalf("zero Date invariant violated: IsZero=%v String=%q", zero.IsZero(), zero.String())
	}

	d1, err := domain.ParseDate("2024-02-29")
	if err != nil {
		t.Fatalf("ParseDate leap day failed: %v", err)
	}

	if d1.IsZero() || d1.Year() != 2024 || d1.Month() != 2 || d1.Day() != 29 {
		t.Fatalf("unexpected date components: %+v", d1)
	}

	if d1.String() != "2024-02-29" {
		t.Fatalf("String() = %q, want 2024-02-29", d1.String())
	}

	d2, d2Err := domain.ParseDate("2026-11-30")
	if d2Err != nil {
		t.Fatalf("ParseDate d2 failed: %v", d2Err)
	}

	if !d1.Before(d2) || d2.Before(d1) || !d2.After(d1) || d1.After(d2) {
		t.Fatalf("date comparison failed for %s and %s", d1, d2)
	}

	if _, leapErr := domain.ParseDate("2000-02-29"); leapErr != nil {
		t.Fatalf("2000-02-29 should be valid: %v", leapErr)
	}
}

func TestDateBoundaryAndBefore(t *testing.T) {
	t.Parallel()

	minDate := mustParseDate(t, "0001-01-01")
	if minDate.String() != "0001-01-01" {
		t.Fatalf("minDate.String() = %q, want 0001-01-01", minDate.String())
	}

	maxDate := mustParseDate(t, "9999-12-31")
	if maxDate.String() != "9999-12-31" {
		t.Fatalf("maxDate.String() = %q, want 9999-12-31", maxDate.String())
	}

	sameYearEarlierMonth := mustParseDate(t, "2026-01-31")
	sameYearLaterMonth := mustParseDate(t, "2026-02-01")
	sameMonthLaterDay := mustParseDate(t, "2026-01-30")
	priorYearEnd := mustParseDate(t, "2025-12-31")

	if sameYearEarlierMonth.Before(sameYearEarlierMonth) {
		t.Fatal("identical date must not be Before itself")
	}

	if !priorYearEnd.Before(sameYearLaterMonth) || sameYearLaterMonth.Before(priorYearEnd) {
		t.Fatal("cross-year comparison failed")
	}

	if !sameYearEarlierMonth.Before(sameYearLaterMonth) ||
		sameYearLaterMonth.Before(sameYearEarlierMonth) {
		t.Fatal("same-year month comparison failed")
	}

	if !sameMonthLaterDay.Before(sameYearEarlierMonth) ||
		sameYearEarlierMonth.Before(sameMonthLaterDay) {
		t.Fatal("same-month day comparison failed")
	}
}

func mustParseDate(t *testing.T, raw string) domain.Date {
	t.Helper()

	d, err := domain.ParseDate(raw)
	if err != nil {
		t.Fatalf("ParseDate(%q): %v", raw, err)
	}

	return d
}

func TestDateNextDay(t *testing.T) {
	t.Parallel()

	var zero domain.Date
	if !zero.NextDay().IsZero() {
		t.Fatalf("zero.NextDay() = %v, want zero", zero.NextDay())
	}

	cases := []struct {
		in   string
		want string
	}{
		{in: "2026-03-14", want: "2026-03-15"},
		{in: "2026-01-31", want: "2026-02-01"},
		{in: "2026-02-28", want: "2026-03-01"},
		{in: "2024-02-28", want: "2024-02-29"},
		{in: "2024-02-29", want: "2024-03-01"},
		{in: "2026-04-30", want: "2026-05-01"},
		{in: "2026-12-31", want: "2027-01-01"},
	}

	for _, tc := range cases {
		t.Run(tc.in, func(t *testing.T) {
			t.Parallel()

			d, err := domain.ParseDate(tc.in)
			if err != nil {
				t.Fatalf("ParseDate(%q): %v", tc.in, err)
			}

			got := d.NextDay()
			if got.String() != tc.want {
				t.Fatalf("(%s).NextDay() = %s, want %s", tc.in, got.String(), tc.want)
			}
		})
	}
}

func TestParseDateInvalid(t *testing.T) {
	t.Parallel()

	invalid := []string{
		"", "2026-11-3", "2026/11/30", "2026-00-10", "2026-13-10",
		"2026-02-29", "1900-02-29", "2026-04-31", "0000-01-01",
		"2026-11-30T00:00:00Z", "abcd-01-01", "2026-ab-01", "2026-01-ab",
	}

	for _, raw := range invalid {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()

			if _, err := domain.ParseDate(raw); !errors.Is(err, domain.ErrInvalidDate) {
				t.Fatalf("ParseDate(%q) err = %v, want ErrInvalidDate", raw, err)
			}
		})
	}
}

func assertValidEnum(t *testing.T, name string, valid []bool, invalid bool) {
	t.Helper()

	for i, ok := range valid {
		if !ok {
			t.Errorf("%s valid[%d] returned false", name, i)
		}
	}

	if invalid {
		t.Errorf("%s invalid value returned true", name)
	}
}

func TestEnumsValid(t *testing.T) {
	t.Parallel()

	assertValidEnum(t, "AccountGroup", []bool{
		domain.AccountGroupCash.Valid(),
		domain.AccountGroupBrokerage.Valid(),
		domain.AccountGroupRetirement.Valid(),
	}, domain.AccountGroup("bad").Valid())

	assertValidEnum(t, "TaxBucket", []bool{
		domain.TaxBucketTaxable.Valid(),
		domain.TaxBucketTaxDeferred.Valid(),
		domain.TaxBucketTaxFree.Valid(),
	}, domain.TaxBucket("bad").Valid())

	assertValidEnum(t, "RateType", []bool{
		domain.RateTypeAPY.Valid(),
		domain.RateTypeReturn.Valid(),
	}, domain.RateType("bad").Valid())

	assertValidEnum(t, "FlowBehavior", []bool{
		domain.FlowBehaviorSpending.Valid(),
		domain.FlowBehaviorInvested.Valid(),
		domain.FlowBehaviorNeutral.Valid(),
		domain.FlowBehaviorIncome.Valid(),
	}, domain.FlowBehavior("bad").Valid())

	assertValidEnum(t, "StubType", []bool{
		domain.StubTypePaycheck.Valid(),
		domain.StubTypeBonus.Valid(),
		domain.StubTypePassive.Valid(),
	}, domain.StubType("bad").Valid())

	assertValidEnum(t, "StubStatus", []bool{
		domain.StubStatusActual.Valid(),
		domain.StubStatusEstimated.Valid(),
	}, domain.StubStatus("bad").Valid())

	assertValidEnum(t, "PayloadType", []bool{
		domain.PayloadTypeStatement.Valid(),
		domain.PayloadTypePayStubs.Valid(),
		domain.PayloadTypeAccountSnapshot.Valid(),
	}, domain.PayloadType("bad").Valid())

	assertValidEnum(t, "BatchStateName", []bool{
		domain.BatchStateStaged.Valid(),
		domain.BatchStateVerified.Valid(),
		domain.BatchStateCommitted.Valid(),
		domain.BatchStateRejected.Valid(),
		domain.BatchStateRolledBack.Valid(),
	}, domain.BatchStateName("bad").Valid())

	assertValidEnum(t, "AuditSource", []bool{
		domain.AuditSourceImport.Valid(),
		domain.AuditSourceRule.Valid(),
		domain.AuditSourceManual.Valid(),
		domain.AuditSourceRollback.Valid(),
	}, domain.AuditSource("bad").Valid())

	assertValidEnum(t, "MatchMode", []bool{
		domain.MatchModeContains.Valid(),
		domain.MatchModePrefix.Valid(),
		domain.MatchModeExact.Valid(),
	}, domain.MatchMode("bad").Valid())

	assertValidEnum(t, "IncomePeriodStatus", []bool{
		domain.IncomePeriodStatusActual.Valid(),
		domain.IncomePeriodStatusProjected.Valid(),
	}, domain.IncomePeriodStatus("bad").Valid())
}

func TestNewIDAndAccountKey(t *testing.T) {
	t.Parallel()

	id1, err := domain.NewID()
	if err != nil {
		t.Fatalf("NewID() failed: %v", err)
	}

	id2, err2 := domain.NewID()
	if err2 != nil {
		t.Fatalf("NewID() second call failed: %v", err2)
	}

	if len(id1) != 32 || id1 == id2 {
		t.Fatalf("unexpected IDs: %q, %q", id1, id2)
	}

	if _, randErr := domain.NewIDFromReader(errReader{err: errors.New("boom")}); randErr == nil {
		t.Fatal("NewIDFromReader with failing reader must return an error")
	}

	key := domain.AccountKey("  Amex ", "High  Yield\tChecking", " 7710 ")
	if key != "amex|high yield checking|7710" {
		t.Fatalf("unexpected AccountKey: %q", key)
	}
}

func TestFingerprints(t *testing.T) {
	t.Parallel()

	date, err := domain.ParseDate("2026-11-26")
	if err != nil {
		t.Fatalf("ParseDate failed: %v", err)
	}

	fp1 := domain.TransactionFingerprint("acc-1", date, -18460, "WHOLE  FOODS\tMKT", 0)
	fp2 := domain.TransactionFingerprint("acc-1", date, -18460, " whole foods mkt ", 0)
	fp3 := domain.TransactionFingerprint("acc-1", date, -18460, "whole foods mkt", 1)

	if fp1 != fp2 {
		t.Fatalf("normalized descriptions must yield identical fingerprint: %s != %s", fp1, fp2)
	}

	if fp1 == fp3 {
		t.Fatal("different occurrence index must yield distinct fingerprint")
	}

	stubExt1 := domain.PayStubFingerprint(
		date,
		"Acme",
		domain.StubTypePaycheck,
		634615,
		396190,
		"adp-1",
	)
	stubExt2 := domain.PayStubFingerprint(date, "Other", domain.StubTypeBonus, 100, 100, " adp-1 ")
	stubComp := domain.PayStubFingerprint(
		date,
		"Acme  Corp",
		domain.StubTypePaycheck,
		634615,
		396190,
		"",
	)

	if stubExt1 != stubExt2 {
		t.Fatal("same external_id must yield identical pay stub fingerprint")
	}

	if stubExt1 == stubComp {
		t.Fatal("external_id fingerprint must not collide with composite fingerprint")
	}
}

type errReader struct {
	err error
}

func (e errReader) Read(_ []byte) (int, error) {
	return 0, e.err
}

func TestAccountManagementValid(t *testing.T) {
	t.Parallel()

	for _, value := range []domain.AccountManagement{
		domain.AccountManagementUnspecified,
		domain.AccountManagementManaged,
		domain.AccountManagementSelfDirected,
	} {
		if !value.Valid() {
			t.Errorf("valid classification rejected: %q", value)
		}
	}

	if domain.AccountManagement("other").Valid() {
		t.Fatal("unknown classification accepted")
	}
}
