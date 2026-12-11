package ui

import (
	"encoding/json"
	"strings"
	"time"

	"nightwulf.org/alviss/auth"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
)

// environmentSelector is the environment selector above the workspace tree,
// see bridge_set_environments in bridge.h.
type environmentSelector struct {
	API          string          `json:"api,omitempty"`
	Environments []selectorEntry `json:"environments,omitempty"`
	Active       string          `json:"active,omitempty"`
	// Insecure indicates that TLS verification is disabled in the active
	// environment (HTTP-013).
	Insecure bool `json:"insecure,omitempty"`
}

type selectorEntry struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// apiEditorView is an API as loaded into the API editor, see bridge_show_api
// in bridge.h.
type apiEditorView struct {
	ID           string            `json:"id"`
	Name         string            `json:"name"`
	Modified     bool              `json:"modified,omitempty"`
	Variables    []declarationView `json:"variables"`
	Secrets      []declarationView `json:"secrets"`
	Environments []environmentView `json:"environments"`
	Headers      []editorRow       `json:"headers"`
	Auth         authState         `json:"auth"`
	Settings     settingsState     `json:"settings"`
	// SecretsAvailable reports whether a secret store is available, so that
	// secret values can be entered (SEC-006).
	SecretsAvailable bool `json:"secrets_available,omitempty"`
}

type declarationView struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type environmentView struct {
	ID        string `json:"id"`
	Name      string `json:"name,omitempty"`
	Label     string `json:"label"`
	Base      bool   `json:"base,omitempty"`
	Modified  bool   `json:"modified,omitempty"`
	Protected bool   `json:"protected,omitempty"`
	BaseURL   string `json:"base_url,omitempty"`
	// BaseURLProblem states why BaseURL is invalid (ENV-016, ENV-017).
	BaseURLProblem string      `json:"base_url_problem,omitempty"`
	Values         []valueRow  `json:"values"`
	Headers        []editorRow `json:"headers"`
	TLS            tlsState    `json:"tls"`
}

// valueRow is the value of one declared variable in an environment. Set is
// false if the environment supplies no value.
type valueRow struct {
	Variable string `json:"variable"`
	Name     string `json:"name,omitempty"`
	Set      bool   `json:"set"`
	Value    string `json:"value"`
}

// environmentState is an environment as edited in the API editor.
type environmentState struct {
	Protected bool        `json:"protected"`
	BaseURL   string      `json:"base_url"`
	Values    []valueRow  `json:"values"`
	Headers   []editorRow `json:"headers"`
	// TLS is nil if the editor sent no TLS settings.
	TLS *tlsState `json:"tls"`
}

// apiState holds the values of an API as edited in the API editor.
type apiState struct {
	Headers []editorRow `json:"headers"`
	Auth    *authState  `json:"auth"`
	// Settings is nil if the editor sent no settings.
	Settings *settingsState `json:"settings"`
}

// activeEnvironment returns the active environment of api: the one recorded
// in the state file, or the base environment (ENV-005).
func (presenter *Presenter) activeEnvironment(api *model.API) *model.Environment {
	if active := presenter.state.ActiveEnvironments[presenter.path][string(api.ID)]; active != "" {
		if environment := api.Environment(model.ULID(active)); environment != nil {
			return environment
		}
	}
	return api.BaseEnvironment
}

// activateEnvironment makes environment the active environment of api. It is
// recorded in the state file only and never changes the workspace file
// (ENV-006, ENV-007).
func (presenter *Presenter) activateEnvironment(apiID, environmentID model.ULID) {
	api := presenter.workspace.API(apiID)
	if api == nil || api.Environment(environmentID) == nil || presenter.path == "" {
		return
	}
	if presenter.state.ActiveEnvironments == nil {
		presenter.state.ActiveEnvironments = map[string]map[string]string{}
	}
	if presenter.state.ActiveEnvironments[presenter.path] == nil {
		presenter.state.ActiveEnvironments[presenter.path] = map[string]string{}
	}
	presenter.state.ActiveEnvironments[presenter.path][string(apiID)] = string(environmentID)
	presenter.showEnvironments()
	if request := presenter.workspace.Request(presenter.selected); request != nil {
		presenter.screen.SetComposedURL(resolve.ComposedURL(request, presenter.selectionReferences(), presenter.path))
	}
}

