package importer

import (
	"fmt"
	"regexp"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
)

// unnamed names elements without name.
const unnamed = "Unnamed"

// Secrets reports whether the variable named name of the API at position api
// of the result becomes a secret (XCH-009). A nil Secrets turns no variable
// into a secret.
type Secrets func(api int, name string) bool

// SecretValue is the value of a variable that became a secret, in an
// environment of an API. It is stored in the secret store, never in the
// workspace file (XCH-009, SEC-001).
type SecretValue struct {
	API         model.ULID
	Environment model.ULID
	Secret      model.ULID
	Value       string
}

// builder builds the APIs of a result in a scratch workspace and collects
// the problems.
type builder struct {
	scratch *model.Workspace
	secrets Secrets
	result  *Result
	// err is the first error of the model, returned by finish.
	err error
}

// apiBuilder builds one API: its declarations, environment values and
// elements.
type apiBuilder struct {
	parent *builder
	index  int
	api    *model.API
	// declared maps variable names to their declarations, secret tells
	// whether a name is a secret.
	declared map[string]*model.Declaration
	secret   map[string]bool
	values   map[*model.Environment][]model.Value
}

func newBuilder(secrets Secrets) (*builder, error) {
	scratch, err := model.NewWorkspace("import")
	if err != nil {
		// not testable: model.NewWorkspace fails only if no ULID can be
		// generated, which cannot be caused from this package.
		return nil, err
	}
	if secrets == nil {
		secrets = func(int, string) bool { return false }
	}
	return &builder{scratch: scratch, secrets: secrets, result: &Result{}}, nil
}

// problem records an element that could not be converted. A problem already
// recorded is not recorded again, as environments copied into several APIs
// would repeat theirs.
func (build *builder) problem(element, reason string, arguments ...any) {
	entry := Problem{Element: element, Reason: i18n.Tr(reason, arguments...)}
	for _, recorded := range build.result.Problems {
		if recorded == entry {
			return
		}
	}
	build.result.Problems = append(build.result.Problems, entry)
}

// fail records the first error of the model. Such errors occur only if no
// ULID can be generated.
func (build *builder) fail(err error) {
	// not testable: see above.
	if build.err == nil {
		build.err = err
	}
}

// addAPI adds an API named name, renamed if the name is already taken by
// another API of the result.
func (build *builder) addAPI(name string) *apiBuilder {
	name = uniqueName(nameOr(name), func(candidate string) bool {
		for _, api := range build.scratch.APIs {
			if api.Name == candidate {
				return true
			}
		}
		return false
	})
	api, err := build.scratch.AddAPI(name)
	if err != nil {
		// not testable: the name is unique and not empty, so only a missing
		// ULID fails.
		build.fail(err)
		api = &model.API{Name: name, BaseEnvironment: &model.Environment{}}
	}
	build.result.APIs = append(build.result.APIs, api)
	return &apiBuilder{parent: build, index: len(build.result.APIs) - 1, api: api, declared: map[string]*model.Declaration{},
		secret: map[string]bool{}, values: map[*model.Environment][]model.Value{}}
}

// finish commits the built values, so that they become saved values, and
// returns the result or the first error. Folders converted into groups are
// dissolved, so that every API contains its requests directly, with the
// settings of the folders transferred into them (XCH-030, XCH-034).
func (build *builder) finish(apis []*apiBuilder) (*Result, error) {
	if build.err != nil {
		// not testable: see fail.
		return nil, build.err
	}
	for _, api := range apis {
		api.finish()
		api.api.DissolveGroups()
	}
	build.scratch.Commit()
	return build.result, nil
}

// group returns a new group named name for a folder. Groups are dissolved
// when the import is finished (XCH-030, XCH-034).
func (build *builder) group(name string) *model.Group {
	id, err := model.NewULID()
	if err != nil {
		// not testable: see fail.
		build.fail(err)
	}
	group := &model.Group{ID: id, Name: nameOr(name), Values: model.NewTracked(model.GroupValues{})}
	return group
}

// request returns a new request named name.
func (build *builder) request(name string) *model.Request {
	request, err := model.NewRequest(name)
	if err != nil {
		// not testable: see fail.
		build.fail(err)
		request = &model.Request{}
	}
	return request
}

// environment adds a named environment, renamed if its name is taken, also
// by the base environment.
func (api *apiBuilder) environment(name string) *model.Environment {
	name = uniqueName(nameOr(name), func(candidate string) bool {
		for _, environment := range api.api.AllEnvironments() {
			if api.api.EnvironmentName(environment) == candidate {
				return true
			}
		}
		return false
	})
	environment, err := api.parent.scratch.AddEnvironment(api.api.ID, name)
	if err != nil {
		// not testable: the name is unique and not empty, so only a missing
		// ULID fails.
		api.parent.fail(err)
		environment = &model.Environment{}
	}
	return environment
}

