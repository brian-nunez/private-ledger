package httpapi

import (
	"bytes"
	"net/http"

	"github.com/brian-nunez/private-ledger/internal/controller"
)

func (s server) readExport(w http.ResponseWriter, r *http.Request) {
	var bundle bytes.Buffer

	err := s.controller.ExportVaultBundle(r.Context(), controller.ExportOptions{
		IncludeRawArtifacts: r.URL.Query().Get("include_raw") == "true",
		ExportedAt:          "",
	}, &bundle)
	if err != nil {
		writeResult(w, http.StatusOK, nil, err)

		return
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", "attachment; filename=private-ledger.json")

	if _, err = w.Write(bundle.Bytes()); err != nil {
		return
	}
}
