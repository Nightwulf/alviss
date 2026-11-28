// Package secret stores secret values outside the workspace file: the secret
// store interface, the addressing of SPECS Appendix C.1 and the backends.
package secret

import (
	"context"
	"errors"
	"strings"
	"sync"

	"nightwulf.org/alviss/model"
)

var (
	// ErrUnavailable reports that no secret store is available (SEC-006).
	ErrUnavailable = errors.New("no secret store is available")
	// ErrCancelled reports that the user cancelled unlocking the store.
	ErrCancelled = errors.New("unlocking the secret store was cancelled")
)

// Address identifies a secret value (SPECS Appendix C.1).
type Address struct {
	Workspace   model.ULID
	API         model.ULID
	Environment model.ULID
	Secret      model.ULID
}

// Label names the elements of an address for the user. It is informational
// only (SPECS Appendix C.2).
type Label struct {
	Workspace   string
	API         string
	Environment string
	Secret      string
}

// Store keeps secret values. Its methods may block, for example on a prompt
// for unlocking, and must not be called on the UI thread.
type Store interface {
	// Get returns the value at address and reports false if there is none.
	Get(ctx context.Context, address Address) (string, bool, error)
	// Set stores value at address.
	Set(ctx context.Context, address Address, label Label, value string) error
	// Delete removes the value at address. A missing value is no error.
	Delete(ctx context.Context, address Address) error
}

// Memory is a store that keeps values in memory. It is used in tests. It is
// safe for concurrent use.
type Memory struct {
	mutex  sync.Mutex
	values map[Address]string
}

// NewMemory returns an empty memory store.
func NewMemory() *Memory {
	return &Memory{values: map[Address]string{}}
}

// String returns the textual form of the address: the four identifiers
// joined by "/".
func (address Address) String() string {
	return strings.Join([]string{string(address.Workspace), string(address.API), string(address.Environment), string(address.Secret)}, "/")
}

// String returns the item label of SPECS Appendix C.2.
func (label Label) String() string {
	return "Alviss: " + strings.Join([]string{label.Workspace, label.API, label.Environment, label.Secret}, "/")
}

// Get implements Store.
func (memory *Memory) Get(_ context.Context, address Address) (string, bool, error) {
	memory.mutex.Lock()
	defer memory.mutex.Unlock()
	value, ok := memory.values[address]
	return value, ok, nil
}

// Set implements Store.
func (memory *Memory) Set(_ context.Context, address Address, _ Label, value string) error {
	memory.mutex.Lock()
	defer memory.mutex.Unlock()
	memory.values[address] = value
	return nil
}

// Delete implements Store.
func (memory *Memory) Delete(_ context.Context, address Address) error {
	memory.mutex.Lock()
	defer memory.mutex.Unlock()
	delete(memory.values, address)
	return nil
}

// Len returns the number of stored values.
func (memory *Memory) Len() int {
	memory.mutex.Lock()
	defer memory.mutex.Unlock()
	return len(memory.values)
}

// ParseAddress parses the textual form of an address.
func ParseAddress(text string) (Address, error) {
	parts := strings.Split(text, "/")
	if len(parts) != 4 {
		return Address{}, errors.New("a secret address consists of four identifiers")
	}
	var ids [4]model.ULID
	for idx, part := range parts {
		id, err := model.ParseULID(part)
		if err != nil {
			return Address{}, err
		}
		ids[idx] = id
	}
	return Address{Workspace: ids[0], API: ids[1], Environment: ids[2], Secret: ids[3]}, nil
}
