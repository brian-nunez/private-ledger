package ledger_test

import (
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func FuzzMatchRule(f *testing.F) {
	f.Add(uint8(0), "whole foods", "WHOLE FOODS MKT #10421")
	f.Add(uint8(1), "dunkin", "DUNKIN #342191")
	f.Add(uint8(2), "whole foods", "  WHOLE   FOODS ")
	f.Add(uint8(3), "pattern", "text")
	f.Add(uint8(0), "   ", "WHOLE FOODS")
	f.Add(uint8(2), "", "")

	modes := []domain.MatchMode{
		domain.MatchModeContains,
		domain.MatchModePrefix,
		domain.MatchModeExact,
		domain.MatchMode("invalid"),
	}

	f.Fuzz(func(t *testing.T, modeIdx uint8, pattern, text string) {
		mode := modes[int(modeIdx)%len(modes)]
		got := ledger.MatchRule(mode, pattern, text)

		if domain.NormalizeText(pattern) == "" && got {
			t.Fatalf(
				"MatchRule(%q, %q, %q) = true for empty normalized pattern",
				mode,
				pattern,
				text,
			)
		}

		if mode == domain.MatchMode("invalid") && got {
			t.Fatalf("MatchRule(%q, %q, %q) = true for invalid mode", mode, pattern, text)
		}

		if mode == domain.MatchModeExact && got &&
			!ledger.MatchRule(domain.MatchModePrefix, pattern, text) {
			t.Fatalf("exact match must imply prefix match for (%q, %q)", pattern, text)
		}

		if mode == domain.MatchModePrefix && got &&
			!ledger.MatchRule(domain.MatchModeContains, pattern, text) {
			t.Fatalf("prefix match must imply contains match for (%q, %q)", pattern, text)
		}
	})
}
