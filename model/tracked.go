package model

import (
	"bytes"
	"encoding/json"
)

// Tracked holds the saved and the working state of the values of an element.
type Tracked[T any] struct {
	saved   T
	working T
}

// NewTracked returns values as both saved and working state.
func NewTracked[T any](values T) Tracked[T] {
	return Tracked[T]{saved: clone(values), working: clone(values)}
}

// Saved returns a copy of the saved state.
func (tracked *Tracked[T]) Saved() T {
	return clone(tracked.saved)
}

// Working returns a copy of the working state.
func (tracked *Tracked[T]) Working() T {
	return clone(tracked.working)
}

// SetWorking replaces the working state with a copy of values.
func (tracked *Tracked[T]) SetWorking(values T) {
	tracked.working = clone(values)
}

// Update applies change to both states, for changes saved at once.
func (tracked *Tracked[T]) Update(change func(values *T)) {
	change(&tracked.saved)
	change(&tracked.working)
}

// Modified reports whether the working state differs from the saved state.
func (tracked *Tracked[T]) Modified() bool {
	return !bytes.Equal(canonical(tracked.saved), canonical(tracked.working))
}

// Commit makes the working state the saved state.
func (tracked *Tracked[T]) Commit() {
	tracked.saved = clone(tracked.working)
}

// Revert discards the working state.
func (tracked *Tracked[T]) Revert() {
	tracked.working = clone(tracked.saved)
}

// canonical encodes values so that equal values are byte-equal.
func canonical(values any) []byte {
	encoded, err := json.Marshal(values)
	if err != nil {
		panic("model: values are not plain data: " + err.Error())
	}
	return encoded
}

// clone returns a deep copy of values.
func clone[T any](values T) T {
	var copied T
	if err := json.Unmarshal(canonical(values), &copied); err != nil {
		panic("model: values are not plain data: " + err.Error())
	}
	return copied
}
