package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const (
	exitOK           = 0
	exitError        = 1
	exitUsage        = 2
	exitVerification = 3
	exitConflict     = 4
	exitNotFound     = 5

	formatTable = "table"
	formatJSON  = "json"
)

var (
	errInvalidFormat = errors.New("invalid output format")
	errUsage         = errors.New("invalid arguments")
)

type jsonSuccessEnvelope struct {
	OK      bool   `json:"ok"`
	Command string `json:"command"`
	Data    any    `json:"data"`
}

type jsonErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type jsonErrorEnvelope struct {
	OK      bool            `json:"ok"`
	Command string          `json:"command"`
	Error   jsonErrorDetail `json:"error"`
}

func resolveExitAndCode(err error) (int, string) {
	if isUsageError(err) {
		return exitUsage, "usage_error"
	}

	if errors.Is(err, domain.ErrNotFound) {
		return exitNotFound, "not_found"
	}

	if isConflictError(err) {
		return exitConflict, "conflict"
	}

	if isVerificationError(err) {
		return exitVerification, "verification_failed"
	}

	return exitError, "runtime_error"
}

func isUsageError(err error) bool {
	return errors.Is(err, errUnknownCommand) ||
		errors.Is(err, errMissingFlag) ||
		errors.Is(err, errMissingArg) ||
		errors.Is(err, errUnknownFlag) ||
		errors.Is(err, errMissingValue) ||
		errors.Is(err, errUnexpectedArgs) ||
		errors.Is(err, errInvalidFormat) ||
		errors.Is(err, errUsage)
}

func isConflictError(err error) bool {
	return errors.Is(err, domain.ErrDuplicateArtifact) ||
		errors.Is(err, domain.ErrConflict) ||
		errors.Is(err, domain.ErrManualOverrideConflict) ||
		errors.Is(err, domain.ErrInvalidTransition) ||
		errors.Is(err, domain.ErrInvalidState)
}

func isVerificationError(err error) bool {
	return errors.Is(err, controller.ErrBackupInvalid) ||
		errors.Is(err, domain.ErrVerificationFailed) ||
		errors.Is(err, domain.ErrInvalidMoney) ||
		errors.Is(err, domain.ErrInvalidDate) ||
		errors.Is(err, domain.ErrInvalidRate) ||
		errors.Is(err, domain.ErrInvalidEnum) ||
		errors.Is(err, domain.ErrInvalidPayloadType) ||
		errors.Is(err, domain.ErrUnsupportedSchemaVersion) ||
		errors.Is(err, domain.ErrEmptyField) ||
		errors.Is(err, ledger.ErrInvalidField)
}

func extractGlobalFormat(args []string) (string, []string, error) {
	format := formatTable
	rest := make([]string, 0, len(args))

	for len(args) > 0 {
		arg := args[0]
		args = args[1:]

		if arg == "--" {
			rest = append(rest, arg)
			rest = append(rest, args...)

			break
		}

		if val, ok := strings.CutPrefix(arg, "--format="); ok {
			format = val

			continue
		}

		if arg == "--format" {
			if len(args) == 0 {
				return "", nil, fmt.Errorf("--format: %w", errMissingValue)
			}

			format = args[0]
			args = args[1:]

			continue
		}

		rest = append(rest, arg)
	}

	if format != formatTable && format != formatJSON {
		return "", nil, fmt.Errorf(
			"--format %q (expected %s or %s): %w",
			format,
			formatTable,
			formatJSON,
			errInvalidFormat,
		)
	}

	return format, rest, nil
}

func writeJSONSuccess(w io.Writer, cmd string, data any) error {
	env := jsonSuccessEnvelope{
		OK:      true,
		Command: cmd,
		Data:    data,
	}

	return encodeCLIJSON(w, env)
}

func writeJSONError(w io.Writer, cmd string, err error) error {
	_, code := resolveExitAndCode(err)
	env := jsonErrorEnvelope{
		OK:      false,
		Command: cmd,
		Error: jsonErrorDetail{
			Code:    code,
			Message: err.Error(),
		},
	}

	return encodeCLIJSON(w, env)
}

func encodeCLIJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)

	if err := enc.Encode(v); err != nil {
		return fmt.Errorf("encode json output: %w", err)
	}

	return nil
}

type cliIssueJSON struct {
	Code    string `json:"code"`
	Field   string `json:"field"`
	Message string `json:"message"`
}

type cliConflictJSON struct {
	Kind             string   `json:"kind"`
	EntityID         string   `json:"entity_id"`
	Fingerprint      string   `json:"fingerprint"`
	OverriddenFields []string `json:"overridden_fields"`
	Message          string   `json:"message"`
}

type cliReportJSON struct {
	Errors     []cliIssueJSON    `json:"errors"`
	Warnings   []cliIssueJSON    `json:"warnings"`
	ToAdd      int               `json:"to_add"`
	Duplicates int               `json:"duplicates"`
	Conflicts  []cliConflictJSON `json:"conflicts"`
}

