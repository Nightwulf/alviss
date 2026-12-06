// Package resolve resolves the references of templates and prepares requests
// for sending: URL, headers, body and template evaluation.
package resolve

import (
	"errors"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
)

// SecretMask is shown instead of a secret value (TPL-015).
const SecretMask = "••••••••"

// textRefersToNothing reports that the reference %1 names nothing in the API
// %2.
const textRefersToNothing = "%1 refers to nothing that exists in the API %2."

// SecretSource returns the value of secret in environment. It reports false
// if the secret has no value there.
type SecretSource func(api *model.API, environment *model.Environment, secret *model.Declaration) (string, bool, error)

// References resolves the references of templates in the context of one API
// and its active environment, using the working values of all elements.
type References struct {
	Workspace   *model.Workspace
	API         *model.API
	Environment *model.Environment
	secrets     SecretSource
	names       map[model.ULID]string
}

// Resolved is the value of a template expression.
type Resolved struct {
	Value  string
	Secret bool
	// Source names the environment that supplied the value of a variable.
	Source string
}

// UnsupportedError reports a valid reference whose value this version cannot
// determine yet.
type UnsupportedError struct {
	message string
}

// Candidate is a name that may follow the segments of an expression being
// typed.
type Candidate struct {
	Name string
	// Final reports whether the name completes the expression.
	Final bool
}

// NewReferences returns the references in the context of api and its active
// environment. Secret values come from secrets.
func NewReferences(workspace *model.Workspace, api *model.API, environment *model.Environment, secrets SecretSource) *References {
	return &References{Workspace: workspace, API: api, Environment: environment, secrets: secrets, names: workingNames(workspace)}
}

// NameOf returns the current name of the element id.
func (refs *References) NameOf(id model.ULID) (string, bool) {
	name, ok := refs.names[id]
	return name, ok
}

