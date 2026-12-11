package httpapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

type importRequest struct {
	Filename       string          `json:"filename"`
	Format         string          `json:"format"`
	Contents       string          `json:"contents"`
	ContentsBase64 string          `json:"contents_base64"`
	Profile        json.RawMessage `json:"profile"`
}

func (s server) importHandler(operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input importRequest
		if !readJSON(w, r, importBodyLimit, &input) {
			return
		}

		raw, valid := importBytes(w, input)
		if !valid {
			writeProblem(
				w,
				http.StatusBadRequest,
				"invalid_import",
				"filename and contents are required",
			)

			return
		}

		if input.Format == "" {
			input.Format = controller.FormatJSONV1
		}

		ctrl, closeController, err := s.importController(r, input)
		if err != nil {
			writeResult(w, http.StatusOK, nil, err)

			return
		}

		defer closeController()

		s.runImport(w, r, ctrl, operation, input, raw)
	}
}

func importBytes(w http.ResponseWriter, input importRequest) ([]byte, bool) {
	if strings.TrimSpace(input.Filename) == "" ||
		(input.Contents == "") == (input.ContentsBase64 == "") {
		writeProblem(
			w,
			http.StatusBadRequest,
			"invalid_import",
			"filename and exactly one contents representation are required",
		)

		return nil, false
	}

	if input.ContentsBase64 == "" {
		return []byte(input.Contents), true
	}

	raw, err := base64.StdEncoding.DecodeString(input.ContentsBase64)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid_import", "contents_base64 is invalid")

		return nil, false
	}

	return raw, true
}

func (s server) importController(
	r *http.Request,
	input importRequest,
) (*controller.Controller, func(), error) {
	if input.Format == controller.FormatJSONV1 {
		return s.controller, func() {}, nil
	}

	if input.Format != controller.FormatCSV || s.openCSV == nil || len(input.Profile) == 0 {
		return nil, nil, fmt.Errorf(
			"unsupported input format or missing CSV profile: %w",
			domain.ErrInvalidPayloadType,
		)
	}

	ctrl, err := s.openCSV(r.Context(), input.Profile)
	if err != nil {
		return nil, nil, fmt.Errorf("configure import: %w: %w", domain.ErrInvalidPayloadType, err)
	}

	return ctrl, func() { _ = ctrl.Close() }, nil
}

func (s server) runImport(
	w http.ResponseWriter,
	r *http.Request,
	ctrl *controller.Controller,
	operation string,
	input importRequest,
	raw []byte,
) {
	ctx := r.Context()
	name := filepath.Base(input.Filename)

	switch operation {
	case "diff":
		out, err := ctrl.Diff(ctx, input.Format, raw, name)
		writeResult(w, http.StatusOK, out, err)
	case "stage":
		out, err := ctrl.Stage(ctx, input.Format, raw, name)
		writeResult(w, http.StatusCreated, out, err)
	default:
		out, err := ctrl.ImportFormat(ctx, input.Format, raw, name)
		writeResult(w, http.StatusCreated, out, err)
	}
}