type cliImportJSON struct {
	Batch          cliBatchJSON  `json:"batch"`
	RecordsApplied int           `json:"records_applied"`
	Report         cliReportJSON `json:"report"`
}

type cliBatchJSON struct {
	ID             string `json:"id"`
	State          string `json:"state"`
	SourceFormat   string `json:"source_format"`
	SchemaVersion  int    `json:"schema_version"`
	ArtifactSHA256 string `json:"artifact_sha256"`
	CreatedAt      string `json:"created_at"`
	CommittedAt    string `json:"committed_at,omitempty"`
	RolledBackAt   string `json:"rolled_back_at,omitempty"`
}

type cliTransactionJSON struct {
	ID                 string   `json:"id"`
	AccountID          string   `json:"account_id"`
	StatementID        string   `json:"statement_id,omitempty"`
	BatchID            string   `json:"batch_id"`
	PostedDate         string   `json:"posted_date"`
	RawDescription     string   `json:"raw_description"`
	DisplayDescription string   `json:"display_description"`
	Amount             string   `json:"amount"`
	RunningBalance     *string  `json:"running_balance,omitempty"`
	FlowTypeID         string   `json:"flow_type_id,omitempty"`
	MerchantGroupID    string   `json:"merchant_group_id,omitempty"`
	BucketID           string   `json:"bucket_id,omitempty"`
	OverriddenFields   []string `json:"overridden_fields"`
}

type cliAuditJSON struct {
	ID         string `json:"id"`
	EntityType string `json:"entity_type"`
	EntityID   string `json:"entity_id"`
	FieldName  string `json:"field_name"`
	OldValue   string `json:"old_value"`
	NewValue   string `json:"new_value"`
	Reason     string `json:"reason"`
	Source     string `json:"source"`
	CreatedAt  string `json:"created_at"`
}

func reportToCLIJSON(report *controller.VerificationReport) cliReportJSON {
	out := cliReportJSON{
		Errors:     make([]cliIssueJSON, 0, len(report.Errors)),
		Warnings:   make([]cliIssueJSON, 0, len(report.Warnings)),
		ToAdd:      len(report.ToAdd),
		Duplicates: len(report.Duplicates),
		Conflicts:  make([]cliConflictJSON, 0, len(report.Conflicts)),
	}

	for _, e := range report.Errors {
		out.Errors = append(
			out.Errors,
			cliIssueJSON{Code: e.Code, Field: e.Field, Message: e.Message},
		)
	}

	for _, w := range report.Warnings {
		out.Warnings = append(
			out.Warnings,
			cliIssueJSON{Code: w.Code, Field: w.Field, Message: w.Message},
		)
	}

	for _, c := range report.Conflicts {
		fields := c.OverriddenFields
		if fields == nil {
			fields = []string{}
		}

		out.Conflicts = append(out.Conflicts, cliConflictJSON{
			Kind:             c.Kind,
			EntityID:         c.EntityID,
			Fingerprint:      c.Fingerprint,
			OverriddenFields: fields,
			Message:          c.Message,
		})
	}

	return out
}

func batchToCLIJSON(b domain.ImportBatch) cliBatchJSON {
	return cliBatchJSON{
		ID:             b.ID,
		State:          string(b.State),
		SourceFormat:   b.SourceFormat,
		SchemaVersion:  b.SchemaVersion,
		ArtifactSHA256: b.ArtifactSHA256,
		CreatedAt:      b.CreatedAt,
		CommittedAt:    b.CommittedAt,
		RolledBackAt:   b.RolledBackAt,
	}
}

func transactionsToCLIJSON(txs []domain.Transaction) []cliTransactionJSON {
	out := make([]cliTransactionJSON, 0, len(txs))
	for _, tx := range txs {
		var runBal *string

		if tx.RunningBalance != nil {
			s := tx.RunningBalance.Format()
			runBal = &s
		}

		overrides := tx.OverriddenFields
		if overrides == nil {
			overrides = []string{}
		}

		out = append(out, cliTransactionJSON{
			ID:                 tx.ID,
			AccountID:          tx.AccountID,
			StatementID:        tx.StatementID,
			BatchID:            tx.BatchID,
			PostedDate:         tx.PostedDate.String(),
			RawDescription:     tx.RawDescription,
			DisplayDescription: tx.DisplayDescription,
			Amount:             tx.Amount.Format(),
			RunningBalance:     runBal,
			FlowTypeID:         tx.FlowTypeID,
			MerchantGroupID:    tx.MerchantGroupID,
			BucketID:           tx.BucketID,
			OverriddenFields:   overrides,
		})
	}

	return out
}

func auditToCLIJSON(ev domain.AuditEvent) cliAuditJSON {
	return cliAuditJSON{
		ID:         ev.ID,
		EntityType: ev.EntityType,
		EntityID:   ev.EntityID,
		FieldName:  ev.FieldName,
		OldValue:   ev.OldValue,
		NewValue:   ev.NewValue,
		Reason:     ev.Reason,
		Source:     string(ev.Source),
		CreatedAt:  ev.CreatedAt,
	}
}
