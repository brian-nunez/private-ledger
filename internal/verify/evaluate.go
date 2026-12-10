package verify

import (
	"context"
	"fmt"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

// Evaluate validates a canonical ImportPayload against financial invariants
// and existing ledger state without mutating storage.
func Evaluate(
	ctx context.Context,
	payload *schema.ImportPayload,
	reader ExistingDataReader,
) (*Report, error) {
	if payload == nil {
		return nil, fmt.Errorf("import payload is nil: %w", domain.ErrEmptyField)
	}

	if reader == nil {
		return nil, fmt.Errorf("existing data reader is nil: %w", domain.ErrEmptyField)
	}

	report := &Report{
		Errors:     nil,
		Warnings:   nil,
		ToAdd:      nil,
		Duplicates: nil,
		Conflicts:  nil,
	}

	if err := checkDuplicateArtifact(ctx, payload.ArtifactSHA256, reader, report); err != nil {
		return nil, err
	}

	if err := evaluateTypedPayload(ctx, payload, reader, report); err != nil {
		return nil, err
	}

	return report, nil
}

func checkDuplicateArtifact(
	ctx context.Context,
	sha string,
	reader ExistingDataReader,
	report *Report,
) error {
	if strings.TrimSpace(sha) == "" {
		return nil
	}

	exists, err := reader.HasCommittedArtifact(ctx, sha)
	if err != nil {
		return fmt.Errorf("check committed artifact: %w", err)
	}

	if exists {
		report.addError(
			CodeDuplicateArtifact,
			"artifact_sha256",
			fmt.Sprintf("artifact %s has already been committed", sha),
			domain.ErrDuplicateArtifact,
		)
	}

	return nil
}

func evaluateTypedPayload(
	ctx context.Context,
	payload *schema.ImportPayload,
	reader ExistingDataReader,
	report *Report,
) error {
	switch payload.PayloadType {
	case domain.PayloadTypeStatement:
		return evaluateStatement(ctx, payload.Statement, reader, report)
	case domain.PayloadTypePayStubs:
		return evaluatePayStubs(ctx, payload.PayStubs, reader, report)
	case domain.PayloadTypeAccountSnapshot:
		evaluateAccountSnapshot(payload.AccountSnapshot, report)

		return nil
	default:
		report.addError(
			CodeInvalidPayload,
			"payload_type",
			fmt.Sprintf("unsupported payload_type %q", payload.PayloadType),
			domain.ErrInvalidPayloadType,
		)

		return nil
	}
}

func isValidMaskLast4(mask string) bool {
	if mask == "" {
		return true
	}

	if len(mask) != maskLast4Len {
		return false
	}

	for i := range len(mask) {
		if mask[i] < '0' || mask[i] > '9' {
			return false
		}
	}

	return true
}
