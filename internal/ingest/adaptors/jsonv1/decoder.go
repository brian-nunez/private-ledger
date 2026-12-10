// Package jsonv1 implements the strict v1 JSON import envelope adapter.
package jsonv1

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/brian-nunez/private-ledger/internal/domain"
	"github.com/brian-nunez/private-ledger/internal/ingest/adaptors"
	"github.com/brian-nunez/private-ledger/internal/schema"
)

// DecoderBuilder constructs a configured jsonv1 Decoder using the Builder pattern.
type DecoderBuilder struct {
	strict    bool
	upcasters *schema.UpcasterRegistry
}

// Decoder decodes versioned JSON import envelopes into canonical schema.ImportPayload values.
type Decoder struct {
	strict    bool
	upcasters *schema.UpcasterRegistry
}

// FormatName identifies the v1 JSON source format in raw_artifacts and import_batches.
const FormatName = "json_v1"

// ErrInvalidJSON indicates malformed JSON syntax or unexpected trailing data.
var (
	ErrInvalidJSON = errors.New("invalid json payload")

	_ adaptors.Decoder = (*Decoder)(nil)
)

// NewDecoderBuilder returns a DecoderBuilder with strict mode enabled and a
// default UpcasterRegistry.
func NewDecoderBuilder() *DecoderBuilder {
	return &DecoderBuilder{
		strict:    true,
		upcasters: schema.NewUpcasterRegistry(),
	}
}

// WithStrict configures whether unknown JSON fields are rejected.
func (b *DecoderBuilder) WithStrict(strict bool) *DecoderBuilder {
	b.strict = strict

	return b
}

// WithUpcasters sets the UpcasterRegistry used when schema_version is older
// than the current canonical version.
func (b *DecoderBuilder) WithUpcasters(reg *schema.UpcasterRegistry) *DecoderBuilder {
	b.upcasters = reg

	return b
}

// Build validates the builder settings and returns a ready Decoder.
func (b *DecoderBuilder) Build() (*Decoder, error) {
	reg := b.upcasters
	if reg == nil {
		reg = schema.NewUpcasterRegistry()
	}

	return &Decoder{
		strict:    b.strict,
		upcasters: reg,
	}, nil
}

// Format returns the adapter's source format identifier.
func (d *Decoder) Format() string {
	return FormatName
}

// Decode parses, optionally upcasts, and validates a JSON import envelope.
func (d *Decoder) Decode(raw []byte, originalFilename string) (*schema.ImportPayload, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, fmt.Errorf("empty input: %w", ErrInvalidJSON)
	}

	sha := domain.SHA256Hex(raw)

	normalized, originalVer, schemaVer, err := d.prepareEnvelopeBytes(raw)
	if err != nil {
		return nil, err
	}

	var env envelopeDTO
	if err = decodeJSON(normalized, &env, d.strict); err != nil {
		return nil, err
	}

	return d.buildImportPayload(&env, originalVer, schemaVer, sha, originalFilename)
}

func (d *Decoder) prepareEnvelopeBytes(raw []byte) ([]byte, int, int, error) {
	var rawMap map[string]any
	if err := decodeRawMap(raw, &rawMap); err != nil {
		return nil, 0, 0, err
	}

	version, err := extractSchemaVersion(rawMap)
	if err != nil {
		return nil, 0, 0, err
	}

	targetVer := d.upcasters.CurrentVersion()
	if version < 1 || version > targetVer {
		return nil, 0, 0, fmt.Errorf(
			"schema_version %d unsupported (current %d): %w",
			version,
			targetVer,
			domain.ErrUnsupportedSchemaVersion,
		)
	}

	if version == targetVer {
		return raw, version, version, nil
	}

	upcasted, err := d.upcasters.UpcastToCurrent(version, rawMap)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("upcast envelope: %w", err)
	}

	reencoded, err := json.Marshal(upcasted)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("marshal upcasted envelope: %w", err)
	}

	return reencoded, version, targetVer, nil
}

