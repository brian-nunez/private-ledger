package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	"github.com/brian-nunez/private-ledger/internal/controller"
	"github.com/brian-nunez/private-ledger/internal/domain"
)

type importRequest struct {
	Filename string          `json:"filename"`
	Format   string          `json:"format"`
	Contents string          `json:"contents"`
	Profile  json.RawMessage `json:"profile"`
}

func (s server) importHandler(operation string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var input importRequest
		if !readJSON(w, r, importBodyLimit, &input) {
			return
		}

		if strings.TrimSpace(input.Contents) == "" || strings.TrimSpace(input.Filename) == "" {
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

		s.runImport(w, r, ctrl, operation, input)
	}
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
) {
	ctx := r.Context()
	raw, name := []byte(input.Contents), filepath.Base(input.Filename)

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
