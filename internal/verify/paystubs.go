package verify

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

func evaluatePayStubs(
	ctx context.Context,
	payload *schema.PayStubsPayload,
	reader ExistingDataReader,
	report *Report,
) error {
	if payload == nil || len(payload.Records) == 0 {
		report.addError(
			CodeInvalidPayload,
			"records",
			"pay_stubs payload must contain at least one record",
			domain.ErrEmptyField,
		)

		return nil
	}

	seen := make(map[string]struct{}, len(payload.Records))
	trackers := make(map[int]*oasdiYearTracker)

	for i, rec := range payload.Records {
		prefix := fmt.Sprintf("records[%d]", i)
		validatePayStubRecord(rec, prefix, report)

		fp := domain.PayStubFingerprint(
			rec.PayDate,
			rec.Source,
			rec.StubType,
			rec.Gross,
			rec.Net,
			rec.ExternalID,
		)

		if _, dupInBatch := seen[fp]; dupInBatch {
			report.Duplicates = append(report.Duplicates, RecordSummary{
				Kind:        kindPayStub,
				Fingerprint: fp,
				Description: rec.Source,
			})

			continue
		}

		seen[fp] = struct{}{}

		if err := classifyPayStub(ctx, fp, rec.Source, reader, report); err != nil {
			return err
		}

		if err := checkOASDIWageCap(ctx, rec, prefix, reader, trackers, report); err != nil {
			return err
		}
	}

	return nil
}

type oasdiYearTracker struct {
	baseline    domain.IncomeBaseline
	hasBaseline bool
	ytdGross    domain.Money
}

func checkOASDIWageCap(
	ctx context.Context,
	rec schema.PayStubRecord,
	prefix string,
	reader ExistingDataReader,
	trackers map[int]*oasdiYearTracker,
	report *Report,
) error {
	if rec.PayDate.IsZero() || rec.StubType == domain.StubTypePassive {
		return nil
	}

	year := rec.PayDate.Year()

	tracker, ok := trackers[year]
	if !ok {
		loaded, err := loadOASDITracker(ctx, year, reader)
		if err != nil {
			return err
		}

		tracker = loaded
		trackers[year] = tracker
	}

	if tracker.hasBaseline && tracker.baseline.SSWageCap > 0 &&
		rec.SocialSecurity > 0 && tracker.ytdGross >= tracker.baseline.SSWageCap {
		report.addWarning(
			CodeOASDIWageCapExceeded,
			prefix+".social_security",
			fmt.Sprintf(
				"YTD wages %s already reached OASDI wage cap %s for %d, "+
					"but pay stub withholds %s for social security",
				tracker.ytdGross.Format(),
				tracker.baseline.SSWageCap.Format(),
				year,
				rec.SocialSecurity.Format(),
			),
		)
	}

	if rec.Gross > 0 {
		tracker.ytdGross += rec.Gross
	}

	return nil
}

func loadOASDITracker(
	ctx context.Context,
	year int,
	reader ExistingDataReader,
) (*oasdiYearTracker, error) {
	baseline, found, err := reader.GetIncomeBaseline(ctx, year)
	if err != nil {
		return nil, fmt.Errorf("lookup income baseline %d: %w", year, err)
	}

	tracker := &oasdiYearTracker{
		baseline:    baseline,
		hasBaseline: found,
		ytdGross:    0,
	}

	if found && baseline.SSWageCap > 0 {
		ytd, ytdErr := reader.YTDActualPayStubGross(ctx, year)
		if ytdErr != nil {
			return nil, fmt.Errorf("lookup ytd pay stub gross %d: %w", year, ytdErr)
		}

		tracker.ytdGross = ytd
	}

	return tracker, nil
}

func validatePayStubRecord(rec schema.PayStubRecord, prefix string, report *Report) {
	if rec.PayDate.IsZero() {
		report.addError(
			CodeEmptyField,
			prefix+".pay_date",
			"pay_date is required",
			domain.ErrEmptyField,
		)
	}

	if strings.TrimSpace(rec.Source) == "" {
		report.addError(
			CodeEmptyField,
			prefix+".source",
			"pay stub source is required",
			domain.ErrEmptyField,
		)
	}

	if !rec.StubType.Valid() {
		report.addError(
			CodeInvalidEnum,
			prefix+".stub_type",
			fmt.Sprintf("invalid stub_type %q", rec.StubType),
			domain.ErrInvalidEnum,
		)
	}

	if !rec.Status.Valid() {
		report.addError(
			CodeInvalidEnum,
			prefix+".status",
			fmt.Sprintf("invalid status %q", rec.Status),
			domain.ErrInvalidEnum,
		)
	}

	validatePayStubAmounts(rec, prefix, report)
}

func validatePayStubAmounts(rec schema.PayStubRecord, prefix string, report *Report) {
	withholdings := []struct {
		name  string
		value domain.Money
	}{
		{name: "pre_tax", value: rec.PreTax},
		{name: "federal_tax", value: rec.FederalTax},
		{name: "state_tax", value: rec.StateTax},
		{name: "social_security", value: rec.SocialSecurity},
		{name: "medicare", value: rec.Medicare},
	}

	for _, w := range withholdings {
		if w.value < 0 {
			report.addError(
				CodeNegativeWithholding,
				prefix+"."+w.name,
				fmt.Sprintf("%s withholding %s must be non-negative", w.name, w.value.Format()),
				domain.ErrVerificationFailed,
			)
		}
	}

	expectedNet, fits := domain.NetMoney(
		rec.Gross,
		rec.PreTax,
		rec.FederalTax,
		rec.StateTax,
		rec.SocialSecurity,
		rec.Medicare,
	)
	if !fits {
		report.addError(
			CodePayStubMathMismatch,
			prefix+".net",
			"pay stub net exceeds integer range",
			domain.ErrVerificationFailed,
		)

		return
	}

	if expectedNet != rec.Net {
		report.addError(
			CodePayStubMathMismatch,
			prefix+".net",
			fmt.Sprintf(
				"pay stub math mismatch: gross(%s) - withholdings = %s != net(%s)",
				rec.Gross.Format(),
				expectedNet.Format(),
				rec.Net.Format(),
			),
			domain.ErrVerificationFailed,
		)
	}
}

func classifyPayStub(
	ctx context.Context,
	fp string,
	source string,
	reader ExistingDataReader,
	report *Report,
) error {
	existing, found, err := reader.FindPayStubByFingerprint(ctx, fp)
	if err != nil {
		return fmt.Errorf("lookup pay stub by fingerprint: %w", err)
	}

	if !found {
		report.ToAdd = append(report.ToAdd, RecordSummary{
			Kind:        kindPayStub,
			Fingerprint: fp,
			Description: source,
		})

		return nil
	}

	if len(existing.OverriddenFields) > 0 {
		report.Conflicts = append(report.Conflicts, Conflict{
			Kind:             kindPayStub,
			EntityID:         existing.ID,
			Fingerprint:      fp,
			OverriddenFields: slices.Clone(existing.OverriddenFields),
			Message: fmt.Sprintf(
				"incoming pay stub %q matches manually overridden pay stub %s",
				source,
				existing.ID,
			),
		})

		return nil
	}

	report.Duplicates = append(report.Duplicates, RecordSummary{
		Kind:        kindPayStub,
		Fingerprint: fp,
		Description: source,
	})

	return nil
}