// Lookup resolves the names of an expression in display form (TPL-010).
func (refs *References) Lookup(namespace string, names []string) ([]model.ULID, bool) {
	switch namespace {
	case template.Env, template.Secret:
		declarations := refs.API.Variables
		if namespace == template.Secret {
			declarations = refs.API.Secrets
		}
		for _, declaration := range declarations {
			if len(names) == 1 && declaration.Name == names[0] {
				return []model.ULID{declaration.ID}, true
			}
		}
	case template.Ref:
		api, qualified := refs.API, len(names) == 3
		if qualified {
			api = apiNamed(refs.Workspace, names[0])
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

// Display returns a stored template in display form.
func (refs *References) Display(stored string) string {
	return template.ToDisplay(stored, refs.NameOf)
}

// Store returns the template typed as display in storage form. If display is
// the display form of previous, previous is kept, so that references to
// deleted elements keep their identifiers.
func (refs *References) Store(display, previous string) string {
	if refs.Display(previous) == display {
		return previous
	}
	return template.ToStorage(display, refs.Lookup)
}

// StoreAny returns the template typed as display in storage form, keeping
// the first of previous whose display form it is.
func (refs *References) StoreAny(display string, previous []string) string {
	for _, stored := range previous {
		if refs.Display(stored) == display {
			return stored
		}
	}
	return template.ToStorage(display, refs.Lookup)
}

// Value resolves expression, whose targets may be written in either form
// (TPL-009, ENV-003).
func (refs *References) Value(expression *template.Expression) (Resolved, error) {
	ids, ok := refs.ids(expression)
	label := refs.Label(expression)
	if !ok {
		return Resolved{}, errors.New(i18n.Tr(textRefersToNothing, label, refs.API.Name))
	}
	switch expression.Namespace {
	case template.Env:
		if !refs.API.DeclaresVariable(ids[0]) {
			return Resolved{}, errors.New(i18n.Tr(textRefersToNothing, label, refs.API.Name))
		}
		for _, environment := range refs.environments() {
			for _, value := range environment.Values.Working().Values {
				if value.Variable.ID == ids[0] {
					return Resolved{Value: value.Value, Source: EnvironmentLabel(refs.API, environment)}, nil
				}
			}
		}
		return Resolved{}, refs.noValue(label)
	case template.Secret:
		var secret *model.Declaration
		for _, declaration := range refs.API.Secrets {
			if declaration.ID == ids[0] {
				secret = declaration
			}
		}
		if secret == nil {
			return Resolved{}, errors.New(i18n.Tr(textRefersToNothing, label, refs.API.Name))
		}
		for _, environment := range refs.environments() {
			value, found, err := refs.secrets(refs.API, environment, secret)
			if err != nil {
				return Resolved{}, errors.New(i18n.Tr("%1 cannot be resolved: %2", label, err))
			}
			if found {
				return Resolved{Value: value, Secret: true, Source: EnvironmentLabel(refs.API, environment)}, nil
			}
		}
		return Resolved{}, refs.noValue(label)
	default:
		return Resolved{}, &UnsupportedError{i18n.Tr("%1 cannot be resolved, because chained requests are not supported yet.", label)}
	}
}

// secretValue returns the value of the secret id from the active environment
// or the base environment, such as the password of a client key (HTTP-014).
func (refs *References) secretValue(id model.ULID) (string, error) {
	for _, declaration := range refs.API.Secrets {
		if declaration.ID != id {
			continue
		}
		for _, environment := range refs.environments() {
			value, found, err := refs.secrets(refs.API, environment, declaration)
			if err != nil {
				return "", errors.New(i18n.Tr("The secret %1 cannot be read: %2", declaration.Name, err))
			}
			if found {
				return value, nil
			}
		}
		return "", refs.noValue(i18n.Tr("The secret %1", declaration.Name))
	}
	return "", errors.New(i18n.Tr("The key password refers to a secret that does not exist in the API %1.", refs.API.Name))
}

// ids returns the identifiers of the targets of expression, resolving
// targets in display form by name, and checks that a reference to an
// extraction points to an existing one.
func (refs *References) ids(expression *template.Expression) ([]model.ULID, bool) {
	ids := make([]model.ULID, 0, len(expression.Targets))
	names := make([]string, 0, len(expression.Targets))
	complete := true
	for _, target := range expression.Targets {
		ids = append(ids, target.ID)
		names = append(names, target.Name)
		complete = complete && target.ID != ""
	}
	if !complete {
		return refs.Lookup(expression.Namespace, names)
	}
	if expression.Namespace != template.Ref {
		return ids, true
	}
	api := refs.API
	rest := ids
	if len(ids) == 3 {
		api, rest = refs.Workspace.API(ids[0]), ids[1:]
	}
	if api == nil {
		return nil, false
	}
	request := refs.Workspace.Request(rest[0])
	if _, owner := refs.Workspace.Item(rest[0]); request == nil || owner != api {
		return nil, false
	}
	for _, extraction := range request.Values.Working().Extractions {
		if extraction.ID == rest[1] {
			return ids, true
		}
	}
	return nil, false
}

// Label returns expression in display form with current names.
func (refs *References) Label(expression *template.Expression) string {
	names := []string{expression.Namespace}
	for _, target := range expression.Targets {
		name := target.Name
		if current, ok := refs.NameOf(target.ID); ok && target.ID != "" {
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

func (refs *References) noValue(label string) error {
	base := EnvironmentLabel(refs.API, refs.API.BaseEnvironment)
	if len(refs.environments()) == 1 {
		return errors.New(i18n.Tr("%1 has no value in %2.", label, base))
	}
	return errors.New(i18n.Tr("%1 has no value in %2 or in %3.", label, EnvironmentLabel(refs.API, refs.Environment), base))
}

// environments returns the active environment followed by the base
// environment, in the order values are looked up (ENV-003).
func (refs *References) environments() []*model.Environment {
	if refs.Environment == nil || refs.Environment == refs.API.BaseEnvironment {
		return []*model.Environment{refs.API.BaseEnvironment}
	}
	return []*model.Environment{refs.Environment, refs.API.BaseEnvironment}
}

// Candidates returns the names that may follow the given segments of an
// expression.
func (refs *References) Candidates(segments []string) []Candidate {
	var result []Candidate
	declarations := func(declarations []*model.Declaration) {
		for _, declaration := range declarations {
			result = append(result, Candidate{Name: declaration.Name, Final: true})
		}
	}
	extractions := func(request *model.Request) {
		if request == nil {
			return
		}
		for _, extraction := range request.Values.Working().Extractions {
			result = append(result, Candidate{Name: extraction.Name, Final: true})
		}
	}
	switch {
	case len(segments) == 0:
		for _, namespace := range []string{template.Env, template.Secret, template.Ref} {
			result = append(result, Candidate{Name: namespace})
		}
	case len(segments) == 1 && segments[0] == template.Env:
		declarations(refs.API.Variables)
	case len(segments) == 1 && segments[0] == template.Secret:
		declarations(refs.API.Secrets)
	case len(segments) == 1 && segments[0] == template.Ref:
		walkRequests(refs.API.Items, func(request *model.Request) {
			result = append(result, Candidate{Name: request.Name})
		})
		for _, api := range refs.Workspace.APIs {
			if api != refs.API {
				result = append(result, Candidate{Name: api.Name})
			}
		}
	case len(segments) == 2 && segments[0] == template.Ref:
		if request := requestNamed(refs.API, segments[1]); request != nil {
			extractions(request)
		} else if api := apiNamed(refs.Workspace, segments[1]); api != nil {
			walkRequests(api.Items, func(request *model.Request) {
				result = append(result, Candidate{Name: request.Name})
			})
		}
	case len(segments) == 3 && segments[0] == template.Ref:
		if api := apiNamed(refs.Workspace, segments[1]); api != nil {
			extractions(requestNamed(api, segments[2]))
		}
	}
	return result
}

// Error implements error.
func (err *UnsupportedError) Error() string {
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

// walkRequests visits the requests of items, which lie directly in their API
// (ORG-018).
func walkRequests(items []model.Item, visit func(*model.Request)) {
	for _, item := range items {
		if request, ok := item.(*model.Request); ok {
			visit(request)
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

// EnvironmentLabel names environment for the user. A renamed base
// environment is named with its name (ENV-013).
func EnvironmentLabel(api *model.API, environment *model.Environment) string {
	if environment == nil || environment == api.BaseEnvironment {
		if api.BaseEnvironment != nil && api.BaseEnvironment.Name != "" {
			return i18n.Tr("the base environment %1", api.BaseEnvironment.Name)
		}
		return i18n.Tr("the base environment")
	}
	return i18n.Tr("the environment %1", environment.Name)
}
