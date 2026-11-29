package ui

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
)

// failingStore is a secret store whose accesses fail with err. It can be
// checked and locked.
type failingStore struct {
	mutex    sync.Mutex
	err      error
	checkErr error
	locked   bool
}

func TestSecretStoreFailures(t *testing.T) {
	failure := errors.New("store broken")

	t.Run("SEC-010/a store that cannot be read is reported in the API editor", func(t *testing.T) {
		presenter, screen, api := newSecretAPI(t)
		presenter.store = &failingStore{err: failure}
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		pump(t, screen, func() bool {
			return len(screen.secretStates) > 0 && screen.secretStates[len(screen.secretStates)-1].Error != ""
		})
		if got := screen.secretStates[len(screen.secretStates)-1].Error; !strings.Contains(got, "store broken") {
			t.Errorf("error = %q", got)
		}
	})

	t.Run("SEC-010/storing and removing values report failures", func(t *testing.T) {
		presenter, screen, api := newSecretAPI(t)
		presenter.store = &failingStore{err: failure}
		address := `"id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `"`
		presenter.Command(`{"command":"set_secret",` + address + `,"value":"x"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		presenter.Command(`{"command":"clear_secret",` + address + `}`)
		pump(t, screen, func() bool { return len(screen.messages) > 1 })
		for _, message := range screen.messages {
			if !strings.HasPrefix(message, "The secret value cannot be stored: ") {
				t.Errorf("messages = %v", screen.messages)
			}
		}
	})

	t.Run("SEC-011/revealing reports a failing store and a missing value", func(t *testing.T) {
		presenter, screen, api := newSecretAPI(t)
		address := `"id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `"`
		presenter.Command(`{"command":"reveal_secret",` + address + `}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		presenter.store = &failingStore{err: failure}
		presenter.Command(`{"command":"reveal_secret",` + address + `}`)
		pump(t, screen, func() bool { return len(screen.messages) > 1 })
		if screen.messages[0] != "The secret has no value in this environment." || !strings.Contains(screen.messages[1], "store broken") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("SEC-015/values that cannot be removed are reported", func(t *testing.T) {
		presenter, screen, api := newSecretAPI(t)
		presenter.store = &failingStore{err: failure}
		screen.answer = true
		presenter.Command(`{"command":"delete_secret","id":"` + string(api.Secrets[0].ID) + `"}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.HasPrefix(screen.messages[0], "Secret values could not be removed from the secret store: ") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("SEC-014/without store secret values are unavailable when sending", func(t *testing.T) {
		presenter, screen, api := newSecretAPI(t)
		requestID := addRequest(t, presenter, "login")
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		presenter.store = nil
		presenter.Send(editorJSON("GET", "http://example.org/{{secret.password}}", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if view := screen.responses[0]; view.State != stateError || !strings.Contains(view.Error, "{{secret.password}}") {
			t.Errorf("view = %+v, api = %s", view, api.Name)
		}
	})
}

func TestSecretResultsAfterClosing(t *testing.T) {
	t.Run("SEC-010/SEC-011/results arriving after the workspace closed are dropped", func(t *testing.T) {
		presenter, screen, api := newSecretAPI(t)
		address := `"id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `"`
		for _, command := range []string{`{"command":"set_secret",` + address + `,"value":"x"}`, `{"command":"reveal_secret",` + address + `}`} {
			for len(screen.tasks) > 0 {
				(<-screen.tasks)()
			}
			presenter.Command(command)
			presenter.generation++
			(<-screen.tasks)()
		}
		if len(screen.messages) != 0 || len(screen.revealed) != 0 {
			t.Errorf("messages = %v, revealed = %v", screen.messages, screen.revealed)
		}
	})
}

func TestSecretCommandsIgnored(t *testing.T) {
	t.Run("SEC-010/ORG-011/commands for unknown, mismatched or non-secret elements change nothing", func(t *testing.T) {
		withoutWorkspace, screen := newTestPresenter(t)
		withoutWorkspace.Command(`{"command":"reveal_secret","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","environment":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`)
		withoutWorkspace.Command(`{"command":"delete_secret","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`)
		presenter, openScreen, api := newSecretAPI(t)
		other, _ := presenter.workspace.AddAPI("Other")
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"host"}`)
		presenter.Command(`{"command":"set_secret","id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(other.BaseEnvironment.ID) + `","value":"x"}`)
		presenter.Command(`{"command":"set_secret","id":"` + string(api.Variables[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `","value":"x"}`)
		presenter.Command(`{"command":"delete_secret","id":"` + string(api.Variables[0].ID) + `"}`)
		if len(screen.questions) != 0 || len(openScreen.questions) != 0 || len(openScreen.messages) != 0 {
			t.Errorf("questions = %v, messages = %v", openScreen.questions, openScreen.messages)
		}
	})

	t.Run("ORG-011/an element referencing the secret is named", func(t *testing.T) {
		presenter, screen, api := newSecretAPI(t)
		state := `{"base_url":"https://{{secret.password}}"}`
		presenter.Command(`{"command":"edit_environment","id":"` + string(api.BaseEnvironment.ID) + `","state":` + state + `}`)
		presenter.Command(`{"command":"delete_secret","id":"` + string(api.Secrets[0].ID) + `"}`)
		if len(screen.questions) != 1 || !strings.Contains(screen.questions[0], "is referenced by: the base environment of the API API") {
			t.Errorf("questions = %v", screen.questions)
		}
	})
}

func TestSecretStoreLifecycle(t *testing.T) {
	t.Run("SEC-006/a system store that cannot be reached is replaced by none", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		unreachable := &failingStore{checkErr: errors.New("no bus")}
		presenter.stores = func(string, secret.PasswordPrompt) secret.Store { return unreachable }
		presenter.openStore()
		pump(t, screen, func() bool { return presenter.store == nil })
		if !strings.Contains(presenter.storeProblem, "no bus") {
			t.Errorf("problem = %q", presenter.storeProblem)
		}
	})

	t.Run("SEC-006/a reachable store stays", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		reachable := &failingStore{}
		presenter.stores = func(string, secret.PasswordPrompt) secret.Store { return reachable }
		presenter.openStore()
		(<-screen.tasks)()
		if presenter.store != reachable {
			t.Errorf("store = %v", presenter.store)
		}
	})

	t.Run("SEC-006/without store factory no store is opened", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		presenter.stores = nil
		presenter.openStore()
		if presenter.store != nil {
			t.Errorf("store = %v", presenter.store)
		}
	})

	t.Run("SEC-004/the secret store of the system is used unless the vault is chosen", func(t *testing.T) {
		presenter, _ := newTestPresenter(t)
		presenter.settings.SecretStore = state.SecretStoreSystem
		if _, ok := presenter.settingsStore("workspace.json", nil).(*secret.SecretService); !ok {
			t.Error("the system store is not the Secret Service")
		}
	})

	t.Run("SEC-009/a lockable store is locked when the workspace closes", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		lockable := &failingStore{}
		presenter.store = lockable
		presenter.Command(`{"command":"close_workspace"}`)
		waitFor(t, func() bool {
			lockable.mutex.Lock()
			defer lockable.mutex.Unlock()
			return lockable.locked
		})
	})
}

func TestAskPassword(t *testing.T) {
	t.Run("SEC-008/a wrong master password is asked for again", func(t *testing.T) {
		presenter, screen := newTestPresenter(t)
		screen.password = "again"
		answered := make(chan string, 1)
		go func() {
			password, _ := presenter.askPassword(context.Background(), false, true)
			answered <- password
		}()
		(<-screen.tasks)()
		if password := <-answered; password != "again" || !strings.Contains(screen.passwordQuestions[0], "wrong") {
			t.Errorf("password = %q, questions = %v", password, screen.passwordQuestions)
		}
	})

	t.Run("SEC-008/asking ends when the access is cancelled", func(t *testing.T) {
		presenter, _ := newTestPresenter(t)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := presenter.askPassword(ctx, false, false); !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestSecretAddressesSorted(t *testing.T) {
	t.Run("SEC-012/the secrets a request needs are read in a fixed order", func(t *testing.T) {
		presenter, _, api := newSecretAPI(t)
		presenter.Command(`{"command":"new_secret","id":"` + string(api.ID) + `","name":"token"}`)
		request, _ := presenter.workspace.AddRequest(api.ID, "login")
		request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "http://example.org/{{secret.token}}/{{secret.password}}"})
		addresses := presenter.secretAddresses(request, api)
		if len(addresses) != 2 || addresses[0].String() > addresses[1].String() {
			t.Errorf("addresses = %v", addresses)
		}
	})
}

// Get implements secret.Store.
func (store *failingStore) Get(ctx context.Context, address secret.Address) (string, bool, error) {
	return "", false, store.err
}

// Set implements secret.Store.
func (store *failingStore) Set(ctx context.Context, address secret.Address, label secret.Label, value string) error {
	return store.err
}

// Delete implements secret.Store.
func (store *failingStore) Delete(ctx context.Context, address secret.Address) error {
	return store.err
}

// Check reports whether the store can be reached.
func (store *failingStore) Check(ctx context.Context) error {
	return store.checkErr
}

// Lock locks the store.
func (store *failingStore) Lock() {
	store.mutex.Lock()
	defer store.mutex.Unlock()
	store.locked = true
}

// newSecretAPI returns a presenter with one API declaring the secret
// "password".
func newSecretAPI(t *testing.T) (*Presenter, *fakeScreen, *model.API) {
	t.Helper()
	presenter, screen, _ := newOpenPresenter(t)
	presenter.Command(`{"command":"new_api","name":"API"}`)
	api := presenter.workspace.APIs[0]
	presenter.Command(`{"command":"new_secret","id":"` + string(api.ID) + `","name":"password"}`)
	return presenter, screen, api
}
