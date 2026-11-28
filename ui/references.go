package ui

import (
	"errors"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
)

// secretMask is shown instead of a secret value (TPL-015).
const secretMask = "••••••••"

// secretSource returns the value of secret in environment. It reports false
// if the secret has no value there.
type secretSource func(api *model.API, environment *model.Environment, secret *model.Declaration) (string, bool, error)

// references resolves the references of templates in the context of one API
// and its active environment, using the working values of all elements.
type references struct {
	workspace   *model.Workspace
	api         *model.API
	environment *model.Environment
	secrets     secretSource
	names       map[model.ULID]string
}

// resolved is the value of a template expression.
type resolved struct {
	value  string
	secret bool
	// source names the environment that supplied the value of a variable.
	source string
}

// unsupportedError reports a valid reference whose value this version cannot
// determine yet.
type unsupportedError struct {
	message string
}

func newReferences(workspace *model.Workspace, api *model.API, environment *model.Environment, secrets secretSource) *references {
	return &references{workspace: workspace, api: api, environment: environment, secrets: secrets, names: workingNames(workspace)}
}

func (refs *references) nameOf(id model.ULID) (string, bool) {
	name, ok := refs.names[id]
	return name, ok
}

// lookup resolves the names of an expression in display form (TPL-010).
func (refs *references) lookup(namespace string, names []string) ([]model.ULID, bool) {
	switch namespace {
	case template.Env, template.Secret:
		declarations := refs.api.Variables
		if namespace == template.Secret {
			declarations = refs.api.Secrets
		}
		for _, declaration := range declarations {
			if len(names) == 1 && declaration.Name == names[0] {
				return []model.ULID{declaration.ID}, true
			}
		}
	case template.Ref:
		api, qualified := refs.api, len(names) == 3
		if qualified {
			api = apiNamed(refs.workspace, names[0])
			names = names[1:]
		}
		if api == nil || len(names) != 2 {
			return nil, false
		}
		request := requestNamed(api, names[0])
		if request == nil {
			return nil, false
		}
		for _, extraction := range request.Values.Working().Extractions {
			if extraction.Name == names[1] {
				ids := []model.ULID{request.ID, extraction.ID}
				if qualified {
					ids = append([]model.ULID{api.ID}, ids...)
				}
				return ids, true
			}
		}
	}
	return nil, false
}

// display returns a stored template in display form.
func (refs *references) display(stored string) string {
	return template.ToDisplay(stored, refs.nameOf)
}

// store returns the template typed as display in storage form. If display is
// the display form of previous, previous is kept, so that references to
// deleted elements keep their identifiers.
func (refs *references) store(display, previous string) string {
	if refs.display(previous) == display {
		return previous
	}
	return template.ToStorage(display, refs.lookup)
}

// storeAny returns the template typed as display in storage form, keeping
// the first of previous whose display form it is.
func (refs *references) storeAny(display string, previous []string) string {
	for _, stored := range previous {
		if refs.display(stored) == display {
			return stored
		}
	}
	return template.ToStorage(display, refs.lookup)
}

// value resolves expression, whose targets may be written in either form
// (TPL-009, ENV-003).
func (refs *references) value(expression *template.Expression) (resolved, error) {
	ids, ok := refs.ids(expression)
	label := refs.label(expression)
	if !ok {
		return resolved{}, errors.New(i18n.Tr("%1 refers to nothing that exists in the API %2.", label, refs.api.Name))
	}
	switch expression.Namespace {
	case template.Env:
		if !declares(refs.api.Variables, ids[0]) {
			return resolved{}, errors.New(i18n.Tr("%1 refers to nothing that exists in the API %2.", label, refs.api.Name))
		}
		for _, environment := range refs.environments() {
			for _, value := range environment.Values.Working().Values {
				if value.Variable.ID == ids[0] {
					return resolved{value: value.Value, source: environmentLabel(refs.api, environment)}, nil
				}
			}
		}
		return resolved{}, refs.noValue(label)
	case template.Secret:
		var secret *model.Declaration
		for _, declaration := range refs.api.Secrets {
			if declaration.ID == ids[0] {
				secret = declaration
			}
		}
		if secret == nil {
			return resolved{}, errors.New(i18n.Tr("%1 refers to nothing that exists in the API %2.", label, refs.api.Name))
		}
		for _, environment := range refs.environments() {
			value, found, err := refs.secrets(refs.api, environment, secret)
			if err != nil {
				return resolved{}, errors.New(i18n.Tr("%1 cannot be resolved: %2", label, err))
			}
			if found {
				return resolved{value: value, secret: true, source: environmentLabel(refs.api, environment)}, nil
			}
		}
		return resolved{}, refs.noValue(label)
	default:
		return resolved{}, &unsupportedError{i18n.Tr("%1 cannot be resolved, because chained requests are not supported yet.", label)}
	}
}

