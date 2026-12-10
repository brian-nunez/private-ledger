package schema_test

import (
	"errors"
	"maps"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func buildFuzzRegistry(t *testing.T, targetVersion int) *schema.UpcasterRegistry {
	t.Helper()

	reg, err := schema.NewUpcasterRegistryWithVersion(targetVersion)
	if err != nil {
		t.Fatalf("NewUpcasterRegistryWithVersion(%d) unexpected err: %v", targetVersion, err)
	}

	for ver := 1; ver < targetVersion; ver++ {
		stepVer := ver
		if regErr := reg.Register(stepVer, func(raw map[string]any) (map[string]any, error) {
			next := maps.Clone(raw)
			next["last_from"] = stepVer

			return next, nil
		}); regErr != nil {
			t.Fatalf("Register(%d) unexpected err: %v", stepVer, regErr)
		}
	}

	return reg
}

func runUpcastFuzzCase(t *testing.T, targetVersion, fromVersion int, key, val string) {
	t.Helper()

	if targetVersion < 1 {
		if _, err := schema.NewUpcasterRegistryWithVersion(targetVersion); !errors.Is(
			err,
			domain.ErrUnsupportedSchemaVersion,
		) {
			t.Fatalf(
				"NewUpcasterRegistryWithVersion(%d) err = %v, want ErrUnsupportedSchemaVersion",
				targetVersion,
				err,
			)
		}

		return
	}

	reg := buildFuzzRegistry(t, targetVersion)

	input := map[string]any{"schema_version": fromVersion}
	if key != "" && key != "schema_version" && key != "last_from" {
		input[key] = val
	}

	out, upcastErr := reg.UpcastToCurrent(fromVersion, input)
	if fromVersion < 1 || fromVersion > targetVersion {
		if !errors.Is(upcastErr, domain.ErrUnsupportedSchemaVersion) {
			t.Fatalf(
				"UpcastToCurrent(%d->%d) err = %v, want ErrUnsupportedSchemaVersion",
				fromVersion,
				targetVersion,
				upcastErr,
			)
		}

		return
	}

	if upcastErr != nil {
		t.Fatalf(
			"UpcastToCurrent(%d->%d) unexpected err: %v",
			fromVersion,
			targetVersion,
			upcastErr,
		)
	}

	if out["schema_version"] != targetVersion {
		t.Fatalf("schema_version = %v, want %d", out["schema_version"], targetVersion)
	}
}

func FuzzUpcastToCurrent(f *testing.F) {
	f.Add(1, 1, "source", "test")
	f.Add(3, 1, "source", "legacy")
	f.Add(3, 2, "key", "value")
	f.Add(3, 0, "source", "bad-low")
	f.Add(3, 4, "source", "bad-high")
	f.Add(0, 1, "source", "bad-target")

	f.Fuzz(func(t *testing.T, targetVersion, fromVersion int, key, val string) {
		if targetVersion > 8 {
			targetVersion = 8
		}

		runUpcastFuzzCase(t, targetVersion, fromVersion, key, val)
	})
}
