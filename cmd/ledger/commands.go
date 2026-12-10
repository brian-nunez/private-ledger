package main

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"text/tabwriter"

	"github.com/brian-nunez/private-ledger/internal/controller"
)

const (
	tabMinWidth = 2
	tabWidth    = 4
	tabPadding  = 2
	emptyCell   = "-"
	flagVault   = "vault"
)

func runVerify(ctx context.Context, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, filePath, err := requireVaultAndFile(parsed)
	if err != nil {
		return err
	}

	raw, err := readInputFile(filePath)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	res, err := ctrl.Verify(ctx, raw, filepath.Base(filePath))
	if err != nil {
		return fmt.Errorf("verify command: %w", err)
	}

	if err = writeReport(stdout, res.Report); err != nil {
		return err
	}

	if res.Report.HasErrors() {
		return fmt.Errorf("verification failed: %w", res.Report.BlockingError())
	}

	return nil
}

func runImport(ctx context.Context, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, filePath, err := requireVaultAndFile(parsed)
	if err != nil {
		return err
	}

	raw, err := readInputFile(filePath)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	res, importErr := ctrl.Import(ctx, raw, filepath.Base(filePath))
	if res != nil {
		if writeErr := writeImportSummary(stdout, res); writeErr != nil {
			return writeErr
		}
	}

	if importErr != nil {
		return fmt.Errorf("import command: %w", importErr)
	}

	return nil
}

func runBatches(ctx context.Context, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	batches, err := ctrl.ListBatches(ctx)
	if err != nil {
		return fmt.Errorf("list batches: %w", err)
	}

	tw := newTabWriter(stdout)

	if _, err = fmt.Fprintln(tw, "ID\tSTATE\tFORMAT\tSCHEMA\tCREATED_AT"); err != nil {
		return fmt.Errorf("write batches header: %w", err)
	}

	for _, b := range batches {
		if _, err = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%d\t%s\n",
			b.ID,
			b.State,
			b.SourceFormat,
			b.SchemaVersion,
			b.CreatedAt,
		); err != nil {
			return fmt.Errorf("write batch row: %w", err)
		}
	}

	if err = tw.Flush(); err != nil {
		return fmt.Errorf("flush batches table: %w", err)
	}

	return nil
}

func runTransactions(ctx context.Context, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	txs, err := ctrl.ListTransactions(ctx)
	if err != nil {
		return fmt.Errorf("list transactions: %w", err)
	}

	tw := newTabWriter(stdout)

	const header = "ID\tDATE\tAMOUNT\tFLOW_TYPE\tBUCKET\tGROUP\tDESCRIPTION\tOVERRIDES"
	if _, err = fmt.Fprintln(tw, header); err != nil {
		return fmt.Errorf("write transactions header: %w", err)
	}

	for _, tx := range txs {
		overrides := emptyCell
		if len(tx.OverriddenFields) > 0 {
			overrides = strings.Join(tx.OverriddenFields, ",")
		}

		if _, err = fmt.Fprintf(
			tw,
			"%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			tx.ID,
			tx.PostedDate.String(),
			tx.Amount.Format(),
			cellOrDash(tx.FlowTypeID),
			cellOrDash(tx.BucketID),
			cellOrDash(tx.MerchantGroupID),
			tx.DisplayDescription,
			overrides,
		); err != nil {
			return fmt.Errorf("write transaction row: %w", err)
		}
	}

	if err = tw.Flush(); err != nil {
		return fmt.Errorf("flush transactions table: %w", err)
	}

	return nil
}

func runEdit(ctx context.Context, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{
			flagVault: true,
			"tx":      true,
			"field":   true,
			"value":   true,
			"reason":  true,
		},
		nil,
	)
	if err != nil {
		return err
	}

	if len(parsed.pos) > 0 {
		return fmt.Errorf("%s: %w", strings.Join(parsed.pos, " "), errUnexpectedArgs)
	}

	vaultPath, txID, field, value, err := requireEditFlags(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	event, err := ctrl.EditTransaction(ctx, txID, field, value, parsed.optionalValue("reason"))
	if err != nil {
		return fmt.Errorf("edit transaction: %w", err)
	}

	if _, err = fmt.Fprintf(
		stdout,
		"updated transaction %s field %s (%q -> %q) audit=%s\n",
		event.EntityID,
		event.FieldName,
		event.OldValue,
		event.NewValue,
		event.ID,
	); err != nil {
		return fmt.Errorf("write edit output: %w", err)
	}

	return nil
}