// ids returns the identifiers of the targets of expression, resolving
// targets in display form by name, and checks that a reference to an
// extraction points to an existing one.
func (refs *references) ids(expression *template.Expression) ([]model.ULID, bool) {
	ids := make([]model.ULID, 0, len(expression.Targets))
	names := make([]string, 0, len(expression.Targets))
	complete := true
	for _, target := range expression.Targets {
		ids = append(ids, target.ID)
		names = append(names, target.Name)
		complete = complete && target.ID != ""
	}
	if !complete {
		return refs.lookup(expression.Namespace, names)
	}
	if expression.Namespace != template.Ref {
		return ids, true
	}
	api := refs.api
	rest := ids
	if len(ids) == 3 {
		api, rest = refs.workspace.API(ids[0]), ids[1:]
	}
	if api == nil {
		return nil, false
	}
	request := refs.workspace.Request(rest[0])
	if _, owner := refs.workspace.Item(rest[0]); request == nil || owner != api {
		return nil, false
	}
	for _, extraction := range request.Values.Working().Extractions {
		if extraction.ID == rest[1] {
			return ids, true
		}
	}
	return nil, false
}

// label returns expression in display form with current names.
func (refs *references) label(expression *template.Expression) string {
	names := []string{expression.Namespace}
	for _, target := range expression.Targets {
		name := target.Name
		if current, ok := refs.nameOf(target.ID); ok && target.ID != "" {
			name = current
		}
		names = append(names, template.FormatName(name))
	}
	label := "{{"
	for idx, name := range names {
		if idx > 0 {
			label += "."
		}
		label += name
	}
	return label + "}}"
}

func (refs *references) noValue(label string) error {
	if len(refs.environments()) == 1 {
		return errors.New(i18n.Tr("%1 has no value in the base environment.", label))
	}
	return errors.New(i18n.Tr("%1 has no value in %2 or in the base environment.", label, environmentLabel(refs.api, refs.environment)))
}

// environments returns the active environment followed by the base
// environment, in the order values are looked up (ENV-003).
func (refs *references) environments() []*model.Environment {
	if refs.environment == nil || refs.environment == refs.api.BaseEnvironment {
		return []*model.Environment{refs.api.BaseEnvironment}
	}
	return []*model.Environment{refs.environment, refs.api.BaseEnvironment}
}

// Error implements error.
func (err *unsupportedError) Error() string {
	return err.message
}

// workingNames returns the current names of all elements that references can
// point to.
func workingNames(workspace *model.Workspace) map[model.ULID]string {
	names := map[model.ULID]string{}
	for _, api := range workspace.APIs {
		names[api.ID] = api.Name
		for _, declaration := range append(append([]*model.Declaration{}, api.Variables...), api.Secrets...) {
			names[declaration.ID] = declaration.Name
		}
		walkRequests(api.Items, func(request *model.Request) {
			names[request.ID] = request.Name
			for _, extraction := range request.Values.Working().Extractions {
				names[extraction.ID] = extraction.Name
			}
		})
	}
	return names
}

func walkRequests(items []model.Item, visit func(*model.Request)) {
	for _, item := range items {
		switch typed := item.(type) {
		case *model.Group:
			walkRequests(typed.Items, visit)
		case *model.Request:
			visit(typed)
		}
	}
}

func apiNamed(workspace *model.Workspace, name string) *model.API {
	for _, api := range workspace.APIs {
		if api.Name == name {
			return api
		}
	}
	return nil
}

func requestNamed(api *model.API, name string) *model.Request {
	var found *model.Request
	walkRequests(api.Items, func(request *model.Request) {
		if request.Name == name {
			found = request
		}
	})
	return found
}

func declares(declarations []*model.Declaration, id model.ULID) bool {
	for _, declaration := range declarations {
		if declaration.ID == id {
			return true
		}
	}
	return false
}

// environmentLabel names environment for the user.
func environmentLabel(api *model.API, environment *model.Environment) string {
	if environment == nil || environment == api.BaseEnvironment {
		return i18n.Tr("the base environment")
	}
	return i18n.Tr("the environment %1", environment.Name)
}
