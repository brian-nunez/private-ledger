package main

import (
	"context"
	"fmt"
	"io"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

func runBackup(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(args, map[string]bool{flagVault: true, flagOut: true}, nil)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	destPath, err := parsed.requireValue(flagOut)
	if err != nil {
		return err
	}

	ctrl, err := openController(ctx, vaultPath)
	if err != nil {
		return err
	}

	defer func() { _ = ctrl.Close() }()

	res, err := ctrl.Backup(ctx, destPath)
	if err != nil {
		return fmt.Errorf("backup vault: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "backup", map[string]any{
			"path":           res.Path,
			"sha256":         res.SHA256,
			"size_bytes":     res.SizeBytes,
			"schema_version": res.SchemaVersion,
		})
	}

	if _, err = fmt.Fprintf(
		stdout,
		"backup=%s sha256=%s bytes=%d schema=%d\n",
		res.Path,
		res.SHA256,
		res.SizeBytes,
		res.SchemaVersion,
	); err != nil {
		return fmt.Errorf("write backup output: %w", err)
	}

	return nil
}

func runRestore(ctx context.Context, format string, args []string, stdout io.Writer) error {
	parsed, err := parseCommandArgs(
		args,
		map[string]bool{flagVault: true, "from": true, "backup-dir": true},
		nil,
	)
	if err != nil {
		return err
	}

	vaultPath, err := requireVaultOnly(parsed)
	if err != nil {
		return err
	}

	fromPath, err := parsed.requireValue("from")
	if err != nil {
		return err
	}

	res, err := controller.Restore(ctx, fromPath, vaultPath, parsed.optionalValue("backup-dir"))
	if err != nil {
		return fmt.Errorf("restore vault: %w", err)
	}

	if format == formatJSON {
		return writeJSONSuccess(stdout, "restore", map[string]any{
			"restored_path":   res.RestoredPath,
			"backup_sha256":   res.BackupSHA256,
			"pre_restore_bak": res.PreRestoreBackupPath,
		})
	}

	if _, err = fmt.Fprintf(
		stdout,
		"restored=%s sha256=%s safety_backup=%s\n",
		res.RestoredPath,
		res.BackupSHA256,
		res.PreRestoreBackupPath,
	); err != nil {
		return fmt.Errorf("write restore output: %w", err)
	}

	return nil
}

func runCheck(ctx context.Context, format string, args []string, stdout io.Writer) error {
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

	report, err := ctrl.VerifyVaultIntegrity(ctx)
	if err != nil {
		return fmt.Errorf("check vault integrity: %w", err)
	}

	if format == formatJSON {
		if !report.Healthy {
			return fmt.Errorf(
				"vault integrity failed (%d errors): %w",
				len(report.Errors),
				domain.ErrVerificationFailed,
			)
		}

		return writeJSONSuccess(stdout, "check", report)
	}

	if _, err = fmt.Fprintf(
		stdout,
		"healthy=%t checks=%d errors=%d warnings=%d\n",
		report.Healthy,
		len(report.ChecksRun),
		len(report.Errors),
		len(report.Warnings),
	); err != nil {
		return fmt.Errorf("write check output: %w", err)
	}

	if !report.Healthy {
		return fmt.Errorf(
			"vault integrity failed (%d errors): %w",
			len(report.Errors),
			domain.ErrVerificationFailed,
		)
	}

	return nil
}

func runReplayVerify(ctx context.Context, format string, args []string, stdout io.Writer) error {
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

	report, err := ctrl.ReplayVerify(ctx)
	if err != nil {
		return fmt.Errorf("replay verify: %w", err)
	}

	if format == formatJSON {
		if !report.Clean {
			return fmt.Errorf(
				"replay verification failed (%d divergences, %d batch errors): %w",
				len(report.Divergences),
				len(report.BatchErrors),
				domain.ErrVerificationFailed,
			)
		}

		return writeJSONSuccess(stdout, "replay-verify", report)
	}

	if _, err = fmt.Fprintf(
		stdout,
		"clean=%t replayed=%d expected_drift=%d divergences=%d batch_errors=%d\n",
		report.Clean,
		report.BatchesReplayed,
		len(report.ExpectedDrift),
		len(report.Divergences),
		len(report.BatchErrors),
	); err != nil {
		return fmt.Errorf("write replay-verify output: %w", err)
	}

	if !report.Clean {
		return fmt.Errorf(
			"replay verification failed (%d divergences, %d batch errors): %w",
			len(report.Divergences),
			len(report.BatchErrors),
			domain.ErrVerificationFailed,
		)
	}

	return nil
}
