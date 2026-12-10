package domain_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

func FuzzParseMoney(f *testing.F) {
	seeds := []string{"0", "0.00", "-5.67", "12480.42", "1.5", "-0.01", "abc", "1.234", ""}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		val, err := domain.ParseMoney(raw)
		if err != nil {
			return
		}

		formatted := val.Format()

		reparsed, err := domain.ParseMoney(formatted)
		if err != nil {
			t.Fatalf(
				"ParseMoney(%q) succeeded (%d) but Format %q failed to reparse: %v",
				raw,
				val,
				formatted,
				err,
			)
		}

		if reparsed != val {
			t.Fatalf("round-trip mismatch for %q: got %d, want %d", raw, reparsed, val)
		}
	})
}

func FuzzParseMicroPct(f *testing.F) {
	seeds := []string{"0", "0.00", "4.25", "0.005", "0.0001", "-1.25", "1.23456", ""}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		val, err := domain.ParseMicroPct(raw)
		if err != nil {
			return
		}

		formatted := val.Format()

		reparsed, err := domain.ParseMicroPct(formatted)
		if err != nil {
			t.Fatalf(
				"ParseMicroPct(%q) succeeded (%d) but Format %q failed to reparse: %v",
				raw,
				val,
				formatted,
				err,
			)
		}

		if reparsed != val {
			t.Fatalf("round-trip mismatch for %q: got %d, want %d", raw, reparsed, val)
		}
	})
}

func FuzzParseDate(f *testing.F) {
	seeds := []string{
		"2026-11-28", "2024-02-29", "2000-02-29", "1900-02-29", "2026-04-31", "",
		"abcd-01-01", "2026-ab-01", "2026-01-ab", "0000-01-01", "2026-13-01", "2026-01-00",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, raw string) {
		val, err := domain.ParseDate(raw)
		if err != nil {
			return
		}

		if val.IsZero() {
			t.Fatalf("ParseDate(%q) returned zero date without error", raw)
		}

		formatted := val.String()
		if formatted != raw {
			t.Fatalf("ParseDate(%q).String() = %q, want exact match", raw, formatted)
		}

		reparsed, err := domain.ParseDate(formatted)
		if err != nil || reparsed != val {
			t.Fatalf("round-trip mismatch for %q: got %v, err %v", raw, reparsed, err)
		}
	})
}
