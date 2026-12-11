package ledger

import (
	"fmt"
	"slices"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
)

// ValidateEditableField checks whether field is a supported post-import
// editable transaction field.
func ValidateEditableField(field string) error {
	switch field {
	case FieldDisplayDescription,
		FieldFlowTypeName,
		FieldMerchantGroupName,
		FieldBucketName,
		FieldAmountCents:
		return nil
	default:
		return fmt.Errorf("field %q: %w", field, ErrInvalidField)
	}
}

// ValidatePayStubEditableField checks whether field is a supported post-import
// editable pay-stub field.
func ValidatePayStubEditableField(field string) error {
	switch field {
	case PayStubFieldSource,
		PayStubFieldStubType,
		PayStubFieldStatus,
		PayStubFieldGrossCents,
		PayStubFieldPreTaxCents,
		PayStubFieldFedCents,
		PayStubFieldStateCents,
		PayStubFieldSSCents,
		PayStubFieldMedCents,
		PayStubFieldNetCents:
		return nil
	default:
		return fmt.Errorf("pay stub field %q: %w", field, ErrInvalidField)
	}
}

// IsFieldOverridden reports whether field is currently pinned in overridden.
func IsFieldOverridden(overridden []string, field string) bool {
	return slices.Contains(overridden, field)
}

// PinField returns a sorted, deduplicated slice with field pinned.
func PinField(overridden []string, field string) []string {
	out := slices.Clone(overridden)
	if !slices.Contains(out, field) {
		out = append(out, field)
	}

	slices.Sort(out)

	return out
}

// UnpinField removes field from overridden and reports whether it was present.
func UnpinField(overridden []string, field string) ([]string, bool) {
	removed := false
	out := make([]string, 0, len(overridden))

	for _, f := range overridden {
		if f == field {
			removed = true

			continue
		}

		out = append(out, f)
	}

	return out, removed
}

// MatchRule reports whether text matches pattern under the specified MatchMode
// using case-insensitive normalized comparison.
func MatchRule(mode domain.MatchMode, pattern, text string) bool {
	normPattern := domain.NormalizeText(pattern)
	if normPattern == "" {
		return false
	}

	normText := domain.NormalizeText(text)

	switch mode {
	case domain.MatchModeContains:
		return strings.Contains(normText, normPattern)
	case domain.MatchModePrefix:
		return strings.HasPrefix(normText, normPattern)
	case domain.MatchModeExact:
		return normText == normPattern
	default:
		return false
	}
}
