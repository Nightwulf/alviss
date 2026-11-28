package ui

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"sort"
	"strings"
	"time"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
	"nightwulf.org/alviss/template"
)

// SecretStores returns the secret store for the workspace file at path, or
// nil if no secret store is available (SEC-006). A store that needs a master
// password asks for it through prompt. It must not block; a store connects
// when it is used.
type SecretStores func(path string, prompt secret.PasswordPrompt) secret.Store

// locker is implemented by stores that can be locked, such as the vault.
type locker interface {
	Lock()
}

// secretRow is a declared secret in an environment of the API editor.
type secretRow struct {
	Secret string `json:"secret"`
	Name   string `json:"name"`
}

// secretStates reports per environment and secret whether a value exists.
type secretStates struct {
	API    string                     `json:"api"`
	States map[string]map[string]bool `json:"states"`
	Error  string                     `json:"error,omitempty"`
}

// secretRecorder records the secret addresses a request needs. It pretends
// that only the base environment supplies values, so that both the active
// and the base environment are recorded (ENV-003).
type secretRecorder struct {
	workspace model.ULID
	addresses map[secret.Address]bool
}

// fetchedSecrets holds the values of secrets read from the store and
// records the values used, so that they can be masked (SEC-012).
type fetchedSecrets struct {
	workspace model.ULID
	values    map[secret.Address]string
	errs      map[secret.Address]error
	used      []string
}

// source implements resolve.SecretSource.
func (recorder *secretRecorder) source(api *model.API, environment *model.Environment, declaration *model.Declaration) (string, bool, error) {
	recorder.addresses[secret.Address{Workspace: recorder.workspace, API: api.ID, Environment: environment.ID, Secret: declaration.ID}] = true
	return resolve.SecretMask, environment == api.BaseEnvironment, nil
}

// source implements resolve.SecretSource (SEC-014).
func (fetched *fetchedSecrets) source(api *model.API, environment *model.Environment, declaration *model.Declaration) (string, bool, error) {
	address := secret.Address{Workspace: fetched.workspace, API: api.ID, Environment: environment.ID, Secret: declaration.ID}
	if err := fetched.errs[address]; err != nil {
		return "", false, err
	}
	value, ok := fetched.values[address]
	if ok {
		fetched.used = append(fetched.used, value)
	}
	return value, ok, nil
}

