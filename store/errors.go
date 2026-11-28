// Package store loads and saves workspace files: deterministic serialization
// according to SPECS Appendix A, validation, atomic writes, locking and
// detection of external changes.
package store

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidFormat reports a workspace file that does not conform to SPECS
	// Appendix A (WS-021). The error is a *FormatError.
	ErrInvalidFormat = errors.New("invalid workspace file")
	// ErrUnsupportedVersion reports a workspace file with a schema version
	// this client cannot read.
	ErrUnsupportedVersion = errors.New("unsupported schema version")
)

// FormatError describes the first error found in a workspace file.
type FormatError struct {
	// Line and Column locate the error, both starting at 1. Column counts
	// characters.
	Line   int
	Column int
	// Path locates the element in the document as a JSONPath, if known.
	Path  string
	Cause string
	// kind is wrapped by Unwrap.
	kind error
}

// Error implements error.
func (err *FormatError) Error() string {
	if err.Path == "" {
		return fmt.Sprintf("line %d, column %d: %s", err.Line, err.Column, err.Cause)
	}
	return fmt.Sprintf("line %d, column %d (%s): %s", err.Line, err.Column, err.Path, err.Cause)
}

// Unwrap returns ErrInvalidFormat or ErrUnsupportedVersion.
func (err *FormatError) Unwrap() error {
	return err.kind
}

func newFormatError(data []byte, offset int, path, cause string) *FormatError {
	line, column := 1, 1
	for _, char := range string(data[:min(offset, len(data))]) {
		if char == '\n' {
			line, column = line+1, 1
		} else {
			column++
		}
	}
	return &FormatError{Line: line, Column: column, Path: path, Cause: cause, kind: ErrInvalidFormat}
}
