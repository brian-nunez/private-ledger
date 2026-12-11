package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

func runExport(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{
			flagVault:       true,
			"kind":          true,
			"output-format": true,
			flagOut:         true,
		},
		map[string]bool{"include-raw": true},
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	kindRaw, err := parsed.requireValue("kind")
	if err != nil {
		return err
	}

	outFmt := strings.TrimSpace(parsed.optionalValue("output-format"))
	if outFmt == "" {
		outFmt = formatJSON
	}

	if err = validateExportArgs(kindRaw, outFmt); err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	var buf bytes.Buffer
	if err = executeExport(
		ctx,
		ctrl,
		kindRaw,
		outFmt,
		parsed.flagBool("include-raw"),
		&buf,
	); err != nil {
		return err
	}

	return writeExportResult(stdout, format, parsed.optionalValue(flagOut), kindRaw, outFmt, &buf)
}

func writeExportResult(
	stdout io.Writer,
	format, dest, kindRaw, outFmt string,
	buf *bytes.Buffer,
) error {
	outPath := strings.TrimSpace(dest)
	if outPath == "" {
		if _, err := stdout.Write(buf.Bytes()); err != nil {
			return fmt.Errorf("write export stdout: %w", err)
		}

		return nil
	}

	if err := writeFileAtomic(outPath, buf.Bytes()); err != nil {
		return err
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "export", map[string]any{
			"kind":          kindRaw,
			"output_format": outFmt,
			flagOut:         outPath,
			"bytes":         buf.Len(),
		})
	}

	if _, err := fmt.Fprintf(
		stdout,
		"exported kind=%s format=%s out=%s bytes=%d\n",
		kindRaw,
		outFmt,
		outPath,
		buf.Len(),
	); err != nil {
		return fmt.Errorf("write export summary: %w", err)
	}

	return nil
}

func validateExportArgs(kindRaw, outFmt string) error {
	if kindRaw == "bundle" {
		if outFmt != formatJSON {
			return fmt.Errorf(
				"--kind bundle only supports --output-format json (got %q): %w",
				outFmt,
				errUsage,
			)
		}

		return nil
	}

	if _, ok := mapExportSliceKind(kindRaw); !ok {
		return fmt.Errorf("unsupported --kind %q: %w", kindRaw, errUsage)
	}

	if outFmt != formatJSON && outFmt != "ndjson" && outFmt != "csv" {
		return fmt.Errorf("unsupported --output-format %q: %w", outFmt, errUsage)
	}

	return nil
}

func mapExportSliceKind(raw string) (controller.SliceKind, bool) {
	switch raw {
	case "transactions":
		return controller.SliceKind("transactions"), true
	case commandAccounts:
		return controller.SliceKind(commandAccounts), true
	case "pay-stubs", "pay_stubs":
		return controller.SliceKind("pay_stubs"), true
	case "statements":
		return controller.SliceKind("statements"), true
	case "batches":
		return controller.SliceKind("batches"), true
	case commandAudit, "audit_events":
		return controller.SliceKind("audit_events"), true
	default:
		return "", false
	}
}

func executeExport(
	ctx context.Context,
	ctrl *controller.Controller,
	kindRaw, outFmt string,
	includeRaw bool,
	w io.Writer,
) error {
	if kindRaw == "bundle" {
		if err := ctrl.ExportVaultBundle(ctx, controller.ExportOptions{
			IncludeRawArtifacts: includeRaw,
			ExportedAt:          "",
		}, w); err != nil {
			return fmt.Errorf("export bundle: %w", err)
		}

		return nil
	}

	sliceKind, _ := mapExportSliceKind(kindRaw)
	if err := ctrl.ExportSlice(ctx, controller.SliceRequest{
		Kind:   sliceKind,
		Format: controller.SliceFormat(outFmt),
		Transactions: ledger.TransactionFilter{
			AccountID:       "",
			BatchID:         "",
			DateFrom:        domain.Date{},
			DateTo:          domain.Date{},
			BucketID:        "",
			FlowTypeID:      "",
			MerchantGroupID: "",
			OnlyOverridden:  false,
			Search:          "",
		},
		PayStubs: ledger.PayStubFilter{
			Year:     0,
			Month:    0,
			StubType: "",
			Status:   "",
			BatchID:  "",
		},
		EntityType: "",
		EntityID:   "",
	}, w); err != nil {
		return fmt.Errorf("export slice: %w", err)
	}

	return nil
}

func writeFileAtomic(destPath string, data []byte) error {
	clean := filepath.Clean(destPath)
	parent := filepath.Dir(clean)

	tmp, err := os.CreateTemp(parent, ".ledger-export-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp export file: %w", err)
	}

	tmpPath := tmp.Name()

	if _, writeErr := tmp.Write(data); writeErr != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)

		return fmt.Errorf("write temp export file: %w", writeErr)
	}

	if closeErr := tmp.Close(); closeErr != nil {
		_ = os.Remove(tmpPath)

		return fmt.Errorf("close temp export file: %w", closeErr)
	}

	if linkErr := os.Link(tmpPath, clean); linkErr != nil {
		_ = os.Remove(tmpPath)

		return fmt.Errorf("publish export file: %w", linkErr)
	}

	if err = os.Remove(tmpPath); err != nil {
		return fmt.Errorf("remove temporary export link: %w", err)
	}

	return nil
}