// askPassword asks the user for the master password of the vault on the UI
// thread and waits for the answer. It implements secret.PasswordPrompt and is
// called from goroutines only (SEC-008).
func (presenter *Presenter) askPassword(ctx context.Context, create, retry bool) (string, error) {
	text := i18n.Tr("Enter the master password of the vault of this workspace.")
	switch {
	case create:
		text = i18n.Tr("The secrets of this workspace are kept in a new vault next to the workspace file. Choose its master password.")
	case retry:
		text = i18n.Tr("The master password is wrong. Enter it again.")
	}
	type answer struct {
		password string
		accepted bool
	}
	answers := make(chan answer, 1)
	presenter.screen.Dispatch(func() {
		presenter.screen.AskPassword(text, create, func(password string, accepted bool) {
			answers <- answer{password: password, accepted: accepted}
		})
	})
	select {
	case result := <-answers:
		if !result.accepted {
			return "", secret.ErrCancelled
		}
		return result.password, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// openStore opens the secret store of the open workspace. Whether a store of
// the system can be reached is checked in a goroutine (SEC-006).
func (presenter *Presenter) openStore() {
	presenter.releaseStore()
	if presenter.stores == nil || presenter.workspace == nil {
		return
	}
	store := presenter.stores(presenter.path, presenter.askPassword)
	presenter.store = store
	checker, ok := store.(interface {
		Check(ctx context.Context) error
	})
	if !ok {
		return
	}
	generation := presenter.generation
	go func() {
		err := checker.Check(context.Background())
		presenter.screen.Dispatch(func() {
			if err == nil || generation != presenter.generation || presenter.store != store {
				return
			}
			presenter.store = nil
			presenter.storeProblem = i18n.Tr("The secret store of the system is not available (%1). Choose the vault in the preferences to keep secret values.", err)
		})
	}()
}

// settingsStore implements SecretStores according to the settings: the
// vault next to the workspace file or the secret store of the system
// (SEC-004, SEC-005).
func (presenter *Presenter) settingsStore(path string, prompt secret.PasswordPrompt) secret.Store {
	if presenter.settings.SecretStore == state.SecretStoreVault {
		return secret.NewVault(path, prompt, time.Duration(presenter.settings.VaultLockMinutes)*time.Minute)
	}
	return secret.NewSystem()
}

// releaseStore locks the secret store of the workspace being closed in a
// goroutine, because locking waits for running accesses.
func (presenter *Presenter) releaseStore() {
	if store, ok := presenter.store.(locker); ok {
		go store.Lock()
	}
	presenter.store = nil
	presenter.storeProblem = ""
}

// secretAddresses returns the addresses of the secret values request needs
// in its API and active environment.
func (presenter *Presenter) secretAddresses(request *model.Request, api *model.API) []secret.Address {
	recorder := &secretRecorder{workspace: presenter.workspace.ID, addresses: map[secret.Address]bool{}}
	refs := resolve.NewReferences(presenter.workspace, api, presenter.activeEnvironment(api), recorder.source)
	resolve.Prepare(presenter.workspace, request, refs, presenter.path)
	addresses := make([]secret.Address, 0, len(recorder.addresses))
	for address := range recorder.addresses {
		addresses = append(addresses, address)
	}
	sort.Slice(addresses, func(left, right int) bool { return addresses[left].String() < addresses[right].String() })
	return addresses
}

// showSecretStates reads in a goroutine which secrets of api have values and
// shows it in the API editor.
func (presenter *Presenter) showSecretStates(api *model.API) {
	store := presenter.store
	generation := presenter.generation
	addresses := presenter.apiAddresses(api)
	states := secretStates{API: string(api.ID), States: map[string]map[string]bool{}}
	if store == nil || len(addresses) == 0 {
		if store == nil && len(api.Secrets) > 0 {
			states.Error = presenter.storeProblem
			if states.Error == "" {
				states.Error = i18n.Tr("No secret store is available, so secret values cannot be entered.")
			}
		}
		presenter.screen.SetSecretStates(encodeJSON(states))
		return
	}
	go func() {
		for _, address := range addresses {
			_, found, err := store.Get(context.Background(), address)
			if err != nil {
				states.Error = i18n.Tr("The secret store cannot be read: %1", err)
				break
			}
			if states.States[string(address.Environment)] == nil {
				states.States[string(address.Environment)] = map[string]bool{}
			}
			states.States[string(address.Environment)][string(address.Secret)] = found
		}
		presenter.screen.Dispatch(func() {
			if generation == presenter.generation {
				presenter.screen.SetSecretStates(encodeJSON(states))
			}
		})
	}()
}

// setSecret stores or, for an empty value, deletes the value of a secret in
// an environment.
func (presenter *Presenter) setSecret(secretID, environmentID model.ULID, value string, remove bool) {
	address, label, ok := presenter.secretAddress(secretID, environmentID)
	store := presenter.store
	if !ok {
		return
	}
	if store == nil {
		presenter.screen.ShowMessage(i18n.Tr("No secret store is available, so secret values cannot be entered."))
		return
	}
	_, api := presenter.workspace.Environment(environmentID)
	generation := presenter.generation
	go func() {
		var err error
		if remove {
			err = store.Delete(context.Background(), address)
		} else {
			err = store.Set(context.Background(), address, label, value)
		}
		presenter.screen.Dispatch(func() {
			if generation != presenter.generation {
				return
			}
			if err != nil {
				presenter.screen.ShowMessage(i18n.Tr("The secret value cannot be stored: %1", err))
			}
			presenter.showSecretStates(api)
		})
	}()
}

// revealSecret reads the value of a secret in a goroutine and shows it
// unmasked in the API editor (SEC-011).
func (presenter *Presenter) revealSecret(secretID, environmentID model.ULID) {
	address, _, ok := presenter.secretAddress(secretID, environmentID)
	store := presenter.store
	if !ok || store == nil {
		return
	}
	generation := presenter.generation
	go func() {
		value, found, err := store.Get(context.Background(), address)
		presenter.screen.Dispatch(func() {
			switch {
			case generation != presenter.generation:
			case err != nil:
				presenter.screen.ShowMessage(i18n.Tr("The secret store cannot be read: %1", err))
			case !found:
				presenter.screen.ShowMessage(i18n.Tr("The secret has no value in this environment."))
			default:
				presenter.screen.ShowSecretValue(string(environmentID), string(secretID), value)
			}
		})
	}()
}

// deleteSecret deletes a secret declaration after confirmation, listing the
// elements referencing it (ORG-011), and its values in the secret store
// (SEC-015).
func (presenter *Presenter) deleteSecret(id model.ULID) {
	if !presenter.writable() {
		return
	}
	declaration, api, isSecret := presenter.workspace.Declaration(id)
	if declaration == nil || !isSecret {
		return
	}
	var names []string
	for _, referencing := range presenter.workspace.Referencing(id) {
		names = append(names, presenter.elementLabel(referencing))
	}
	question := i18n.Tr("Delete the secret %1 and its values in all environments?", declaration.Name)
	if len(names) > 0 {
		question = i18n.Tr("The secret %1 is referenced by: %2. Delete it and its values anyway?", declaration.Name, strings.Join(names, ", "))
	}
	var addresses []secret.Address
	for _, address := range presenter.apiAddresses(api) {
		if address.Secret == id {
			addresses = append(addresses, address)
		}
	}
	workspace := presenter.workspace
	presenter.screen.Confirm(question, func(accepted bool) {
		if accepted && workspace == presenter.workspace {
			presenter.structural(func() (model.ULID, error) { return "", presenter.workspace.DeleteDeclaration(id) })
			presenter.deleteSecretValues(addresses)
		}
	})
}

// deleteSecretValues deletes values from the secret store in a goroutine
// (SEC-015).
func (presenter *Presenter) deleteSecretValues(addresses []secret.Address) {
	store := presenter.store
	if store == nil || len(addresses) == 0 {
		return
	}
	go func() {
		var failed error
		for _, address := range addresses {
			if err := store.Delete(context.Background(), address); err != nil {
				failed = err
			}
		}
		if failed != nil {
			presenter.screen.Dispatch(func() {
				presenter.screen.ShowMessage(i18n.Tr("Secret values could not be removed from the secret store: %1", failed))
			})
		}
	}()
}

// apiAddresses returns the addresses of all secret values of api.
func (presenter *Presenter) apiAddresses(api *model.API) []secret.Address {
	var addresses []secret.Address
	for _, environment := range api.AllEnvironments() {
		for _, declaration := range api.Secrets {
			addresses = append(addresses, secret.Address{Workspace: presenter.workspace.ID, API: api.ID, Environment: environment.ID, Secret: declaration.ID})
		}
	}
	return addresses
}

// secretAddress returns the address and label of the value of a secret in an
// environment of the same API.
func (presenter *Presenter) secretAddress(secretID, environmentID model.ULID) (secret.Address, secret.Label, bool) {
	if presenter.workspace == nil {
		return secret.Address{}, secret.Label{}, false
	}
	declaration, api, isSecret := presenter.workspace.Declaration(secretID)
	environment, owner := presenter.workspace.Environment(environmentID)
	if declaration == nil || !isSecret || environment == nil || owner != api {
		return secret.Address{}, secret.Label{}, false
	}
	environmentName := environment.Name
	if environment == api.BaseEnvironment {
		environmentName = i18n.Tr("Base environment")
	}
	address := secret.Address{Workspace: presenter.workspace.ID, API: api.ID, Environment: environment.ID, Secret: declaration.ID}
	label := secret.Label{Workspace: presenter.workspace.Name, API: api.Name, Environment: environmentName, Secret: declaration.Name}
	return address, label, true
}

// fetchSecrets reads the values at addresses from store.
func fetchSecrets(ctx context.Context, store secret.Store, workspace model.ULID, addresses []secret.Address) *fetchedSecrets {
	fetched := &fetchedSecrets{workspace: workspace, values: map[secret.Address]string{}, errs: map[secret.Address]error{}}
	for _, address := range addresses {
		if store == nil {
			fetched.errs[address] = secret.ErrUnavailable
			continue
		}
		value, found, err := store.Get(ctx, address)
		switch {
		case err != nil:
			fetched.errs[address] = err
		case found:
			fetched.values[address] = value
		}
	}
	return fetched
}

// assumedSecrets is the secret source of the editors, which never access the
// secret store: every secret is assumed to have a masked value.
func assumedSecrets(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
	return resolve.SecretMask, true, nil
}

// maskSecrets replaces every occurrence of the values in text, also in their
// encoded forms, by the mask, after replacing the keys of replacements by
// their values (SEC-012).
func maskSecrets(text string, values []string, replacements map[string]string) string {
	for sent, shown := range replacements {
		text = strings.ReplaceAll(text, sent, shown)
	}
	var forms []string
	for _, value := range values {
		if value == "" {
			continue
		}
		escaped, _ := json.Marshal(value)
		forms = append(forms, value, url.QueryEscape(value), url.PathEscape(value), template.EscapeJSON(value),
			strings.Trim(string(escaped), `"`), base64.StdEncoding.EncodeToString([]byte(value)))
	}
	// Longer forms first, so that a value contained in another is masked as
	// part of the longer one.
	sort.Slice(forms, func(left, right int) bool { return len(forms[left]) > len(forms[right]) })
	for _, form := range forms {
		if form != "" {
			text = strings.ReplaceAll(text, form, resolve.SecretMask)
		}
	}
	return text
}