// declare declares the variable or, if the user marked it, the secret name,
// which must not be empty, and returns its declaration.
func (api *apiBuilder) declare(name string) *model.Declaration {
	if declaration := api.declared[name]; declaration != nil {
		return declaration
	}
	secret := api.parent.secrets(api.index, name)
	add := api.parent.scratch.AddVariable
	if secret {
		add = api.parent.scratch.AddSecret
	}
	declaration, err := add(api.api.ID, name)
	if err != nil {
		// not testable: the name is new and not empty, so only a missing
		// ULID fails.
		api.parent.fail(err)
		declaration = &model.Declaration{Name: name}
	}
	api.declared[name], api.secret[name] = declaration, secret
	return declaration
}

// setValue sets the value of the variable name in environment. Values of
// secrets become secret values. A variable without name is reported for
// element and skipped.
func (api *apiBuilder) setValue(environment *model.Environment, element, name, value string) {
	if strings.TrimSpace(name) == "" {
		api.parent.problem(element, "A variable without name is skipped.")
		return
	}
	declaration := api.declare(name)
	if api.secret[name] {
		api.parent.result.SecretValues = append(api.parent.result.SecretValues,
			SecretValue{API: api.api.ID, Environment: environment.ID, Secret: declaration.ID, Value: value})
		return
	}
	values := api.values[environment]
	for idx := range values {
		if values[idx].Variable.ID == declaration.ID {
			values[idx].Value = value
			return
		}
	}
	api.values[environment] = append(values, model.Value{Variable: model.Reference{Name: name, ID: declaration.ID}, Value: value})
}

// reference returns the expression in storage form referencing the variable
// or secret name, declaring it if necessary.
func (api *apiBuilder) reference(name string) string {
	declaration := api.declare(name)
	namespace := template.Env
	if api.secret[name] {
		namespace = template.Secret
	}
	return "{{" + namespace + "." + template.FormatName(name) + "@" + string(declaration.ID) + "}}"
}

// uniqueRequestName returns name or a numbered variant of it that no request
// of the API uses yet (ORG-006).
func (api *apiBuilder) uniqueRequestName(name string) string {
	taken := map[string]bool{}
	walk(api.api.Items, func(request *model.Request) { taken[request.Name] = true })
	return uniqueName(nameOr(name), func(candidate string) bool { return taken[candidate] })
}

func (api *apiBuilder) finish() {
	for environment, values := range api.values {
		current := environment.Values.Working()
		current.Values = values
		environment.Values.SetWorking(current)
	}
}

// expressionPattern matches a template expression of the foreign formats.
var expressionPattern = regexp.MustCompile(`\{\{(.*?)\}\}`)

// convertTemplate converts the template text of a foreign format into an
// Alviss template in storage form. name returns the variable an expression
// refers to, or false if the expression has no equivalent; such expressions
// stay as literal text and are reported for element (XCH-008).
func (api *apiBuilder) convertTemplate(text, element string, name func(expression string) (string, bool)) string {
	var converted strings.Builder
	last := 0
	for _, match := range expressionPattern.FindAllStringSubmatchIndex(text, -1) {
		converted.WriteString(escapeText(text[last:match[0]]))
		last = match[1]
		inner := strings.TrimSpace(text[match[2]:match[3]])
		variable, ok := name(inner)
		if !ok {
			api.parent.problem(element, "The expression %1 has no equivalent and is kept as text.", text[match[0]:match[1]])
			converted.WriteString(`\` + text[match[0]:match[1]])
			continue
		}
		converted.WriteString(api.reference(variable))
	}
	converted.WriteString(escapeText(text[last:]))
	return converted.String()
}

// escapeText escapes the opening braces of text without expressions, so that
// it is not taken for a template expression.
func escapeText(text string) string {
	return strings.ReplaceAll(text, "{{", `\{{`)
}

func walk(items []model.Item, visit func(*model.Request)) {
	for _, item := range items {
		switch typed := item.(type) {
		case *model.Group:
			walk(typed.Items, visit)
		case *model.Request:
			visit(typed)
		}
	}
}

// uniqueName returns name, or name followed by a number, so that taken
// reports false.
func uniqueName(name string, taken func(string) bool) string {
	candidate := name
	for number := 2; taken(candidate); number++ {
		candidate = fmt.Sprintf("%s %d", name, number)
	}
	return candidate
}

func nameOr(name string) string {
	if strings.TrimSpace(name) == "" {
		return i18n.Tr(unnamed)
	}
	return name
}
