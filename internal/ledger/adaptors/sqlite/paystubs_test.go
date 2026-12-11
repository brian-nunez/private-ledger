package sqlite_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func TestRepositoryPayStubsFilterEditAndOverrideReset(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)
	seedHealthyCommittedData(t, v.DB())

	// Filtered list.
	all, err := repo.ListPayStubsFiltered(ctx, ledger.PayStubFilter{})
	if err != nil || len(all) != 1 {
		t.Fatalf("ListPayStubsFiltered all = (%d, %v)", len(all), err)
	}

	matched, err := repo.ListPayStubsFiltered(ctx, ledger.PayStubFilter{
		Year:     2026,
		Month:    1,
		StubType: domain.StubTypePaycheck,
		Status:   domain.StubStatusActual,
		BatchID:  "b_1",
	})
	if err != nil || len(matched) != 1 || matched[0].ID != "ps_1" {
		t.Fatalf("ListPayStubsFiltered matched = (%+v, %v)", matched, err)
	}

	none, err := repo.ListPayStubsFiltered(ctx, ledger.PayStubFilter{Year: 2025})
	if err != nil || len(none) != 0 {
		t.Fatalf("ListPayStubsFiltered 2025 = (%d, %v)", len(none), err)
	}
}

func TestRepositoryPayStubsEditAmountsAndResetOverride(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)
	seedHealthyCommittedData(t, v.DB())

	var err error

	// Metadata edits (source, stub_type, status).
	for _, tc := range []struct{ field, val string }{
		{ledger.PayStubFieldSource, "Acme Corp Bi-Weekly"},
		{ledger.PayStubFieldStubType, string(domain.StubTypeBonus)},
		{ledger.PayStubFieldStatus, string(domain.StubStatusEstimated)},
	} {
		if _, err = repo.EditPayStubField(
			ctx,
			"ps_1",
			tc.field,
			tc.val,
			"edit "+tc.field,
		); err != nil {
			t.Fatalf("EditPayStubField(%s=%s): %v", tc.field, tc.val, err)
		}
	}

	// Monetary edit (all 7 fields changed, math valid: 20000 - 2000 - 3000 - 1000 - 1240 - 290 == 12470).
	nextAmounts := ledger.PayStubAmounts{
		Gross:  20000,
		PreTax: 2000,
		Fed:    3000,
		State:  1000,
		SS:     1240,
		Med:    290,
		Net:    12470,
	}

	events, err := repo.EditPayStubAmounts(ctx, "ps_1", nextAmounts, "corrected stub")
	if err != nil || len(events) != 7 {
		t.Fatalf("EditPayStubAmounts = (%d events, %v), want 7", len(events), err)
	}

	// No-op monetary edit returns empty events.
	noOpEvents, err := repo.EditPayStubAmounts(ctx, "ps_1", nextAmounts, "no change")
	if err != nil || len(noOpEvents) != 0 {
		t.Fatalf("no-op EditPayStubAmounts = (%d, %v), want 0", len(noOpEvents), err)
	}

	got, err := repo.GetPayStub(ctx, "ps_1")
	if err != nil {
		t.Fatalf("GetPayStub: %v", err)
	}

	if got.Gross != 20000 || got.Net != 12470 ||
		!slices.Contains(got.OverriddenFields, ledger.PayStubFieldGrossCents) {
		t.Fatalf("unexpected updated pay stub: %+v", got)
	}

	// Reset pinned field and idempotent reset of unpinned field.
	resetEv, err := repo.ResetPayStubOverride(ctx, "ps_1", ledger.PayStubFieldSource, "unpin")
	if err != nil || resetEv.ID == "" {
		t.Fatalf("ResetPayStubOverride pinned = (%+v, %v)", resetEv, err)
	}

	noopEv, err := repo.ResetPayStubOverride(ctx, "ps_1", ledger.PayStubFieldSource, "unpin again")
	if err != nil || noopEv.ID != "" {
		t.Fatalf("ResetPayStubOverride unpinned = (%+v, %v), want empty event", noopEv, err)
	}
}

func TestRepositoryPayStubsValidationAndNotFound(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	v, repo := openIntegrityRepo(t)
	seedHealthyCommittedData(t, v.DB())

	if _, err := repo.GetPayStub(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetPayStub(missing) = %v, want ErrNotFound", err)
	}

	if _, err := repo.EditPayStubField(
		ctx,
		"missing",
		ledger.PayStubFieldSource,
		"X",
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("EditPayStubField(missing) = %v, want ErrNotFound", err)
	}

	if _, err := repo.EditPayStubAmounts(
		ctx,
		"missing",
		ledger.PayStubAmounts{Gross: 100, Net: 100},
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("EditPayStubAmounts(missing) = %v, want ErrNotFound", err)
	}

	if _, err := repo.ResetPayStubOverride(
		ctx,
		"missing",
		ledger.PayStubFieldSource,
		"r",
	); !errors.Is(
		err,
		domain.ErrNotFound,
	) {
		t.Fatalf("ResetPayStubOverride(missing) = %v, want ErrNotFound", err)
	}

	// Validation errors.
	if _, err := repo.EditPayStubField(
		ctx,
		"ps_1",
		"bad_field",
		"X",
		"r",
	); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("bad field = %v", err)
	}

	if _, err := repo.EditPayStubField(
		ctx,
		"ps_1",
		ledger.PayStubFieldSource,
		"   ",
		"r",
	); !errors.Is(
		err,
		domain.ErrEmptyField,
	) {
		t.Fatalf("empty source = %v", err)
	}

	if _, err := repo.EditPayStubField(
		ctx,
		"ps_1",
		ledger.PayStubFieldStubType,
		"invalid",
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidEnum,
	) {
		t.Fatalf("invalid stub_type = %v", err)
	}

	if _, err := repo.EditPayStubField(
		ctx,
		"ps_1",
		ledger.PayStubFieldStatus,
		"invalid",
		"r",
	); !errors.Is(
		err,
		domain.ErrInvalidEnum,
	) {
		t.Fatalf("invalid status = %v", err)
	}

	if _, err := repo.EditPayStubAmounts(
		ctx,
		"ps_1",
		ledger.PayStubAmounts{Gross: 100, Net: 99},
		"r",
	); !errors.Is(
		err,
		domain.ErrVerificationFailed,
	) {
		t.Fatalf("math mismatch = %v", err)
	}

	if _, err := repo.ResetPayStubOverride(
		ctx,
		"ps_1",
		"bad_field",
		"r",
	); !errors.Is(
		err,
		ledger.ErrInvalidField,
	) {
		t.Fatalf("reset bad field = %v", err)
	}
}
