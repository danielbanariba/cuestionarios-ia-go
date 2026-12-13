package domain

import (
	"errors"
	"fmt"
	"sort"
	"strings"
)

var (
	// ErrNotFound is returned when an entity does not exist.
	ErrNotFound = errors.New("not found")
	// ErrConflict is returned when the current state of an entity forbids the operation.
	ErrConflict = errors.New("conflict")
	// ErrQuizNotReady is returned when an attempt targets a quiz that is pending or failed.
	ErrQuizNotReady = fmt.Errorf("%w: quiz is not ready", ErrConflict)
)

// ValidationError carries one Spanish message per invalid field.
type ValidationError struct {
	Fields map[string]string
}

// Error implements error with a stable, sorted, English-prefixed rendering for logs.
func (e *ValidationError) Error() string {
	keys := make([]string, 0, len(e.Fields))
	for k := range e.Fields {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+": "+e.Fields[k])
	}
	return "validation failed: " + strings.Join(parts, "; ")
}

// fieldErrors accumulates field messages; the first message per field wins.
type fieldErrors map[string]string

func (f fieldErrors) add(field, msg string) {
	if _, ok := f[field]; !ok {
		f[field] = msg
	}
}

func (f fieldErrors) err() error {
	if len(f) == 0 {
		return nil
	}
	return &ValidationError{Fields: map[string]string(f)}
}
