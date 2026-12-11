package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"reflect"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ledger"
)

const (
	jsonBodyLimit   = 1 << 20
	importBodyLimit = 16 << 20
)

type moneyValue struct {
	Cents   int64  `json:"cents"`
	Decimal string `json:"decimal"`
}

type rateValue struct {
	MicroPct int64  `json:"micro_pct"`
	Decimal  string `json:"decimal"`
}

func responseValue(value any) any {
	switch v := value.(type) {
	case domain.Money:
		return moneyValue{Cents: int64(v), Decimal: v.Format()}
	case domain.MicroPct:
		return rateValue{MicroPct: int64(v), Decimal: v.Format()}
	case domain.Date:
		return v.String()
	}

	v := reflect.ValueOf(value)

	switch {
	case v.Kind() == reflect.Pointer:
		if v.IsNil() {
			return nil
		}

		return responseValue(v.Elem().Interface())
	case v.Kind() == reflect.Slice:
		items := make([]any, 0, v.Len())
		for i := range v.Len() {
			items = append(items, responseValue(v.Index(i).Interface()))
		}

		return items
	case v.Kind() == reflect.Struct:
		return responseFields(v)
	default:
		return value
	}
}

func responseFields(value reflect.Value) map[string]any {
	fields := make(map[string]any, value.NumField())

	for i := range value.NumField() {
		field := value.Type().Field(i)
		if !field.IsExported() {
			continue
		}

		converted := responseValue(value.Field(i).Interface())
		if embedded, ok := converted.(map[string]any); ok && field.Anonymous {
			maps.Copy(fields, embedded)

			continue
		}

		fields[field.Name] = converted
	}

	return fields
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)

	if err := json.NewEncoder(w).Encode(value); err != nil {
		return
	}
}

func writeData(w http.ResponseWriter, status int, data any) {
	writeJSON(w, status, map[string]any{"ok": true, "data": responseValue(data)})
}

func writeProblem(w http.ResponseWriter, status int, code, message string) {
	writeJSON(
		w,
		status,
		map[string]any{"ok": false, "error": map[string]string{"code": code, "message": message}},
	)
}

func writeResult(w http.ResponseWriter, status int, result any, err error) {
	if err == nil {
		writeData(w, status, result)

		return
	}

	switch {
	case errors.Is(err, domain.ErrNotFound):
		writeProblem(w, http.StatusNotFound, "not_found", err.Error())
	case errors.Is(err, domain.ErrManualOverrideConflict):
		writeProblem(w, http.StatusConflict, "manual_override_conflict", err.Error())
	case errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrDuplicateArtifact),
		errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrInvalidState):
		writeProblem(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, domain.ErrVerificationFailed):
		writeProblem(w, http.StatusUnprocessableEntity, "verification_failed", err.Error())
	case errors.Is(err, domain.ErrInvalidMoney), errors.Is(err, domain.ErrInvalidRate),
		errors.Is(err, domain.ErrInvalidDate), errors.Is(err, domain.ErrInvalidEnum),
		errors.Is(err, domain.ErrEmptyField), errors.Is(err, domain.ErrInvalidPayloadType),
		errors.Is(err, domain.ErrUnsupportedSchemaVersion), errors.Is(err, ledger.ErrInvalidField):
		writeProblem(w, http.StatusBadRequest, "invalid_input", err.Error())
	default:
		writeProblem(w, http.StatusInternalServerError, "internal_error", "vault operation failed")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, limit int64, destination any) bool {
	reader := http.MaxBytesReader(w, r.Body, limit)
	defer func() { _ = reader.Close() }()

	decoder := json.NewDecoder(reader)
	decoder.DisallowUnknownFields()

	if err := decoder.Decode(destination); err != nil {
		writeDecodeProblem(w, err)

		return false
	}

	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		writeDecodeProblem(w, err)

		return false
	}

	return true
}

func writeDecodeProblem(w http.ResponseWriter, err error) {
	if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
		writeProblem(
			w,
			http.StatusRequestEntityTooLarge,
			"request_too_large",
			"request body exceeds the size limit",
		)

		return
	}

	writeProblem(
		w,
		http.StatusBadRequest,
		"invalid_json",
		"expected one JSON object matching the request schema",
	)
}