// applySettings applies the settings the user accepted in the preferences
// dialog without restart and saves them in the order they were made
// (PLAT-009).
func (presenter *Presenter) applySettings(encoded json.RawMessage) {
	settings := presenter.settings
	if json.Unmarshal(encoded, &settings) != nil {
		return
	}
	settings = settings.Normalized()
	previous := presenter.settings
	presenter.settings = settings
	presenter.log.setDebug(settings.LogLevel == state.LogLevelDebug)
	presenter.screen.SetAppearance(settings.Appearance)
	presenter.screen.SetHighlightLimit(int64(settings.HighlightLimitMiB) << 20)
	presenter.screen.SetResponseCacheLimit(int64(settings.ResponseCacheMiB) << 20)
	if vault, ok := presenter.store.(*secret.Vault); ok {
		vault.SetLockAfter(time.Duration(settings.VaultLockMinutes) * time.Minute)
	}
	if settings.SecretStore != previous.SecretStore {
		presenter.openStore()
		presenter.showSelected()
	}
	presenter.saves.run(func() {
		if err := state.SaveSettings(settings); err != nil {
			presenter.screen.Dispatch(func() {
				presenter.screen.ShowMessage(i18n.Tr("The settings cannot be saved: %1", err))
			})
		}
	})
}

// selectedAPI returns the API owning the selected element, or nil.
func (presenter *Presenter) selectedAPI() *model.API {
	if api := presenter.workspace.API(presenter.selected); api != nil {
		return api
	}
	_, api := presenter.workspace.Item(presenter.selected)
	return api
}

// showEnvironments shows the environments of the API owning the selected
// element in the environment selector (ENV-008).
func (presenter *Presenter) showEnvironments() {
	selector := environmentSelector{}
	if presenter.workspace != nil {
		if api := presenter.selectedAPI(); api != nil {
			selector.API = string(api.ID)
			selector.Active = string(presenter.activeEnvironment(api).ID)
			selector.Insecure = presenter.insecure(api)
			for _, environment := range api.AllEnvironments() {
				selector.Environments = append(selector.Environments, selectorEntry{ID: string(environment.ID), Label: selectorLabel(api, environment)})
			}
		}
	}
	encoded, _ := json.Marshal(selector)
	presenter.screen.SetEnvironments(string(encoded))
}

// createVariable declares a variable in the API apiID (ORG-012).
func (presenter *Presenter) createVariable(apiID model.ULID, name string) {
	presenter.structural(func() (model.ULID, error) {
		_, err := presenter.workspace.AddVariable(apiID, name)
		return "", err
	})
}

// deleteVariable deletes a variable after confirmation, listing the elements
// referencing it (ORG-011).
func (presenter *Presenter) deleteVariable(id model.ULID) {
	if !presenter.writable() {
		return
	}
	declaration, _, _ := presenter.workspace.Declaration(id)
	if declaration == nil {
		return
	}
	var names []string
	for _, referencing := range presenter.workspace.Referencing(id) {
		names = append(names, presenter.elementLabel(referencing))
	}
	question := i18n.Tr("Delete the variable %1 and its values in all environments?", declaration.Name)
	if len(names) > 0 {
		question = i18n.Tr("The variable %1 is referenced by: %2. Delete it and its values anyway?", declaration.Name, strings.Join(names, ", "))
	}
	workspace := presenter.workspace
	presenter.screen.Confirm(question, func(accepted bool) {
		if accepted && workspace == presenter.workspace {
			presenter.structural(func() (model.ULID, error) { return "", presenter.workspace.DeleteDeclaration(id) })
		}
	})
}

// deleteEnvironment deletes a named environment after confirmation.
func (presenter *Presenter) deleteEnvironment(id model.ULID) {
	if !presenter.writable() {
		return
	}
	environment, api := presenter.workspace.Environment(id)
	if environment == nil || environment == api.BaseEnvironment {
		return
	}
	var addresses []secret.Address
	for _, address := range presenter.apiAddresses(api) {
		if address.Environment == id {
			addresses = append(addresses, address)
		}
	}
	workspace := presenter.workspace
	presenter.screen.Confirm(i18n.Tr("Delete the environment %1 with all its values?", environment.Name), func(accepted bool) {
		if accepted && workspace == presenter.workspace {
			presenter.structural(func() (model.ULID, error) { return "", presenter.workspace.DeleteEnvironment(id) })
			if presenter.workspace.Kind(id) == "" {
				presenter.deleteSecretValues(addresses)
			}
		}
	})
}

