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
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const (
	tabMinWidth = 2
	tabWidth    = 4
	tabPadding  = 2
	emptyCell   = "-"
	flagVault   = "vault"
)

func runVerify(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, flagInputFormat: true, flagProfile: true},
		nil,
	)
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

	ctrl, inputFormat, err := resolveInputFormatAndController(ctx, vaultPath, parsed)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	res, err := ctrl.VerifyFormat(ctx, inputFormat, raw, filepath.Base(filePath))
	if err != nil {
		return fmt.Errorf("verify command: %w", err)
	}

	if format == formatJSON {
		if res.Report.HasErrors() {
			return fmt.Errorf("verification failed: %w", res.Report.BlockingError())
		}

		return writeJSONSuccess(stdout, "verify", reportToCLIJSON(res.Report))
	}

	if err = writeReport(stdout, res.Report); err != nil {
		return err
	}

	if res.Report.HasErrors() {
		return fmt.Errorf("verification failed: %w", res.Report.BlockingError())
	}

	return nil
}

func runImport(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, flagInputFormat: true, flagProfile: true},
		nil,
	)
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

	ctrl, inputFormat, err := resolveInputFormatAndController(ctx, vaultPath, parsed)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	res, importErr := ctrl.ImportFormat(ctx, inputFormat, raw, filepath.Base(filePath))
	if format == formatJSON {
		if importErr != nil {
			return fmt.Errorf("import command: %w", importErr)
		}

		return writeJSONSuccess(stdout, "import", cliImportJSON{
			Batch:          batchToCLIJSON(res.Batch),
			RecordsApplied: res.RecordsApplied,
			Report:         reportToCLIJSON(res.Report),
		})
	}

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

func runBatches(ctx context.Context, format string, args []string, stdout io.Writer) error {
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

	if format == formatJSON {
		items := make([]cliBatchJSON, 0, len(batches))
		for _, b := range batches {
			items = append(items, batchToCLIJSON(b))
		}

		return writeJSONSuccess(stdout, "batches", items)
	}

	const header = "ID\tSTATE\tFORMAT\tSCHEMA\tCREATED_AT"

	return writeTable(stdout, "batches", header, batches, formatBatchRow)
}

func runTransactions(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{
			flagVault:        true,
			"account":        true,
			flagBatch:        true,
			"from":           true,
			"to":             true,
			"bucket":         true,
			"flow-type":      true,
			"merchant-group": true,
			"search":         true,
		},
		map[string]bool{"overridden-only": true},
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	filter, err := parseTransactionFilterFlags(parsed)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	txs, err := ctrl.ListTransactionsFiltered(ctx, filter)
	if err != nil {
		return fmt.Errorf("list transactions: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "transactions", transactionsToCLIJSON(txs))
	}

	const header = "ID\tDATE\tAMOUNT\tFLOW_TYPE\tBUCKET\tGROUP\tDESCRIPTION\tOVERRIDES"

	return writeTable(stdout, "transactions", header, txs, formatTransactionRow)
}

func parseTransactionFilterFlags(parsed *parsedArgs) (ledger.TransactionFilter, error) {
	dateFrom, err := parseOptionalDateFlag(parsed, "from")
	if err != nil {
		return ledger.TransactionFilter{}, err
	}

	dateTo, err := parseOptionalDateFlag(parsed, "to")
	if err != nil {
		return ledger.TransactionFilter{}, err
	}

	return ledger.TransactionFilter{
		AccountID:       parsed.optionalValue("account"),
		BatchID:         parsed.optionalValue(flagBatch),
		DateFrom:        dateFrom,
		DateTo:          dateTo,
		BucketID:        parsed.optionalValue("bucket"),
		FlowTypeID:      parsed.optionalValue("flow-type"),
		MerchantGroupID: parsed.optionalValue("merchant-group"),
		OnlyOverridden:  parsed.flagBool("overridden-only"),
		Search:          parsed.optionalValue("search"),
	}, nil
}

func parseOptionalDateFlag(parsed *parsedArgs, flagName string) (domain.Date, error) {
	raw := strings.TrimSpace(parsed.optionalValue(flagName))
	if raw == "" {
		return domain.Date{}, nil
	}

	d, err := domain.ParseDate(raw)
	if err != nil {
		return domain.Date{}, fmt.Errorf("--%s %q: %w: %w", flagName, raw, errUsage, err)
	}

	return d, nil
}

func writeTable[T any](
	stdout io.Writer,
	name, header string,
	entries []T,
	format func(T) string,
) error {
	tw := tabwriter.NewWriter(stdout, tabMinWidth, tabWidth, tabPadding, ' ', 0)

	for i := range len(entries) + 1 {
		row := header
		if i != 0 {
			row = format(entries[i-1])
		}

		if _, err := fmt.Fprintln(tw, row); err != nil {
			return fmt.Errorf("write %s table row: %w", name, err)
		}
	}

	if err := tw.Flush(); err != nil {
		return fmt.Errorf("flush %s table: %w", name, err)
	}

	return nil
}

func formatBatchRow(batch domain.ImportBatch) string {
	return fmt.Sprintf(
		"%s\t%s\t%s\t%d\t%s",
		batch.ID,
		batch.State,
		batch.SourceFormat,
		batch.SchemaVersion,
		batch.CreatedAt,
	)
}

func formatTransactionRow(tx domain.Transaction) string {
	overrides := emptyCell
	if len(tx.OverriddenFields) > 0 {
		overrides = strings.Join(tx.OverriddenFields, ",")
	}

	return fmt.Sprintf(
		"%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s",
		tx.ID,
		tx.PostedDate.String(),
		tx.Amount.Format(),
		cellOrDash(tx.FlowTypeID),
		cellOrDash(tx.BucketID),
		cellOrDash(tx.MerchantGroupID),
		tx.DisplayDescription,
		overrides,
	)
}

func runEdit(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{
			flagVault:  true,
			"tx":       true,
			"field":    true,
			"value":    true,
			flagReason: true,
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

	event, err := ctrl.EditTransaction(ctx, txID, field, value, parsed.optionalValue(flagReason))
	if err != nil {
		return fmt.Errorf("edit transaction: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "edit", auditToCLIJSON(event))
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

func runRollback(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, flagBatch: true},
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

	batchID, err := parsed.requireValue(flagBatch)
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

	if format == formatJSON {
		return writeJSONSuccess(stdout, "rollback", batchToCLIJSON(batch))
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
	cleanPath := filepath.Clean(filePath)

	raw, err := fs.ReadFile(os.DirFS(filepath.Dir(cleanPath)), filepath.Base(cleanPath))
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

func cellOrDash(val string) string {
	if strings.TrimSpace(val) == "" {
		return emptyCell
	}

	return val
}
