package controller_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/export"
)

type failingExportWriter struct {
	err error
}

func (f failingExportWriter) Write(_ []byte) (int, error) {
	return 0, f.err
}

func TestControllerExportVaultBundleDeterministicAndRawArtifacts(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)

	// Empty vault exports presets and [] for empty slices.
	var emptyBuf bytes.Buffer
	if err := ctrl.ExportVaultBundle(ctx, controller.ExportOptions{
		IncludeRawArtifacts: false,
		ExportedAt:          "2026-12-01T00:00:00Z",
	}, &emptyBuf); err != nil {
		t.Fatalf("ExportVaultBundle empty: %v", err)
	}

	if strings.Contains(emptyBuf.String(), ": null") {
		t.Fatal("empty export must not contain null slices")
	}

	emptyBundle, _, err := export.DecodeBundleV1(&emptyBuf)
	if err != nil || len(emptyBundle.FlowTypes) == 0 || len(emptyBundle.Buckets) == 0 {
		t.Fatalf("expected preset flow_types and buckets, got (%+v, %v)", emptyBundle, err)
	}

	// Import statement and verify raw_artifacts inclusion + determinism.
	if _, impErr := ctrl.Import(
		ctx,
		readGoldenFixture(t, "statement.json"),
		"statement.json",
	); impErr != nil {
		t.Fatalf("Import: %v", impErr)
	}

	opts := controller.ExportOptions{
		IncludeRawArtifacts: true,
		ExportedAt:          "2026-12-01T00:00:00Z",
	}

	var b1, b2 bytes.Buffer
	if err = ctrl.ExportVaultBundle(ctx, opts, &b1); err != nil {
		t.Fatalf("Export 1: %v", err)
	}

	if err = ctrl.ExportVaultBundle(ctx, opts, &b2); err != nil {
		t.Fatalf("Export 2: %v", err)
	}

	if !bytes.Equal(b1.Bytes(), b2.Bytes()) {
		t.Fatal("consecutive exports were not byte-for-byte identical")
	}

	bundle, _, err := export.DecodeBundleV1(&b1)
	if err != nil || len(bundle.RawArtifacts) != 1 || len(bundle.RawArtifacts[0].RawBytes) == 0 {
		t.Fatalf("expected 1 raw artifact in export, got (%+v, %v)", bundle.RawArtifacts, err)
	}

	// Writer error propagates wrapped.
	ioErr := errors.New("write failed")
	if err = ctrl.ExportVaultBundle(
		ctx,
		opts,
		failingExportWriter{err: ioErr},
	); !errors.Is(
		err,
		ioErr,
	) {
		t.Fatalf("expected ioErr, got %v", err)
	}

	// Closed vault returns error.
	_ = ctrl.Close()

	if err = ctrl.ExportVaultBundle(ctx, opts, &b1); err == nil {
		t.Fatal("expected error on closed vault")
	}
}

func TestControllerExportSliceKindsFormatsAndErrors(t *testing.T) {
	t.Parallel()

	ctx := t.Context()
	ctrl := openIncomeTestController(t)

	if _, err := ctrl.Import(
		ctx,
		readGoldenFixture(t, "statement.json"),
		"statement.json",
	); err != nil {
		t.Fatalf("Import statement: %v", err)
	}

	if _, err := ctrl.Import(
		ctx,
		readGoldenFixture(t, "pay_stubs.json"),
		"pay_stubs.json",
	); err != nil {
		t.Fatalf("Import pay_stubs: %v", err)
	}

	kinds := []controller.SliceKind{
		export.SliceKindTransactions,
		export.SliceKindAccounts,
		export.SliceKindPayStubs,
		export.SliceKindStatements,
		export.SliceKindBatches,
		export.SliceKindAuditEvents,
	}

	for _, kind := range kinds {
		var buf bytes.Buffer
		if err := ctrl.ExportSlice(ctx, controller.SliceRequest{
			Kind:   kind,
			Format: export.SliceFormatCSV,
		}, &buf); err != nil {
			t.Fatalf("ExportSlice(%s): %v", kind, err)
		}

		if buf.Len() == 0 {
			t.Fatalf("ExportSlice(%s) wrote 0 bytes", kind)
		}
	}

	// Invalid request writes 0 bytes.
	var badBuf bytes.Buffer
	if err := ctrl.ExportSlice(ctx, controller.SliceRequest{
		Kind:   controller.SliceKind("bad"),
		Format: export.SliceFormatJSON,
	}, &badBuf); !errors.Is(err, export.ErrInvalidSliceRequest) || badBuf.Len() != 0 {
		t.Fatalf("bad slice err=%v bytes=%d", err, badBuf.Len())
	}

	// Writer error propagates wrapped.
	ioErr := errors.New("slice io err")
	if err := ctrl.ExportSlice(ctx, controller.SliceRequest{
		Kind:   export.SliceKindAccounts,
		Format: export.SliceFormatJSON,
	}, failingExportWriter{err: ioErr}); !errors.Is(err, ioErr) {
		t.Fatalf("expected ioErr, got %v", err)
	}

	// Closed vault returns error.
	_ = ctrl.Close()

	if err := ctrl.ExportSlice(ctx, controller.SliceRequest{
		Kind:   export.SliceKindAccounts,
		Format: export.SliceFormatJSON,
	}, &badBuf); err == nil {
		t.Fatal("expected error on closed vault")
	}
}
