package main

import (
	"strings"
	"testing"
)

func FuzzParseCommandArgs(f *testing.F) {
	f.Add("--vault /tmp/v.db --force file.json")
	f.Add("--vault=/tmp/v.db --force=true -- --not-a-flag")
	f.Add("--force=0 --batch=b1")
	f.Add("--force=invalid")
	f.Add("--vault")
	f.Add("--unknown=val pos1 pos2")
	f.Add("")

	valueFlags := map[string]bool{
		"vault":  true,
		"tx":     true,
		"field":  true,
		"value":  true,
		"reason": true,
		"batch":  true,
	}
	boolFlags := map[string]bool{
		"force": true,
	}

	f.Fuzz(func(t *testing.T, raw string) {
		args := strings.Fields(raw)

		parsed, err := parseCommandArgs(args, valueFlags, boolFlags)
		if err != nil {
			if parsed != nil {
				t.Fatalf("expected nil parsedArgs on error %v, got %+v", err, parsed)
			}

			return
		}

		if parsed == nil {
			t.Fatal("expected non-nil parsedArgs on nil error")
		}

		_ = parsed.optionalValue("vault")
		_ = parsed.flagBool("force")
	})
}
