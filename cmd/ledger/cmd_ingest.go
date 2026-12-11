package main

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/controller"
)

const (
	flagInputFormat = "input-format"
	flagProfile     = "profile"
)

func resolveInputFormatAndController(
	ctx context.Context,
	vaultPath string,
	parsed *parsedArgs,
) (*controller.Controller, string, error) {
	inputFmt := strings.TrimSpace(parsed.optionalValue(flagInputFormat))
	if inputFmt == "" {
		inputFmt = controller.FormatJSONV1
	}

	builder := controller.NewBuilder().WithVaultPath(vaultPath)

	switch inputFmt {
	case controller.FormatJSONV1:
	case controller.FormatCSV:
		profilePath := strings.TrimSpace(parsed.optionalValue(flagProfile))
		if profilePath == "" {
			return nil, "", fmt.Errorf("--profile is required for csv input: %w", errMissingFlag)
		}

		profBytes, err := readInputFile(profilePath)
		if err != nil {
			return nil, "", err
		}

		prof, err := controller.ParseCSVProfile(profBytes)
		if err != nil {
			return nil, "", fmt.Errorf("load csv profile: %w", err)
		}

		dec, err := controller.NewCSVDecoder(prof)
		if err != nil {
			return nil, "", fmt.Errorf("init csv decoder: %w", err)
		}

		builder = builder.WithDecoder(dec)
	default:
		return nil, "", fmt.Errorf(
			"--%s %q (expected %s or %s): %w",
			flagInputFormat,
			inputFmt,
			controller.FormatJSONV1,
			controller.FormatCSV,
			errUsage,
		)
	}

	ctrl, err := builder.Build(ctx)
	if err != nil {
		return nil, "", fmt.Errorf("open vault %q: %w", vaultPath, err)
	}

	return ctrl, inputFmt, nil
}

func runDiff(ctx context.Context, format string, args []string, stdout io.Writer) error {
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

	ctrl, inputFmt, err := resolveInputFormatAndController(ctx, vaultPath, parsed)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	diff, err := ctrl.Diff(ctx, inputFmt, raw, filepath.Base(filePath))
	if err != nil {
		return fmt.Errorf("diff command: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "diff", diffToCLIJSON(diff))
	}

	if _, err = fmt.Fprintf(
		stdout,
		"can_commit=%t errors=%d warnings=%d to_add=%d duplicates=%d conflicts=%d accounts=%d\n",
		diff.CanCommit,
		diff.Errors,
		diff.Warnings,
		diff.ToAdd,
		diff.Duplicates,
		diff.Conflicts,
		len(diff.Accounts),
	); err != nil {
		return fmt.Errorf("write diff output: %w", err)
	}

	return nil
}

func runStage(ctx context.Context, format string, args []string, stdout io.Writer) error {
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

	ctrl, inputFmt, err := resolveInputFormatAndController(ctx, vaultPath, parsed)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	res, err := ctrl.Stage(ctx, inputFmt, raw, filepath.Base(filePath))
	if err != nil {
		return fmt.Errorf("stage command: %w", err)
	}

	if format == formatJSON {
		if res.Report.HasErrors() {
			return fmt.Errorf("stage rejected: %w", res.Report.BlockingError())
		}

		return writeJSONSuccess(stdout, "stage", map[string]any{
			flagBatch: batchToCLIJSON(res.Batch),
			"report":  reportToCLIJSON(res.Report),
		})
	}

	if _, err = fmt.Fprintf(
		stdout,
		"batch=%s state=%s\n",
		res.Batch.ID,
		res.Batch.State,
	); err != nil {
		return fmt.Errorf("write stage output: %w", err)
	}

	if res.Report.HasErrors() {
		return fmt.Errorf("stage rejected: %w", res.Report.BlockingError())
	}

	return nil
}

func runCommit(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true, flagBatch: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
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

	res, err := ctrl.CommitBatch(ctx, batchID)
	if err != nil {
		return fmt.Errorf("commit batch: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "commit", map[string]any{
			flagBatch:         batchToCLIJSON(res.Batch),
			"records_applied": res.RecordsApplied,
		})
	}

	if _, err = fmt.Fprintf(
		stdout,
		"batch=%s state=%s applied=%d\n",
		res.Batch.ID,
		res.Batch.State,
		res.RecordsApplied,
	); err != nil {
		return fmt.Errorf("write commit output: %w", err)
	}

	return nil
}

func runReject(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, flagBatch: true, flagReason: true},
		nil,
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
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

	batch, ev, err := ctrl.RejectBatch(ctx, batchID, parsed.optionalValue(flagReason))
	if err != nil {
		return fmt.Errorf("reject batch: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "reject", map[string]any{
			flagBatch:    batchToCLIJSON(batch),
			commandAudit: auditToCLIJSON(ev),
		})
	}

	if _, err = fmt.Fprintf(
		stdout,
		"batch=%s state=%s audit=%s\n",
		batch.ID,
		batch.State,
		ev.ID,
	); err != nil {
		return fmt.Errorf("write reject output: %w", err)
	}

	return nil
}

type cliAccountDiffJSON struct {
	AccountID     string  `json:"account_id,omitempty"`
	Institution   string  `json:"institution"`
	Name          string  `json:"name"`
	MaskLast4     string  `json:"mask_last4,omitempty"`
	IsNew         bool    `json:"is_new"`
	BeforeBalance *string `json:"before_balance,omitempty"`
	AfterBalance  *string `json:"after_balance,omitempty"`
	Delta         *string `json:"delta,omitempty"`
}

func diffToCLIJSON(diff *controller.DiffSummary) map[string]any {
	accts := make([]cliAccountDiffJSON, 0, len(diff.Accounts))
	for _, a := range diff.Accounts {
		item := cliAccountDiffJSON{
			AccountID:     a.AccountID,
			Institution:   a.Institution,
			Name:          a.Name,
			MaskLast4:     a.MaskLast4,
			IsNew:         a.IsNew,
			BeforeBalance: nil,
			AfterBalance:  nil,
			Delta:         nil,
		}
		if a.BeforeBalance != nil {
			s := a.BeforeBalance.Format()
			item.BeforeBalance = &s
		}

		if a.AfterBalance != nil {
			s := a.AfterBalance.Format()
			item.AfterBalance = &s
		}

		if a.Delta != nil {
			s := a.Delta.Format()
			item.Delta = &s
		}

		accts = append(accts, item)
	}

	return map[string]any{
		"payload_type":  string(diff.PayloadType),
		"can_commit":    diff.CanCommit,
		"errors":        diff.Errors,
		"warnings":      diff.Warnings,
		"to_add":        diff.ToAdd,
		"duplicates":    diff.Duplicates,
		"conflicts":     diff.Conflicts,
		commandAccounts: accts,
		"report":        reportToCLIJSON(diff.Report),
	}
}
