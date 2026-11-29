package state

import (
	"errors"
	"os"
	"path/filepath"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/store"
)

// responsesName is the directory of the retained responses within the state
// directory.
const responsesName = "responses"

// Responses keeps the retained responses of requests in a directory that only
// the user can read (MET-007, MET-008). Every response consists of a file
// <request>.json with its description and a file <request>.body with its
// body, in a directory per workspace. Directories are created with mode 0700,
// files with mode 0600.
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

// Save retains the response of request in workspace, replacing the previous
// one. description is the content of the description file.
func (responses *Responses) Save(workspace, request model.ULID, description, body []byte) error {
	directory := responses.workspaceDirectory(workspace)
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	// The body is written first, so that a description always belongs to a
	// complete body.
	if err := store.WriteFile(filepath.Join(directory, string(request)+".body"), body, 0o600); err != nil {
		return err
	}
	return store.WriteFile(filepath.Join(directory, string(request)+".json"), description, 0o600)
}

// Load returns the description and the body of the retained response of
// request in workspace. It reports false if there is none.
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

// Delete removes the retained responses of requests in workspace (MET-010).
// Missing responses are no error.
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