// editEnvironment stores the edited values of an environment as working
// values (WS-005).
func (presenter *Presenter) editEnvironment(id model.ULID, encoded json.RawMessage) {
	if presenter.workspace == nil {
		return
	}
	environment, api := presenter.workspace.Environment(id)
	var state environmentState
	if environment == nil || json.Unmarshal(encoded, &state) != nil {
		return
	}
	refs := resolve.NewReferences(presenter.workspace, api, presenter.activeEnvironment(api), assumedSecrets)
	values := environment.Values.Working()
	wasInsecure := presenter.insecure(api)
	applyEnvironment(&values, state, api, environment == api.BaseEnvironment, refs)
	presenter.setEnvironmentValues(environment, values)
	// The indicator of disabled TLS verification follows at once (HTTP-013).
	if presenter.insecure(api) != wasInsecure {
		presenter.showEnvironments()
	}
}

// leaveBaseURL completes the base URL of the environment id when the user
// leaves its field and shows the result with its problem, if any (ENV-015,
// ENV-016).
func (presenter *Presenter) leaveBaseURL(id model.ULID) {
	if presenter.workspace == nil {
		return
	}
	environment, api := presenter.workspace.Environment(id)
	if environment == nil {
		return
	}
	refs := resolve.NewReferences(presenter.workspace, api, presenter.activeEnvironment(api), assumedSecrets)
	values := environment.Values.Working()
	shown := refs.Display(values.BaseURL)
	completed := resolve.CompleteBaseURL(shown)
	if completed != shown {
		values.BaseURL = refs.Store(completed, values.BaseURL)
		presenter.setEnvironmentValues(environment, values)
	}
	presenter.screen.SetEnvironmentBaseURL(string(id), completed, resolve.BaseURLProblem(completed))
}

// setEnvironmentValues stores values as working values of environment and
// shows a change of its modified state (WS-005).
func (presenter *Presenter) setEnvironmentValues(environment *model.Environment, values model.EnvironmentValues) {
	wasModified := environment.Values.Modified()
	environment.Values.SetWorking(values)
	if environment.Values.Modified() != wasModified {
		presenter.screen.SetEnvironmentModified(string(environment.ID), environment.Values.Modified())
		presenter.showTitle()
		presenter.showWorkspace()
	}
}

// editAPI stores the edited values of an API as working values (WS-005).
func (presenter *Presenter) editAPI(id model.ULID, encoded json.RawMessage) {
	if presenter.workspace == nil {
		return
	}
	api := presenter.workspace.API(id)
	var state apiState
	if api == nil || json.Unmarshal(encoded, &state) != nil {
		return
	}
	refs := resolve.NewReferences(presenter.workspace, api, presenter.activeEnvironment(api), assumedSecrets)
	wasModified := api.Values.Modified()
	values := api.Values.Working()
	values.Headers = fromRows(state.Headers, values.Headers, refs)
	if state.Auth != nil {
		values.Auth = applyAuthState(*state.Auth, values.Auth, true, refs)
	}
	if state.Settings != nil {
		values.Settings = applySettingsState(*state.Settings)
	}
	api.Values.SetWorking(values)
	if api.Values.Modified() != wasModified {
		presenter.showTitle()
		presenter.showWorkspace()
	}
}

// elementLabel names an element for the user, including environments.
func (presenter *Presenter) elementLabel(id model.ULID) string {
	if environment, api := presenter.workspace.Environment(id); environment != nil {
		return i18n.Tr(textEnvironmentOfAPI, resolve.EnvironmentLabel(api, environment), api.Name)
	}
	return presenter.workspace.ElementName(id)
}

