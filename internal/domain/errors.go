// Package domain holds the types and errors shared by all layers.
package domain

import "errors"

// Errors that callers can act on. Wrap them to add a message for the user.
var (
	ErrNotFound    = errors.New("not found")
	ErrInvalid     = errors.New("invalid")
	ErrConflict    = errors.New("conflict")
	ErrUnavailable = errors.New("temporarily unavailable")
)
