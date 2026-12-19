// Package store loads and saves workspace files (SPECS Appendix A).
package store

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidFormat reports an invalid workspace file as *FormatError
	// (WS-021).
	ErrInvalidFormat = errors.New("invalid workspace file")
	// ErrUnsupportedVersion reports an unreadable schema version.
	ErrUnsupportedVersion = errors.New("unsupported schema version")
)

// FormatError describes the first error found in a workspace file.
type FormatError struct {
	// Line and Column locate the error from 1; Column counts characters.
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
