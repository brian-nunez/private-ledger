package httpapi

import (
	"context"
	"fmt"
	"net/http"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

type editorRateRequest struct {
	Year         int    `json:"year"`
	Month        int    `json:"month"`
	Rate         string `json:"rate"`
	Contribution string `json:"contribution"`
	FillForward  bool   `json:"fill_forward"`
	Reason       string `json:"reason"`
}

type editorPayRequest struct {
	Gross  string `json:"gross"`
	PreTax string `json:"pre_tax"`
	Fed    string `json:"federal"`
	State  string `json:"state"`
	SS     string `json:"social_security"`
	Med    string `json:"medicare"`
	Net    string `json:"net"`
	Reason string `json:"reason"`
}

type yearRequest struct {
	Year   int    `json:"year"`
	Reason string `json:"reason"`
}

func (s server) registerDataEditor(mux *http.ServeMux) {
	c := s.controller
	mux.HandleFunc("POST "+apiBase+"imports/diff", s.importHandler("diff"))
	mux.HandleFunc("POST "+apiBase+"imports/stage", s.importHandler("stage"))
	mux.HandleFunc("POST "+apiBase+"imports/{id}/commit", readResource(c.CommitBatch))
	mux.HandleFunc("POST "+apiBase+"imports/{id}/rollback", mutate(http.StatusOK,
		func(ctx context.Context, id string, input rollbackRequest) (domain.ImportBatch, error) {
			return c.Rollback(ctx, id, input.Force)
		}))
	mux.HandleFunc(
		"DELETE "+apiBase+"transactions/{id}/overrides/{field}",
		resetField(c.ResetTransactionOverride),
	)
	mux.HandleFunc(
		"DELETE "+apiBase+"pay-stubs/{id}/overrides/{field}",
		resetField(c.ResetPayStubOverride),
	)
	mux.HandleFunc(
		"PATCH "+apiBase+"pay-stubs/{id}/amounts",
		mutate(http.StatusOK, s.editPayAmounts),
	)
	mux.HandleFunc("PUT "+apiBase+"accounts/{id}/rates", mutate(http.StatusOK, s.editRates))
	mux.HandleFunc(
		"PUT "+apiBase+"income/baselines/decimal",
		mutate(http.StatusOK, s.saveDecimalBaseline),
	)
	mux.HandleFunc("POST "+apiBase+"income/baselines/apply", mutate(http.StatusOK,
		func(ctx context.Context, _ string, input yearRequest) ([]domain.AuditEvent, error) {
			return c.ApplyBaselineToProjectedMonths(ctx, input.Year, input.Reason)
		}))
}

func resetField(
	reset func(context.Context, string, string, string) (domain.AuditEvent, error),
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := reset(
			r.Context(),
			r.PathValue("id"),
			r.PathValue("field"),
			r.URL.Query().Get("reason"),
		)
		writeResult(w, http.StatusOK, out, err)
	}
}

func (s server) editRates(
	ctx context.Context,
	id string,
	input editorRateRequest,
) ([]domain.AuditEvent, error) {
	rate, err := domain.ParseMicroPct(input.Rate)
	if err != nil {
		return nil, fmt.Errorf("rate: %w", err)
	}

	contribution, err := domain.ParseMoney(input.Contribution)
	if err != nil {
		return nil, fmt.Errorf("contribution: %w", err)
	}

	if input.FillForward {
		events, fillErr := s.controller.FillForwardAccountRate(
			ctx,
			id,
			input.Year,
			input.Month,
			rate,
			contribution,
			input.Reason,
		)
		if fillErr != nil {
			return nil, fmt.Errorf("fill forward rate: %w", fillErr)
		}

		return events, nil
	}

	ev, err := s.controller.UpsertAccountRateSchedule(ctx, domain.AccountRateSchedule{
		AccountID:      id,
		Year:           input.Year,
		Month:          input.Month,
		Rate:           rate,
		MonthlyContrib: contribution,
	}, input.Reason)
	if err != nil {
		return nil, fmt.Errorf("save rate: %w", err)
	}

	return []domain.AuditEvent{ev}, nil
}

func (s server) editPayAmounts(
	ctx context.Context,
	id string,
	input editorPayRequest,
) ([]domain.AuditEvent, error) {
	var amounts ledger.PayStubAmounts

	for _, field := range []struct {
		name string
		raw  string
		dest *domain.Money
	}{
		{"gross", input.Gross, &amounts.Gross},
		{"pre_tax", input.PreTax, &amounts.PreTax},
		{"federal", input.Fed, &amounts.Fed},
		{"state", input.State, &amounts.State},
		{"social_security", input.SS, &amounts.SS},
		{"medicare", input.Med, &amounts.Med},
		{"net", input.Net, &amounts.Net},
	} {
		amount, err := domain.ParseMoney(field.raw)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", field.name, err)
		}

		*field.dest = amount
	}

	events, err := s.controller.EditPayStubAmounts(ctx, id, amounts, input.Reason)
	if err != nil {
		return nil, fmt.Errorf("save pay stub amounts: %w", err)
	}

	return events, nil
}