func (d *Decoder) buildImportPayload(
	env *envelopeDTO,
	originalVer int,
	schemaVer int,
	sha string,
	originalFilename string,
) (*schema.ImportPayload, error) {
	if strings.TrimSpace(env.Source) == "" {
		return nil, fmt.Errorf("envelope source: %w", domain.ErrEmptyField)
	}

	if env.ExportedAt != "" {
		if _, err := time.Parse(time.RFC3339, env.ExportedAt); err != nil {
			return nil, fmt.Errorf("invalid exported_at timestamp: %w", ErrInvalidJSON)
		}
	}

	if len(bytes.TrimSpace(env.Payload)) == 0 {
		return nil, fmt.Errorf("envelope payload: %w", domain.ErrEmptyField)
	}

	payloadType := domain.PayloadType(env.PayloadType)
	if !payloadType.Valid() {
		return nil, fmt.Errorf("payload_type %q: %w", env.PayloadType, domain.ErrInvalidPayloadType)
	}

	out := &schema.ImportPayload{
		SchemaVersion:    schemaVer,
		OriginalVersion:  originalVer,
		PayloadType:      payloadType,
		Source:           env.Source,
		SourceFormat:     FormatName,
		ExportedAt:       env.ExportedAt,
		ArtifactSHA256:   sha,
		OriginalFilename: originalFilename,
		Metadata:         env.Metadata,
		Statement:        nil,
		PayStubs:         nil,
		AccountSnapshot:  nil,
	}

	if err := d.decodeTypedBody(payloadType, env.Payload, out); err != nil {
		return nil, err
	}

	return out, nil
}

func (d *Decoder) decodeTypedBody(
	payloadType domain.PayloadType,
	body []byte,
	out *schema.ImportPayload,
) error {
	switch payloadType {
	case domain.PayloadTypeStatement:
		stmt, err := decodeStatement(body, d.strict)
		if err != nil {
			return err
		}

		out.Statement = stmt

		return nil
	case domain.PayloadTypePayStubs:
		stubs, err := decodePayStubs(body, d.strict)
		if err != nil {
			return err
		}

		out.PayStubs = stubs

		return nil
	case domain.PayloadTypeAccountSnapshot:
		snap, err := decodeAccountSnapshot(body, d.strict)
		if err != nil {
			return err
		}

		out.AccountSnapshot = snap

		return nil
	default:
		return fmt.Errorf("payload_type %q: %w", payloadType, domain.ErrInvalidPayloadType)
	}
}

func decodeRawMap(raw []byte, dst *map[string]any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()

	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("decode envelope object: %w", ErrInvalidJSON)
	}

	if err := ensureNoTrailingData(dec); err != nil {
		return err
	}

	if *dst == nil {
		return fmt.Errorf("null json object: %w", ErrInvalidJSON)
	}

	return nil
}

func decodeJSON(raw []byte, dst any, strict bool) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if strict {
		dec.DisallowUnknownFields()
	}

	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidJSON, err)
	}

	return ensureNoTrailingData(dec)
}

func ensureNoTrailingData(dec *json.Decoder) error {
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("unexpected trailing json data: %w", ErrInvalidJSON)
	}

	return nil
}

func extractSchemaVersion(rawMap map[string]any) (int, error) {
	val, exists := rawMap["schema_version"]
	if !exists {
		return 0, fmt.Errorf("missing schema_version: %w", domain.ErrUnsupportedSchemaVersion)
	}

	num, ok := val.(json.Number)
	if !ok {
		return 0, fmt.Errorf(
			"schema_version must be an integer: %w",
			domain.ErrUnsupportedSchemaVersion,
		)
	}

	version, err := strconv.Atoi(num.String())
	if err != nil {
		return 0, fmt.Errorf(
			"schema_version %q invalid: %w",
			num.String(),
			domain.ErrUnsupportedSchemaVersion,
		)
	}

	return version, nil
}
