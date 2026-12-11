package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const apiBase = "/api/v1/"

func (s server) registerReads(mux *http.ServeMux) {
	c := s.controller
	mux.HandleFunc("GET "+apiBase+"vault/integrity", readOperation(c.VerifyVaultIntegrity))
	mux.HandleFunc("GET "+apiBase+"vault/replay", readOperation(c.ReplayVerify))
	mux.HandleFunc("GET "+apiBase+"accounts", readOperation(c.ListAccounts))
	mux.HandleFunc("GET "+apiBase+"accounts/{id}", readResource(c.GetAccount))
	mux.HandleFunc("GET "+apiBase+"transactions", s.readTransactions)
	mux.HandleFunc("GET "+apiBase+"transactions/{id}", readResource(c.GetTransaction))
	mux.HandleFunc("GET "+apiBase+"pay-stubs", s.readPayStubs)
	mux.HandleFunc("GET "+apiBase+"pay-stubs/{id}", readResource(c.GetPayStub))
	mux.HandleFunc("GET "+apiBase+"batches", readOperation(c.ListBatches))
	mux.HandleFunc("GET "+apiBase+"audit", s.readAudit)
	mux.HandleFunc("GET "+apiBase+"export", s.readExport)
	mux.HandleFunc("GET "+apiBase+"taxonomy/flow-types", readOperation(c.ListFlowTypes))
	mux.HandleFunc("GET "+apiBase+"taxonomy/buckets", readOperation(c.ListBuckets))
	mux.HandleFunc("GET "+apiBase+"taxonomy/merchant-groups", readOperation(c.ListMerchantGroups))
	mux.HandleFunc("GET "+apiBase+"rules", readOperation(c.ListCategorizationRules))

	mux.HandleFunc(
		"GET "+apiBase+"analytics/overview",
		readInteger(c.GetOverviewAnalytics, "months", 0),
	)
	mux.HandleFunc(
		"GET "+apiBase+"analytics/cashflow",
		readInteger(c.GetCashFlowAnalytics, "months", 0),
	)
	mux.HandleFunc(
		"GET "+apiBase+"analytics/income",
		readInteger(c.GetIncomeSummary, "year", time.Now().UTC().Year()),
	)
	mux.HandleFunc("GET "+apiBase+"analytics/projections", s.readProjections)
	mux.HandleFunc(
		"GET "+apiBase+"income/periods",
		readInteger(c.ListMonthlyIncomePeriods, "year", time.Now().UTC().Year()),
	)
}

func readOperation[T any](read func(context.Context) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := read(r.Context())
		writeResult(w, http.StatusOK, out, err)
	}
}

func readResource[T any](read func(context.Context, string) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := read(r.Context(), r.PathValue("id"))
		writeResult(w, http.StatusOK, out, err)
	}
}

func readInteger[T any](
	read func(context.Context, int) (T, error),
	key string,
	defaultValue int,
) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		value, err := queryInteger(r.URL.Query(), key, defaultValue)
		if err != nil {
			writeResult(w, http.StatusOK, nil, err)

			return
		}

		out, err := read(r.Context(), value)
		writeResult(w, http.StatusOK, out, err)
	}
}

func queryInteger(query url.Values, key string, fallback int) (int, error) {
	raw := query.Get(key)
	if raw == "" {
		return fallback, nil
	}

	value, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s: %w", key, domain.ErrInvalidDate)
	}

	return value, nil
}

func queryDate(query url.Values, key string) (domain.Date, error) {
	raw := query.Get(key)
	if raw == "" {
		return domain.Date{}, nil
	}

	date, err := domain.ParseDate(raw)
	if err != nil {
		return domain.Date{}, fmt.Errorf("invalid %s: %w", key, err)
	}

	return date, nil
}

func (s server) readTransactions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	from, err := queryDate(q, "from")
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	to, err := queryDate(q, "to")
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	out, err := s.controller.ListTransactionsFiltered(r.Context(), ledger.TransactionFilter{
		AccountID: q.Get("account"),
		BatchID:   q.Get("batch"),
		DateFrom:  from,
		DateTo:    to,
		FlowTypeID: q.Get(
			"flow_type",
		),
		BucketID:        q.Get("bucket"),
		MerchantGroupID: q.Get("merchant_group"),
		OnlyOverridden:  q.Get("overridden_only") == "true",
		Search:          q.Get("search"),
	})
	writeResult(w, http.StatusOK, out, err)
}

func (s server) readPayStubs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	year, err := queryInteger(q, "year", 0)
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	month, err := queryInteger(q, "month", 0)
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	out, err := s.controller.ListPayStubBreakdowns(r.Context(), ledger.PayStubFilter{
		Year:     year,
		Month:    month,
		BatchID:  q.Get("batch"),
		StubType: domain.StubType(q.Get("stub_type")),
		Status:   domain.StubStatus(q.Get("status")),
	})
	writeResult(w, http.StatusOK, out, err)
}

func (s server) readAudit(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	out, err := s.controller.ListAuditEvents(r.Context(), q.Get("entity_type"), q.Get("entity_id"))
	writeResult(w, http.StatusOK, out, err)
}

func (s server) readProjections(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := time.Now().UTC()

	year, err := queryInteger(q, "year", now.Year())
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	month, err := queryInteger(q, "month", int(now.Month()))
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	years, err := queryInteger(q, "years", 1)
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	out, err := s.controller.ComputeProjections(r.Context(), year, month, years)
	writeResult(w, http.StatusOK, out, err)
}
