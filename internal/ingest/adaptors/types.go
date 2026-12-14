// Package adaptors defines the format-agnostic Decoder contract for ingestion
// adapters.
package adaptors

import "github.com/brian-nunez/private-ledger/internal/schema"

// Decoder translates raw import bytes into a canonical schema.ImportPayload.
type Decoder interface {
	Format() string
	Decode(raw []byte, originalFilename string) (*schema.ImportPayload, error)
}

// ProfiledDecoder retains the configuration required to decode a stored artifact.
type ProfiledDecoder interface {
	Decoder
	ProfileJSON() string
	WithProfileJSON(profile string) (Decoder, error)
}
