package schema_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func TestUpcasterRegistryCurrentVersion(t *testing.T) {
	t.Parallel()

	reg := schema.NewUpcasterRegistry()
	if reg.CurrentVersion() != schema.CurrentVersion {
		t.Fatalf("CurrentVersion() = %d, want %d", reg.CurrentVersion(), schema.CurrentVersion)
	}

	in := map[string]any{"schema_version": 1, "source": "test"}

	out, err := reg.UpcastToCurrent(1, in)
	if err != nil {
		t.Fatalf("UpcastToCurrent(1) failed: %v", err)
	}

	if out["source"] != "test" {
		t.Fatalf("unexpected source: %v", out["source"])
	}
}

func TestUpcasterRegistryUnsupportedVersions(t *testing.T) {
	t.Parallel()

	reg := schema.NewUpcasterRegistry()
	in := map[string]any{"schema_version": 1}

	if _, err := reg.UpcastToCurrent(0, in); !errors.Is(err, domain.ErrUnsupportedSchemaVersion) {
		t.Fatalf("version 0 err = %v, want ErrUnsupportedSchemaVersion", err)
	}

	if _, err := reg.UpcastToCurrent(2, in); !errors.Is(err, domain.ErrUnsupportedSchemaVersion) {
		t.Fatalf("future version err = %v, want ErrUnsupportedSchemaVersion", err)
	}

	if _, err := schema.NewUpcasterRegistryWithVersion(
		0,
	); !errors.Is(
		err,
		domain.ErrUnsupportedSchemaVersion,
	) {
		t.Fatalf("invalid target version err = %v, want ErrUnsupportedSchemaVersion", err)
	}

	v1Reg, v1Err := schema.NewUpcasterRegistryWithVersion(1)
	if v1Err != nil || v1Reg.CurrentVersion() != 1 {
		t.Fatalf("NewUpcasterRegistryWithVersion(1) = (%v, %v), want version 1", v1Reg, v1Err)
	}
}

func TestUpcasterRegistryRegistrationErrors(t *testing.T) {
	t.Parallel()

	reg, err := schema.NewUpcasterRegistryWithVersion(3)
	if err != nil {
		t.Fatalf("NewUpcasterRegistryWithVersion(3) failed: %v", err)
	}

	if regErr := reg.Register(1, nil); !errors.Is(regErr, domain.ErrEmptyField) {
		t.Fatalf("nil upcaster err = %v, want ErrEmptyField", regErr)
	}

	noop := func(raw map[string]any) (map[string]any, error) { return raw, nil }

	if regErr := reg.Register(3, noop); !errors.Is(regErr, domain.ErrUnsupportedSchemaVersion) {
		t.Fatalf("out-of-range register err = %v, want ErrUnsupportedSchemaVersion", regErr)
	}

	if regErr := reg.Register(1, noop); regErr != nil {
		t.Fatalf("Register(1) failed: %v", regErr)
	}

	if dupErr := reg.Register(1, noop); !errors.Is(dupErr, domain.ErrConflict) {
		t.Fatalf("duplicate Register(1) err = %v, want ErrConflict", dupErr)
	}
}

func TestUpcasterRegistryMultiHop(t *testing.T) {
	t.Parallel()

	reg, err := schema.NewUpcasterRegistryWithVersion(3)
	if err != nil {
		t.Fatalf("NewUpcasterRegistryWithVersion(3) failed: %v", err)
	}

	if regErr := reg.Register(1, func(raw map[string]any) (map[string]any, error) {
		out := maps.Clone(raw)
		out["v2_added"] = true

		return out, nil
	}); regErr != nil {
		t.Fatalf("Register(1) failed: %v", regErr)
	}

	_, hopErr := reg.UpcastToCurrent(1, map[string]any{"schema_version": 1})
	if !errors.Is(hopErr, domain.ErrUnsupportedSchemaVersion) ||
		!strings.Contains(hopErr.Error(), "from version 2 to 3") {
		t.Fatalf(
			"missing hop err = %v, want ErrUnsupportedSchemaVersion mentioning from version 2 to 3",
			hopErr,
		)
	}

	if regErr := reg.Register(2, func(raw map[string]any) (map[string]any, error) {
		out := maps.Clone(raw)
		out["v3_tag"] = "migrated"

		return out, nil
	}); regErr != nil {
		t.Fatalf("Register(2) failed: %v", regErr)
	}

	res, err := reg.UpcastToCurrent(1, map[string]any{"schema_version": 1, "source": "legacy"})
	if err != nil {
		t.Fatalf("UpcastToCurrent(1->3) failed: %v", err)
	}

	if res["schema_version"] != 3 || res["v2_added"] != true || res["v3_tag"] != "migrated" {
		t.Fatalf("unexpected multi-hop result: %+v", res)
	}
}

func TestUpcasterRegistryUpcasterErrorPropagation(t *testing.T) {
	t.Parallel()

	reg, err := schema.NewUpcasterRegistryWithVersion(2)
	if err != nil {
		t.Fatalf("NewUpcasterRegistryWithVersion(2) failed: %v", err)
	}

	stepErr := errors.New("broken step")

	if regErr := reg.Register(1, func(_ map[string]any) (map[string]any, error) {
		return nil, stepErr
	}); regErr != nil {
		t.Fatalf("Register(1) failed: %v", regErr)
	}

	_, err = reg.UpcastToCurrent(1, map[string]any{"schema_version": 1})
	if !errors.Is(err, stepErr) || !strings.Contains(err.Error(), "v1->v2") {
		t.Fatalf("upcast err = %v, want wrapped stepErr mentioning v1->v2", err)
	}
}
