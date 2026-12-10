package domain

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strconv"
	"strings"
)

const (
	idByteLen = 16
	keySep    = "\x00"
)

// SHA256Hex returns the lowercase hexadecimal SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)

	return hex.EncodeToString(sum[:])
}

// NewID generates a cryptographically random 128-bit lowercase hexadecimal ID.
func NewID() (string, error) {
	return newIDFromReader(rand.Reader)
}

func newIDFromReader(r io.Reader) (string, error) {
	buf := make([]byte, idByteLen)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", fmt.Errorf("generate random id: %w", err)
	}

	return hex.EncodeToString(buf), nil
}

// NormalizeText trims surrounding whitespace, collapses internal whitespace
// runs to a single ASCII space, and lowercases the result.
func NormalizeText(raw string) string {
	fields := strings.Fields(raw)

	return strings.ToLower(strings.Join(fields, " "))
}

// AccountKey computes a deterministic canonical lookup key for an account from
// its institution, name, and optional last-4 mask.
func AccountKey(institution, name, maskLast4 string) string {
	parts := []string{
		NormalizeText(institution),
		NormalizeText(name),
		strings.TrimSpace(maskLast4),
	}

	return strings.Join(parts, "|")
}

// TransactionFingerprint computes a deterministic SHA-256 deduplication
// fingerprint for a transaction record.
func TransactionFingerprint(
	accountID string,
	postedDate Date,
	amount Money,
	description string,
	occurrenceIndex int,
) string {
	payload := strings.Join([]string{
		accountID,
		postedDate.String(),
		strconv.FormatInt(int64(amount), moneyBase),
		NormalizeText(description),
		strconv.Itoa(occurrenceIndex),
	}, keySep)

	return SHA256Hex([]byte(payload))
}

// PayStubFingerprint computes a deterministic SHA-256 deduplication
// fingerprint for a pay stub record, preferring externalID when non-empty.
func PayStubFingerprint(
	payDate Date,
	source string,
	stubType StubType,
	gross Money,
	net Money,
	externalID string,
) string {
	trimmedExt := strings.TrimSpace(externalID)
	if trimmedExt != "" {
		return SHA256Hex([]byte("ext" + keySep + trimmedExt))
	}

	payload := strings.Join([]string{
		"rec",
		payDate.String(),
		NormalizeText(source),
		string(stubType),
		strconv.FormatInt(int64(gross), moneyBase),
		strconv.FormatInt(int64(net), moneyBase),
	}, keySep)

	return SHA256Hex([]byte(payload))
}
