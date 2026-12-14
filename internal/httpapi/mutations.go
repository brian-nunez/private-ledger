package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

type editRequest struct {
	Field  string `json:"field"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

type reasonRequest struct {
	Reason string `json:"reason"`
}

type rollbackRequest struct {
	Force bool `json:"force"`
}

type archiveRequest struct {
	Archived bool   `json:"archived"`
	Reason   string `json:"reason"`
}

type saveRequest[T any] struct {
	Value  T      `json:"value"`
	Reason string `json:"reason"`
}

func (s server) registerMutations(mux *http.ServeMux) {
	c := s.controller
	mux.HandleFunc("POST "+apiBase+"import/diff", s.importHandler("diff"))
	mux.HandleFunc("POST "+apiBase+"import/stage", s.importHandler("stage"))
	mux.HandleFunc("POST "+apiBase+"import", s.importHandler("commit"))
	mux.HandleFunc("POST "+apiBase+"batches/{id}/commit", readResource(c.CommitBatch))
	mux.HandleFunc("POST "+apiBase+"batches/{id}/reject", mutate(http.StatusOK,
		func(ctx context.Context, id string, input reasonRequest) (domain.ImportBatch, error) {
			batch, _, err := c.RejectBatch(ctx, id, input.Reason)
			if err != nil {
				return domain.ImportBatch{}, fmt.Errorf("reject batch: %w", err)
			}

			return batch, nil
		}))
	mux.HandleFunc("POST "+apiBase+"batches/{id}/rollback", mutate(http.StatusOK,
		func(ctx context.Context, id string, input rollbackRequest) (domain.ImportBatch, error) {
			return c.Rollback(ctx, id, input.Force)
		}))
	mux.HandleFunc("PATCH "+apiBase+"transactions/{id}", editHandler(c.EditTransaction))
	mux.HandleFunc(
		"POST "+apiBase+"transactions/{id}/reset-override",
		resetHandler(c.ResetTransactionOverride),
	)
	mux.HandleFunc("PATCH "+apiBase+"accounts/{id}", editHandler(c.EditAccountField))
	mux.HandleFunc("PATCH "+apiBase+"pay-stubs/{id}", editHandler(c.EditPayStubField))
	mux.HandleFunc(
		"POST "+apiBase+"pay-stubs/{id}/reset-override",
		resetHandler(c.ResetPayStubOverride),
	)
	mux.HandleFunc("PUT "+apiBase+"accounts/{id}/archived", mutate(http.StatusOK,
		func(ctx context.Context, id string, input archiveRequest) (domain.AuditEvent, error) {
			return c.SetAccountArchived(ctx, id, input.Archived, input.Reason)
		}))
	mux.HandleFunc("POST "+apiBase+"accounts", saveEntity(http.StatusCreated, c.CreateAccount))

	s.registerDataEditor(mux)

	s.registerTaxonomyMutations(mux)
	s.registerIncomeMutations(mux)

	mux.HandleFunc("POST "+apiBase+"vault/backup", mutate(http.StatusCreated,
		func(ctx context.Context, _ string, input backupRequest) (controller.BackupResult, error) {
			return c.Backup(ctx, input.Destination)
		}))
}

type backupRequest struct {
	Destination string `json:"destination"`
}

func mutate[T, R any](status int, op func(context.Context, string, T) (R, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input *T
		if !readJSON(w, r, jsonBodyLimit, &input) {
			return
		}

		if input == nil {
			writeProblem(w, http.StatusBadRequest, "invalid_json", "expected a JSON object")

			return
		}

		out, err := op(r.Context(), r.PathValue("id"), *input)
		writeResult(w, status, out, err)
	}
}

func editHandler(
	edit func(context.Context, string, string, string, string) (domain.AuditEvent, error),
) http.HandlerFunc {
	return mutate(
		http.StatusOK,
		func(ctx context.Context, id string, input editRequest) (domain.AuditEvent, error) {
			return edit(ctx, id, input.Field, input.Value, input.Reason)
		},
	)
}

func resetHandler(
	reset func(context.Context, string, string, string) (domain.AuditEvent, error),
) http.HandlerFunc {
	return mutate(
		http.StatusOK,
		func(ctx context.Context, id string, input editRequest) (domain.AuditEvent, error) {
			return reset(ctx, id, input.Field, input.Reason)
		},
	)
}

func deleteHandler(
	deleteValue func(context.Context, string, string) (domain.AuditEvent, error),
) http.HandlerFunc {
	return mutate(
		http.StatusOK,
		func(ctx context.Context, id string, input reasonRequest) (domain.AuditEvent, error) {
			return deleteValue(ctx, id, input.Reason)
		},
	)
}

func saveEntity[T any](
	status int,
	save func(context.Context, T, string) (T, domain.AuditEvent, error),
) http.HandlerFunc {
	return mutate(status, func(ctx context.Context, _ string, input saveRequest[T]) (T, error) {
		out, _, err := save(ctx, input.Value, input.Reason)

		return out, err
	})
}

func saveWithAudit[T any](
	save func(context.Context, T, string) (domain.AuditEvent, error),
) http.HandlerFunc {
	return mutate(
		http.StatusOK,
		func(ctx context.Context, _ string, input saveRequest[T]) (domain.AuditEvent, error) {
			return save(ctx, input.Value, input.Reason)
		},
	)
}

func saveValue[T any](save func(context.Context, T) error) http.HandlerFunc {
	return mutate(
		http.StatusOK,
		func(ctx context.Context, _ string, input saveRequest[T]) (T, error) {
			return input.Value, save(ctx, input.Value)
		},
	)
}

func (s server) registerTaxonomyMutations(mux *http.ServeMux) {
	c := s.controller
	mux.HandleFunc("PUT "+apiBase+"taxonomy/flow-types", saveEntity(http.StatusOK, c.SaveFlowType))
	mux.HandleFunc("DELETE "+apiBase+"taxonomy/flow-types/{id}", deleteHandler(c.DeleteFlowType))
	mux.HandleFunc("PUT "+apiBase+"taxonomy/buckets", saveEntity(http.StatusOK, c.SaveBucket))
	mux.HandleFunc("DELETE "+apiBase+"taxonomy/buckets/{id}", deleteHandler(c.DeleteBucket))
	mux.HandleFunc("PUT "+apiBase+"taxonomy/merchant-groups", saveValue(c.SaveMerchantGroup))
	mux.HandleFunc(
		"DELETE "+apiBase+"taxonomy/merchant-groups/{id}",
		deleteHandler(c.DeleteMerchantGroup),
	)
	mux.HandleFunc("PUT "+apiBase+"rules", saveValue(c.SaveCategorizationRule))
	mux.HandleFunc("DELETE "+apiBase+"rules/{id}", deleteHandler(c.DeleteCategorizationRule))
	mux.HandleFunc("POST "+apiBase+"rules/apply", readOperation(c.ApplyRules))
}

type monthEditRequest struct {
	Year   int    `json:"year"`
	Month  int    `json:"month"`
	Field  string `json:"field"`
	Value  string `json:"value"`
	Reason string `json:"reason"`
}

func (s server) registerIncomeMutations(mux *http.ServeMux) {
	c := s.controller
	mux.HandleFunc("PUT "+apiBase+"income/baselines", saveWithAudit(c.UpsertIncomeBaseline))
	mux.HandleFunc("PUT "+apiBase+"income/contribution-caps", saveWithAudit(c.SaveContributionCap))
	mux.HandleFunc("PATCH "+apiBase+"income/periods", mutate(http.StatusOK,
		func(ctx context.Context, _ string, input monthEditRequest) (domain.AuditEvent, error) {
			return c.EditMonthlyIncomeField(
				ctx,
				input.Year,
				input.Month,
				input.Field,
				input.Value,
				input.Reason,
			)
		}))
	mux.HandleFunc("PUT "+apiBase+"income/periods/status", mutate(http.StatusOK,
		func(ctx context.Context, _ string, input monthEditRequest) (domain.AuditEvent, error) {
			return c.SetMonthlyIncomeStatus(
				ctx,
				input.Year,
				input.Month,
				domain.IncomePeriodStatus(input.Value),
				input.Reason,
			)
		}))
}
