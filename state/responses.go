package state

import (
	"errors"
	"os"
	"path/filepath"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/store"
)

// responsesName is the directory of retained responses in the state directory.
const responsesName = "responses"

// Responses keeps the retained responses of requests readable by the user
// only (MET-007, MET-008).
type Responses struct {
	directory string
}

// NewResponses returns the retained responses below directory.
func NewResponses(directory string) *Responses {
	return &Responses{directory: directory}
}

// DefaultResponses returns the retained responses in the state directory
// (PLAT-006).
func DefaultResponses() (*Responses, error) {
	directory, err := StateDir()
	if err != nil {
		return nil, err
	}
	return NewResponses(filepath.Join(directory, responsesName)), nil
}

// Save retains the response of request in workspace.
func (responses *Responses) Save(workspace, request model.ULID, description, body []byte) error {
	directory := responses.workspaceDirectory(workspace)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	// The body goes first, so a description always has a complete body.
	if err := store.WriteFile(filepath.Join(directory, string(request)+".body"), body, 0o600); err != nil {
		return err
	}
	return store.WriteFile(filepath.Join(directory, string(request)+".json"), description, 0o600)
}

// Load returns the description and body of the retained response, or false.
func (responses *Responses) Load(workspace, request model.ULID) ([]byte, []byte, bool, error) {
	directory := responses.workspaceDirectory(workspace)
	description, err := os.ReadFile(filepath.Join(directory, string(request)+".json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	body, err := os.ReadFile(filepath.Join(directory, string(request)+".body"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, false, nil
	}
	if err != nil {
		return nil, nil, false, err
	}
	return description, body, true, nil
}

// Delete removes the retained responses of requests (MET-010).
func (responses *Responses) Delete(workspace model.ULID, requests []model.ULID) error {
	directory := responses.workspaceDirectory(workspace)
	var failures []error
	for _, request := range requests {
		for _, suffix := range []string{".json", ".body"} {
			if err := os.Remove(filepath.Join(directory, string(request)+suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

func (responses *Responses) workspaceDirectory(workspace model.ULID) string {
	return filepath.Join(responses.directory, string(workspace))
}
