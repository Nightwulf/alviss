package model

import (
	"bytes"
	"encoding/json"
)

// Tracked holds the saved and the working state of the values of an element.
// The working state is edited; saving makes it the saved state. The zero
// value holds two zero values.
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

// Update applies change to both the saved and the working state, for changes
// that are saved at once, such as removing the values of a deleted variable.
func (tracked *Tracked[T]) Update(change func(values *T)) {
	change(&tracked.saved)
	change(&tracked.working)
}

// Modified reports whether the working state differs from the saved state.
// Absent and empty lists count as equal.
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

// canonical encodes values in a form in which equal values are byte-equal.
// All value types are plain data whose JSON encoding cannot fail.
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
