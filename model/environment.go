package model

import (
	"fmt"
	"strings"
)

// Kinds of declarations and environments.
const (
	KindVariable    = "variable"
	KindSecret      = "secret"
	KindEnvironment = "environment"
)

// Error formats for elements that do not exist.
const (
	errorNoAPI         = "%w: no API %s"
	errorNoEnvironment = "%w: no named environment %s"
)

// AddVariable declares a new variable named name in the API api (ORG-012).
func (workspace *Workspace) AddVariable(api ULID, name string) (*Declaration, error) {
	return workspace.addDeclaration(api, name, false)
}

// AddSecret declares a new secret named name in the API api (ORG-012).
func (workspace *Workspace) AddSecret(api ULID, name string) (*Declaration, error) {
	return workspace.addDeclaration(api, name, true)
}

// RenameDeclaration renames the variable or secret id. Its identifier stays
// unchanged, so that all references stay valid.
func (workspace *Workspace) RenameDeclaration(id ULID, name string) error {
	declaration, api, secret := workspace.Declaration(id)
	if declaration == nil {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err := checkDeclarationName(api, name, secret, id); err != nil {
		return err
	}
	declaration.Name = name
	return nil
}

// DeleteDeclaration removes the variable or secret id together with its
// values in all environments of its API.
func (workspace *Workspace) DeleteDeclaration(id ULID) error {
	declaration, api, secret := workspace.Declaration(id)
	if declaration == nil {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if secret {
		api.Secrets = removeDeclaration(api.Secrets, id)
		return nil
	}
	api.Variables = removeDeclaration(api.Variables, id)
	for _, environment := range allEnvironments(api) {
		environment.Values.Update(func(values *EnvironmentValues) {
			kept := values.Values[:0]
			for _, value := range values.Values {
				if value.Variable.ID != id {
					kept = append(kept, value)
				}
			}
			values.Values = kept
		})
	}
	return nil
}

// AddEnvironment appends a new environment named name to the API api
// (ENV-001).
func (workspace *Workspace) AddEnvironment(api ULID, name string) (*Environment, error) {
	owner := workspace.API(api)
	if owner == nil {
		return nil, fmt.Errorf(errorNoAPI, ErrNotFound, api)
	}
	if err := checkEnvironmentName(owner, name, ""); err != nil {
		return nil, err
	}
	id, err := NewULID()
	if err != nil {
		return nil, err
	}
	environment := &Environment{ID: id, Name: name, Values: NewTracked(EnvironmentValues{})}
	owner.Environments = append(owner.Environments, environment)
	return environment, nil
}

// DefaultBaseEnvironmentName is the name of a base environment that was
// never renamed (ENV-013).
const DefaultBaseEnvironmentName = "Base environment"

// EnvironmentName returns the name of environment, DefaultBaseEnvironmentName
// for a base environment without name (ENV-013).
func (api *API) EnvironmentName(environment *Environment) string {
	if environment == api.BaseEnvironment && environment.Name == "" {
		return DefaultBaseEnvironmentName
	}
	return environment.Name
}

// RenameEnvironment renames the environment id, the base environment
// included (ENV-013).
func (workspace *Workspace) RenameEnvironment(id ULID, name string) error {
	environment, api := workspace.Environment(id)
	if environment == nil {
		return fmt.Errorf(errorNoEnvironment, ErrNotFound, id)
	}
	if err := checkEnvironmentName(api, name, id); err != nil {
		return err
	}
	environment.Name = name
	return nil
}

// DeleteEnvironment removes the named environment id. The base environment
// cannot be removed.
func (workspace *Workspace) DeleteEnvironment(id ULID) error {
	environment, api := workspace.Environment(id)
	if environment == nil || environment == api.BaseEnvironment {
		return fmt.Errorf(errorNoEnvironment, ErrNotFound, id)
	}
	for idx, candidate := range api.Environments {
		if candidate.ID == id {
			api.Environments = append(api.Environments[:idx], api.Environments[idx+1:]...)
			break
		}
	}
	return nil
}

// Declaration returns the variable or secret id, the API declaring it and
// whether it is a secret.
func (workspace *Workspace) Declaration(id ULID) (*Declaration, *API, bool) {
	for _, api := range workspace.APIs {
		for _, declaration := range api.Variables {
			if declaration.ID == id {
				return declaration, api, false
			}
		}
		for _, declaration := range api.Secrets {
			if declaration.ID == id {
				return declaration, api, true
			}
		}
	}
	return nil, nil, false
}

// Environment returns the environment id, including base environments, and
// its API.
func (workspace *Workspace) Environment(id ULID) (*Environment, *API) {
	for _, api := range workspace.APIs {
		for _, environment := range allEnvironments(api) {
			if environment.ID == id {
				return environment, api
			}
		}
	}
	return nil, nil
}

// Environment returns the environment id of the API, including the base
// environment, or nil.
func (api *API) Environment(id ULID) *Environment {
	for _, environment := range allEnvironments(api) {
		if environment.ID == id {
			return environment
		}
	}
	return nil
}

// AllEnvironments returns the base environment followed by the named
// environments.
func (api *API) AllEnvironments() []*Environment {
	return allEnvironments(api)
}

// DeclaresVariable reports whether the API declares the variable id.
func (api *API) DeclaresVariable(id ULID) bool {
	for _, declaration := range api.Variables {
		if declaration.ID == id {
			return true
		}
	}
	return false
}

// VariableValue returns the working value of the variable id in the
// environment active, or in the base environment if active supplies none
// (ENV-003). It reports false if neither supplies a value.
func (api *API) VariableValue(id, active ULID) (string, bool) {
	for _, environment := range []*Environment{api.Environment(active), api.BaseEnvironment} {
		if environment == nil {
			continue
		}
		for _, value := range environment.Values.Working().Values {
			if value.Variable.ID == id {
				return value.Value, true
			}
		}
	}
	return "", false
}

// BaseURL returns the working base URL of the environment active, or of the
// base environment if active defines none (ENV-004).
func (api *API) BaseURL(active ULID) string {
	if source := api.BaseURLSource(active); source != nil {
		return source.Values.Working().BaseURL
	}
	return ""
}

// BaseURLSource returns the environment whose base URL BaseURL returns: the
// environment active if it defines a base URL, otherwise the base
// environment (ENV-004, HTTP-024).
func (api *API) BaseURLSource(active ULID) *Environment {
	if environment := api.Environment(active); environment != nil && environment.Values.Working().BaseURL != "" {
		return environment
	}
	return api.BaseEnvironment
}

// EnvironmentHeaders returns the working headers of the base environment,
// replaced by headers of the same name of the environment active (ENV-011).
// active may be empty or the base environment for the base environment only.
func (api *API) EnvironmentHeaders(active ULID) []InheritedHeader {
	var headers []InheritedHeader
	if api.BaseEnvironment != nil {
		headers = mergeHeaders(nil, api.BaseEnvironment.Values.Working().Headers, nil, api.BaseEnvironment.ID)
	}
	if environment := api.Environment(active); environment != nil && environment != api.BaseEnvironment {
		headers = mergeHeaders(headers, environment.Values.Working().Headers, nil, environment.ID)
	}
	return headers
}

func (workspace *Workspace) addDeclaration(api ULID, name string, secret bool) (*Declaration, error) {
	owner := workspace.API(api)
	if owner == nil {
		return nil, fmt.Errorf(errorNoAPI, ErrNotFound, api)
	}
	if err := checkDeclarationName(owner, name, secret, ""); err != nil {
		return nil, err
	}
	id, err := NewULID()
	if err != nil {
		return nil, err
	}
	declaration := &Declaration{ID: id, Name: name}
	if secret {
		owner.Secrets = append(owner.Secrets, declaration)
	} else {
		owner.Variables = append(owner.Variables, declaration)
	}
	return declaration, nil
}

func checkDeclarationName(api *API, name string, secret bool, except ULID) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyName
	}
	declarations, kind := api.Variables, "variable"
	if secret {
		declarations, kind = api.Secrets, "secret"
	}
	for _, declaration := range declarations {
		if declaration.ID != except && declaration.Name == name {
			return fmt.Errorf("%w: %s %q in API %q", ErrDuplicateName, kind, name, api.Name)
		}
	}
	return nil
}

// checkEnvironmentName checks that name is not empty and differs from the
// names of all environments of api except except, the base environment
// included (ENV-013).
func checkEnvironmentName(api *API, name string, except ULID) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyName
	}
	for _, environment := range api.AllEnvironments() {
		if environment.ID != except && api.EnvironmentName(environment) == name {
			return fmt.Errorf("%w: environment %q in API %q", ErrDuplicateName, name, api.Name)
		}
	}
	return nil
}

func removeDeclaration(declarations []*Declaration, id ULID) []*Declaration {
	for idx, declaration := range declarations {
		if declaration.ID == id {
			return append(declarations[:idx], declarations[idx+1:]...)
		}
	}
	return declarations
}