func runRollback(ctx context.Context, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, "batch": true},
		map[string]bool{"force": true},
	)
	if err != nil {
		return err
	}

	if len(parsed.pos) > 0 {
		return fmt.Errorf("%s: %w", strings.Join(parsed.pos, " "), errUnexpectedArgs)
	}

	vaultPath, err := parsed.requireValue(flagVault)
	if err != nil {
		return err
	}

	batchID, err := parsed.requireValue("batch")
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	batch, err := ctrl.Rollback(ctx, batchID, parsed.flagBool("force"))
	if err != nil {
		return fmt.Errorf("rollback batch: %w", err)
	}

	if _, err = fmt.Fprintf(
		stdout,
		"batch %s state=%s\n",
		batch.ID,
		batch.State,
	); err != nil {
		return fmt.Errorf("write rollback output: %w", err)
	}

	return nil
}

func requireVaultAndFile(parsed *parsedArgs) (string, string, error) {
	vaultPath, err := parsed.requireValue(flagVault)
	if err != nil {
		return "", "", err
	}

	if len(parsed.pos) == 0 {
		return "", "", fmt.Errorf("input file: %w", errMissingArg)
	}

	if len(parsed.pos) > 1 {
		return "", "", fmt.Errorf("%s: %w", strings.Join(parsed.pos[1:], " "), errUnexpectedArgs)
	}

	return vaultPath, parsed.pos[0], nil
}

func requireVaultOnly(parsed *parsedArgs) (string, error) {
	vaultPath, err := parsed.requireValue(flagVault)
	if err != nil {
		return "", err
	}

	if len(parsed.pos) > 0 {
		return "", fmt.Errorf("%s: %w", strings.Join(parsed.pos, " "), errUnexpectedArgs)
	}

	return vaultPath, nil
}

func requireEditFlags(parsed *parsedArgs) (string, string, string, string, error) {
	vaultPath, err := parsed.requireValue(flagVault)
	if err != nil {
		return "", "", "", "", err
	}

	txID, err := parsed.requireValue("tx")
	if err != nil {
		return "", "", "", "", err
	}

	field, err := parsed.requireValue("field")
	if err != nil {
		return "", "", "", "", err
	}

	value, err := parsed.requireValue("value")
	if err != nil {
		return "", "", "", "", err
	}

	return vaultPath, txID, field, value, nil
}

func openController(ctx context.Context, vaultPath string) (*controller.Controller, error) {
	ctrl, err := controller.NewBuilder().WithVaultPath(vaultPath).Build(ctx)
	if err != nil {
		return nil, fmt.Errorf("open vault %q: %w", vaultPath, err)
	}

	return ctrl, nil
}

func readInputFile(filePath string) ([]byte, error) {
	absPath, err := filepath.Abs(filePath)
	if err != nil {
		return nil, fmt.Errorf("resolve input path %q: %w", filePath, err)
	}

	raw, err := fs.ReadFile(os.DirFS(filepath.Dir(absPath)), filepath.Base(absPath))
	if err != nil {
		return nil, fmt.Errorf("read input file %q: %w", filePath, err)
	}

	return raw, nil
}

func writeImportSummary(stdout io.Writer, res *controller.ImportResult) error {
	if _, err := fmt.Fprintf(
		stdout,
		"batch=%s state=%s applied=%d\n",
		res.Batch.ID,
		res.Batch.State,
		res.RecordsApplied,
	); err != nil {
		return fmt.Errorf("write import summary: %w", err)
	}

	return writeReport(stdout, res.Report)
}

func writeReport(stdout io.Writer, report *controller.VerificationReport) error {
	if report == nil {
		return nil
	}

	if _, err := fmt.Fprintf(
		stdout,
		"errors=%d warnings=%d to_add=%d duplicates=%d conflicts=%d\n",
		len(report.Errors),
		len(report.Warnings),
		len(report.ToAdd),
		len(report.Duplicates),
		len(report.Conflicts),
	); err != nil {
		return fmt.Errorf("write verification summary: %w", err)
	}

	for _, issue := range report.Errors {
		if _, err := fmt.Fprintf(
			stdout,
			"ERROR [%s] %s: %s\n",
			issue.Code,
			issue.Field,
			issue.Message,
		); err != nil {
			return fmt.Errorf("write verification error: %w", err)
		}
	}

	for _, issue := range report.Warnings {
		if _, err := fmt.Fprintf(
			stdout,
			"WARN [%s] %s: %s\n",
			issue.Code,
			issue.Field,
			issue.Message,
		); err != nil {
			return fmt.Errorf("write verification warning: %w", err)
		}
	}

	for _, conflict := range report.Conflicts {
		if _, err := fmt.Fprintf(
			stdout,
			"CONFLICT [%s] %s: %s\n",
			conflict.Kind,
			conflict.EntityID,
			conflict.Message,
		); err != nil {
			return fmt.Errorf("write verification conflict: %w", err)
		}
	}

	return nil
}

func newTabWriter(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, tabMinWidth, tabWidth, tabPadding, ' ', 0)
}

func cellOrDash(val string) string {
	if strings.TrimSpace(val) == "" {
		return emptyCell
	}

	return val
}
