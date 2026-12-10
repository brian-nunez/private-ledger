// Command ledger provides the thin CLI entrypoint for PrivateLedger.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
)

const (
	exitOK    = 0
	exitError = 1
)

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		if err := writeUsage(stderr); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)
		}

		return exitError
	}

	cmd := args[0]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		if err := writeUsage(stdout); err != nil {
			_, _ = fmt.Fprintf(stderr, "error: %v\n", err)

			return exitError
		}

		return exitOK
	}

	if err := dispatch(ctx, cmd, args[1:], stdout); err != nil {
		_, _ = fmt.Fprintf(stderr, "error: %v\n", err)

		return exitError
	}

	return exitOK
}

func dispatch(ctx context.Context, cmd string, args []string, stdout io.Writer) error {
	switch cmd {
	case "verify":
		return runVerify(ctx, args, stdout)
	case "import":
		return runImport(ctx, args, stdout)
	case "batches":
		return runBatches(ctx, args, stdout)
	case "transactions":
		return runTransactions(ctx, args, stdout)
	case "edit":
		return runEdit(ctx, args, stdout)
	case "rollback":
		return runRollback(ctx, args, stdout)
	default:
		return fmt.Errorf("%q: %w", cmd, errUnknownCommand)
	}
}

func writeUsage(w io.Writer) error {
	const usage = `usage: ledger <command> [flags] [args]

commands:
  verify       --vault <path> <file>
  import       --vault <path> <file>
  batches      --vault <path>
  transactions --vault <path>
  edit         --vault <path> --tx <id> --field <field> --value <val> [--reason <text>]
  rollback     --vault <path> --batch <id> [--force]
`

	if _, err := io.WriteString(w, usage); err != nil {
		return fmt.Errorf("write usage: %w", err)
	}

	return nil
}
