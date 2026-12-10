// Package domain defines pure financial value types, entities, enums,
// deterministic identifiers, and sentinel errors for PrivateLedger.
package domain

import "errors"

var (
	// ErrInvalidMoney indicates a malformed or out-of-range monetary string.
	ErrInvalidMoney = errors.New("invalid money value")
	// ErrInvalidDate indicates a malformed or non-existent calendar date.
	ErrInvalidDate = errors.New("invalid calendar date")
	// ErrInvalidRate indicates a malformed or out-of-range percentage rate.
	ErrInvalidRate = errors.New("invalid rate value")
	// ErrInvalidEnum indicates an unrecognized domain enum value.
	ErrInvalidEnum = errors.New("invalid enum value")
	// ErrInvalidPayloadType indicates an unsupported import payload type.
	ErrInvalidPayloadType = errors.New("invalid payload type")
	// ErrInvalidState indicates an unrecognized lifecycle state.
	ErrInvalidState = errors.New("invalid state")
	// ErrInvalidTransition indicates an illegal lifecycle state transition.
	ErrInvalidTransition = errors.New("invalid state transition")
	// ErrUnsupportedSchemaVersion indicates an unknown or unsupported schema version.
	ErrUnsupportedSchemaVersion = errors.New("unsupported schema version")
	// ErrDuplicateArtifact indicates an import artifact has already been committed.
	ErrDuplicateArtifact = errors.New("duplicate artifact")
	// ErrVerificationFailed indicates one or more blocking verification errors occurred.
	ErrVerificationFailed = errors.New("verification failed")
	// ErrNotFound indicates a requested entity does not exist.
	ErrNotFound = errors.New("entity not found")
	// ErrConflict indicates a conflicting state or duplicate record.
	ErrConflict = errors.New("conflict")
	// ErrManualOverrideConflict indicates an incoming change conflicts with a manual edit.
	ErrManualOverrideConflict = errors.New("manual override conflict")
	// ErrEmptyField indicates a required field is empty.
	ErrEmptyField = errors.New("required field is empty")
)
