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
	handler, ok := commandHandlers[cmd]
	if !ok {
		return fmt.Errorf("%q: %w", cmd, errUnknownCommand)
	}

	return handler(ctx, format, args, stdout)
}

const (
	flagOut         = "out"
	flagBatch       = "batch"
	flagReason      = "reason"
	commandAccounts = "accounts"
	commandAudit    = "audit"
)

var commandHandlers = map[string]func(context.Context, string, []string, io.Writer) error{
	"serve":          runServe,
	"analytics":      runAnalytics,
	"verify":         runVerify,
	"import":         runImport,
	"batches":        runBatches,
	"transactions":   runTransactions,
	"edit":           runEdit,
	"rollback":       runRollback,
	"backup":         runBackup,
	"restore":        runRestore,
	"check":          runCheck,
	"replay-verify":  runReplayVerify,
	"diff":           runDiff,
	"stage":          runStage,
	"commit":         runCommit,
	"reject":         runReject,
	"export":         runExport,
	commandAccounts:  runAccounts,
	"pay-stubs":      runPayStubs,
	"reset-override": runResetOverride,
	"rules":          runRules,
	"taxonomy":       runTaxonomy,
	"income":         runIncome,
	commandAudit:     runAudit,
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
  backup       --vault <path> --out <new-file>
  restore      --vault <path> --from <backup> [--backup-dir <dir>]
  check        --vault <path>
  replay-verify --vault <path>
  diff         --vault <path> <file>
  stage        --vault <path> <file>
  commit       --vault <path> --batch <id>
  reject       --vault <path> --batch <id> [--reason <text>]
  export       --vault <path> --kind <kind> [--output-format json|ndjson|csv] [--out <new-file>]
  serve        --vault <path> [--addr 127.0.0.1:8420] [--static-dir <dir>]
  analytics    overview|cashflow --vault <path> [--months <count>]
  analytics    income --vault <path> [--year <year>]
  analytics    projections --vault <path> [--year <year>] [--month <month>] [--years <count>]
  accounts     --vault <path>
  pay-stubs    --vault <path> [--year <year>] [--month <month>] [--batch <id>]
  reset-override --vault <path> --entity transaction|pay_stub --id <id> --field <field> [--reason <text>]
  rules        --vault <path> [--apply]
  taxonomy     --vault <path>
  income       --vault <path> --year <year> [--apply-baseline]
  audit        --vault <path> [--entity-type <type>] [--entity-id <id>]

Export kinds are bundle, transactions, accounts, pay-stubs, statements, batches, and audit.
Bundles use JSON only and accept --include-raw to include original artifacts.

Close all clients before restoring a vault and keep it offline until restore completes.
verify, import, diff and stage accept --input-format csv --profile <file>.
`

	if _, err := io.WriteString(w, usage); err != nil {
		return fmt.Errorf("write usage: %w", err)
	}

	return nil
}
