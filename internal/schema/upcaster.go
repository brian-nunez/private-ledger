package schema

import (
	"fmt"
	"maps"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// UpcasterFunc transforms a raw envelope map from version N to version N+1.
type UpcasterFunc func(raw map[string]any) (map[string]any, error)

// UpcasterRegistry stores ordered single-step schema upcasters up to a target
// canonical version.
type UpcasterRegistry struct {
	targetVersion int
	upcasters     map[int]UpcasterFunc
}

// NewUpcasterRegistry returns a registry targeting CurrentVersion.
func NewUpcasterRegistry() *UpcasterRegistry {
	return &UpcasterRegistry{
		targetVersion: CurrentVersion,
		upcasters:     make(map[int]UpcasterFunc),
	}
}

// NewUpcasterRegistryWithVersion returns a registry targeting a custom positive
// schema version, primarily for testing multi-hop upcast chains.
func NewUpcasterRegistryWithVersion(targetVersion int) (*UpcasterRegistry, error) {
	if targetVersion < 1 {
		return nil, fmt.Errorf(
			"target version %d must be >= 1: %w",
			targetVersion,
			domain.ErrUnsupportedSchemaVersion,
		)
	}

	return &UpcasterRegistry{
		targetVersion: targetVersion,
		upcasters:     make(map[int]UpcasterFunc),
	}, nil
}

// CurrentVersion returns the registry's target schema version.
func (r *UpcasterRegistry) CurrentVersion() int {
	return r.targetVersion
}

// Register registers a pure upcaster function from fromVersion to fromVersion+1.
func (r *UpcasterRegistry) Register(fromVersion int, fn UpcasterFunc) error {
	if fromVersion < 1 || fromVersion >= r.targetVersion {
		return fmt.Errorf(
			"upcaster from version %d out of range [1, %d): %w",
			fromVersion,
			r.targetVersion,
			domain.ErrUnsupportedSchemaVersion,
		)
	}

	if fn == nil {
		return fmt.Errorf("upcaster function is nil: %w", domain.ErrEmptyField)
	}

	if _, exists := r.upcasters[fromVersion]; exists {
		return fmt.Errorf(
			"upcaster for version %d already registered: %w",
			fromVersion,
			domain.ErrConflict,
		)
	}

	r.upcasters[fromVersion] = fn

	return nil
}

// UpcastToCurrent applies registered upcasters sequentially from fromVersion
// until reaching the registry's target version.
func (r *UpcasterRegistry) UpcastToCurrent(
	fromVersion int,
	raw map[string]any,
) (map[string]any, error) {
	if fromVersion < 1 || fromVersion > r.targetVersion {
		return nil, fmt.Errorf(
			"schema version %d unsupported (current %d): %w",
			fromVersion,
			r.targetVersion,
			domain.ErrUnsupportedSchemaVersion,
		)
	}

	curr := make(map[string]any, len(raw))
	maps.Copy(curr, raw)

	for ver := fromVersion; ver < r.targetVersion; ver++ {
		fn, ok := r.upcasters[ver]
		if !ok {
			return nil, fmt.Errorf(
				"missing upcaster from version %d to %d: %w",
				ver,
				ver+1,
				domain.ErrUnsupportedSchemaVersion,
			)
		}

		next, err := fn(curr)
		if err != nil {
			return nil, fmt.Errorf("upcast v%d->v%d: %w", ver, ver+1, err)
		}

		curr = next
		curr["schema_version"] = ver + 1
	}

	return curr, nil
}