// apiView returns the working values of api for the API editor.
func apiView(api *model.API, refs *resolve.References) apiEditorView {
	view := apiEditorView{
		ID:        string(api.ID),
		Name:      api.Name,
		Modified:  apiModified(api),
		Variables: []declarationView{},
		Secrets:   []declarationView{},
		Headers:   toRows(api.Values.Working().Headers, refs),
		Settings:  toSettingsState(api.Values.Working().Settings),
		Auth:      authView(api.Values.Working().Auth, false, refs),
	}
	view.Auth.Chains = chainChoices(api)
	if applied := api.Values.Working().Auth; applied != nil && applied.Type != model.AuthNone {
		view.Auth.Applied = auth.Describe(refs.Workspace, applied, "", api.ID)
	} else {
		view.Auth.Applied = auth.Describe(refs.Workspace, nil, "", api.ID)
	}
	for _, declaration := range api.Variables {
		view.Variables = append(view.Variables, declarationView{ID: string(declaration.ID), Name: declaration.Name})
	}
	for _, declaration := range api.Secrets {
		view.Secrets = append(view.Secrets, declarationView{ID: string(declaration.ID), Name: declaration.Name})
	}
	for _, environment := range api.AllEnvironments() {
		values := environment.Values.Working()
		entry := environmentView{
			ID:        string(environment.ID),
			Name:      environmentName(api, environment),
			Label:     selectorLabel(api, environment),
			Base:      environment == api.BaseEnvironment,
			Modified:  environment.Values.Modified(),
			Protected: values.Protected,
			BaseURL:   refs.Display(values.BaseURL),
			// A stored invalid base URL is marked, not changed (ENV-017).
			BaseURLProblem: resolve.BaseURLProblem(refs.Display(values.BaseURL)),
			TLS:            toTLSState(values.TLS),
			Values:         []valueRow{},
			Headers:        toRows(values.Headers, refs),
		}
		for _, declaration := range api.Variables {
			row := valueRow{Variable: string(declaration.ID), Name: declaration.Name}
			for _, value := range values.Values {
				if value.Variable.ID == declaration.ID {
					row.Set, row.Value = true, value.Value
				}
			}
			entry.Values = append(entry.Values, row)
		}
		view.Environments = append(view.Environments, entry)
	}
	return view
}

// applyEnvironment stores the edited state of an environment in values. The
// order of existing values is kept; values of variables that are no longer
// declared stay unchanged.
func applyEnvironment(values *model.EnvironmentValues, state environmentState, api *model.API, base bool, refs *resolve.References) {
	values.Protected = state.Protected && !base
	values.BaseURL = refs.Store(state.BaseURL, values.BaseURL)
	if state.TLS != nil {
		values.TLS = applyTLSState(*state.TLS, api)
	}
	values.Headers = fromRows(state.Headers, values.Headers, refs)
	edited := map[model.ULID]valueRow{}
	for _, row := range state.Values {
		edited[model.ULID(row.Variable)] = row
	}
	kept := []model.Value{}
	present := map[model.ULID]bool{}
	for _, value := range values.Values {
		row, ok := edited[value.Variable.ID]
		switch {
		case !ok || !api.DeclaresVariable(value.Variable.ID):
			kept = append(kept, value)
		case row.Set:
			value.Value = row.Value
			kept = append(kept, value)
		}
		present[value.Variable.ID] = true
	}
	for _, declaration := range api.Variables {
		if row, ok := edited[declaration.ID]; ok && row.Set && !present[declaration.ID] {
			kept = append(kept, model.Value{Variable: model.Reference{Name: declaration.Name, ID: declaration.ID}, Value: row.Value})
		}
	}
	values.Values = kept
}

// apiModified reports whether the API or one of its environments has unsaved
// values.
func apiModified(api *model.API) bool {
	modified := api.Values.Modified()
	for _, environment := range api.AllEnvironments() {
		modified = modified || environment.Values.Modified()
	}
	return modified
}

// environmentName returns the name of environment as shown, the default
// name for a base environment that was never renamed (ENV-013).
func environmentName(api *model.API, environment *model.Environment) string {
	if environment == api.BaseEnvironment && environment.Name == "" {
		return i18n.Tr(textBaseEnvironment)
	}
	return environment.Name
}

func selectorLabel(api *model.API, environment *model.Environment) string {
	if environment == api.BaseEnvironment {
		return environmentName(api, environment)
	}
	if environment.Values.Working().Protected {
		return i18n.Tr("%1 (protected)", environment.Name)
	}
	return environment.Name
}
