// Command ledger provides the thin CLI entrypoint for PrivateLedger.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

type invocation struct {
	args   []string
	stdout io.Writer
	stderr io.Writer
	exit   func(int)
}

var process = invocation{
	args:   os.Args[1:],
	stdout: os.Stdout,
	stderr: os.Stderr,
	exit:   os.Exit,
}

func main() {
	process.exit(run(context.Background(), process.args, process.stdout, process.stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	format, rest, err := extractGlobalFormat(args)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)

		return exitUsage
	}

	if len(rest) == 0 {
		return handleMissingCommand(format, stdout, stderr)
	}

	cmd := rest[0]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		if writeErr := writeUsage(stdout); writeErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", writeErr)

			return exitError
		}

		return exitOK
	}

	if dispatchErr := dispatch(ctx, cmd, format, rest[1:], stdout); dispatchErr != nil {
		return handleCommandError(cmd, format, dispatchErr, stdout, stderr)
	}

	return exitOK
}

func handleMissingCommand(format string, stdout, stderr io.Writer) int {
	if format == formatJSON {
		if err := writeJSONError(
			stdout,
			"",
			fmt.Errorf("missing command: %w", errUsage),
		); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		}

		return exitUsage
	}

	if err := writeUsage(stderr); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
	}

	return exitUsage
}

func handleCommandError(cmd, format string, err error, stdout, stderr io.Writer) int {
	code, _ := resolveExitAndCode(err)
	if format == formatJSON {
		if writeErr := writeJSONError(stdout, cmd, err); writeErr != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", writeErr)
		}

		return code
	}

	_, _ = fmt.Fprintf(stderr, "error: %v\n", err)

	return code
}

func dispatch(
	ctx context.Context,
	cmd, format string,
	args []string,
	stdout io.Writer,
) error {
	switch cmd {
	case "verify":
		return runVerify(ctx, format, args, stdout)
	case "import":
		return runImport(ctx, format, args, stdout)
	case "batches":
		return runBatches(ctx, format, args, stdout)
	case "transactions":
		return runTransactions(ctx, format, args, stdout)
	case "edit":
		return runEdit(ctx, format, args, stdout)
	case "rollback":
		return runRollback(ctx, format, args, stdout)
	default:
		return fmt.Errorf("%q: %w", cmd, errUnknownCommand)
	}
}

func writeUsage(w io.Writer) error {
	const usage = `usage: ledger [--format table|json] <command> [flags] [args]

commands:
  verify       --vault <path> <file>
  import       --vault <path> <file>
  batches      --vault <path>
  transactions --vault <path> [--account <id>] [--batch <id>] [--from YYYY-MM-DD] [--to YYYY-MM-DD]
                              [--bucket <id>] [--flow-type <id>] [--overridden-only] [--search <text>]
  edit         --vault <path> --tx <id> --field <field> --value <val> [--reason <text>]
  rollback     --vault <path> --batch <id> [--force]
`

	if _, err := io.WriteString(w, usage); err != nil {
		return fmt.Errorf("write usage: %w", err)
	}

	return nil
}
