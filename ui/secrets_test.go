package ui

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/secret"
)

func TestSecrets(t *testing.T) {
	// newSecretPresenter returns a presenter with one API declaring the
	// secret "password" and one request selected.
	newSecretPresenter := func(t *testing.T) (*Presenter, *fakeScreen, string, *model.API, model.ULID) {
		presenter, screen, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "login")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_secret","id":"` + string(api.ID) + `","name":"password"}`)
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		return presenter, screen, path, api, requestID
	}
	setValue := func(t *testing.T, presenter *Presenter, screen *fakeScreen, api *model.API, environment model.ULID, value string) {
		t.Helper()
		before := len(screen.secretStates)
		presenter.Command(`{"command":"set_secret","id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(environment) + `","value":"` + value + `"}`)
		pump(t, screen, func() bool { return len(screen.secretStates) > before })
	}

	t.Run("SEC-001/SEC-002/secret values never reach the workspace file or the state file", func(t *testing.T) {
		presenter, screen, path, api, _ := newSecretPresenter(t)
		setValue(t, presenter, screen, api, api.BaseEnvironment.ID, "hunter2")
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		content := readFile(t, path)
		if strings.Contains(content, "hunter2") || !strings.Contains(content, `"name": "password"`) {
			t.Errorf("workspace file:\n%s", content)
		}
		if saved := encodeJSON(presenter.Shutdown()); strings.Contains(saved, "hunter2") {
			t.Errorf("state = %s", saved)
		}
	})

	t.Run("SEC-003/values are addressed per environment", func(t *testing.T) {
		presenter, screen, _, api, _ := newSecretPresenter(t)
		staging := addEnvironment(t, presenter, api, "staging")
		setValue(t, presenter, screen, api, staging.ID, "staging-value")
		value, found, _ := presenter.store.Get(context.Background(), secret.Address{
			Workspace: presenter.workspace.ID, API: api.ID, Environment: staging.ID, Secret: api.Secrets[0].ID})
		_, inBase, _ := presenter.store.Get(context.Background(), secret.Address{
			Workspace: presenter.workspace.ID, API: api.ID, Environment: api.BaseEnvironment.ID, Secret: api.Secrets[0].ID})
		if !found || value != "staging-value" || inBase {
			t.Errorf("staging = %q, %v; base set = %v", value, found, inBase)
		}
	})

	t.Run("SEC-012/secret values are resolved and masked in the effective request", func(t *testing.T) {
		var received string
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			received = request.Header.Get("X-Password") + " " + request.URL.RawQuery
		}))
		defer server.Close()
		presenter, screen, _, api, _ := newSecretPresenter(t)
		setValue(t, presenter, screen, api, api.BaseEnvironment.ID, "p@ss word")
		state := editorJSON("GET", server.URL+"/?pw={{secret.password}}", "")
		state = strings.Replace(state, `"headers":null`, `"headers":[{"name":"X-Password","value":"{{secret.password}}","enabled":true}]`, 1)
		presenter.Send(state)
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		effective := screen.responses[0].EffectiveRequest
		if received != "p@ss word pw=p%40ss+word" {
			t.Errorf("server received %q, error %q", received, screen.responses[0].Error)
		}
		if strings.Contains(effective, "p@ss") || strings.Contains(effective, "p%40ss") || !strings.Contains(effective, resolve.SecretMask) {
			t.Errorf("effective request:\n%s", effective)
		}
	})

	t.Run("SEC-014/a secret without value is refused and named", func(t *testing.T) {
		presenter, screen, _, _, _ := newSecretPresenter(t)
		presenter.Send(editorJSON("GET", "http://example.org/{{secret.password}}", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if response := screen.responses[0]; response.State != stateError || !strings.Contains(response.Error, "{{secret.password}}") {
			t.Errorf("response = %+v", response)
		}
	})

	t.Run("SEC-006/without secret store no values are accepted", func(t *testing.T) {
		presenter, screen, _, api, _ := newSecretPresenter(t)
		presenter.store = nil
		presenter.Command(`{"command":"set_secret","id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `","value":"x"}`)
		if len(screen.messages) != 1 || !strings.Contains(screen.messages[0], "No secret store") {
			t.Errorf("messages = %v", screen.messages)
		}
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		shown := screen.apis[len(screen.apis)-1]
		states := screen.secretStates[len(screen.secretStates)-1]
		if shown.SecretsAvailable || !strings.Contains(states.Error, "No secret store") {
			t.Errorf("API editor = %+v, states = %+v", shown, states)
		}
	})

	t.Run("SEC-010/SEC-011/values are shown as set only and revealed on request", func(t *testing.T) {
		presenter, screen, _, api, _ := newSecretPresenter(t)
		setValue(t, presenter, screen, api, api.BaseEnvironment.ID, "hunter2")
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		pump(t, screen, func() bool { return len(screen.secretStates) > 1 })
		states := screen.secretStates[len(screen.secretStates)-1]
		if !states.States[string(api.BaseEnvironment.ID)][string(api.Secrets[0].ID)] || strings.Contains(encodeJSON(screen.apis), "hunter2") {
			t.Errorf("states = %+v", states)
		}
		presenter.Command(`{"command":"reveal_secret","id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `"}`)
		pump(t, screen, func() bool { return len(screen.revealed) > 0 })
		if screen.revealed[0] != "hunter2" {
			t.Errorf("revealed = %v", screen.revealed)
		}
	})

	t.Run("SEC-015/deleting a secret, an environment or an API removes its values", func(t *testing.T) {
		presenter, screen, _, api, _ := newSecretPresenter(t)
		memory := presenter.store.(*secret.Memory)
		staging := addEnvironment(t, presenter, api, "staging")
		setValue(t, presenter, screen, api, api.BaseEnvironment.ID, "base")
		setValue(t, presenter, screen, api, staging.ID, "staging")
		screen.answer = true
		presenter.Command(`{"command":"delete_environment","id":"` + string(staging.ID) + `"}`)
		waitFor(t, func() bool { return memory.Len() == 1 })
		presenter.Command(`{"command":"new_secret","id":"` + string(api.ID) + `","name":"other"}`)
		setValue(t, presenter, screen, api, api.BaseEnvironment.ID, "base")
		presenter.Command(`{"command":"delete_secret","id":"` + string(api.Secrets[0].ID) + `"}`)
		waitFor(t, func() bool { return memory.Len() == 0 })
		presenter.Command(`{"command":"new_secret","id":"` + string(api.ID) + `","name":"third"}`)
		setValue(t, presenter, screen, api, api.BaseEnvironment.ID, "value")
		presenter.Command(`{"command":"delete","id":"` + string(api.ID) + `"}`)
		waitFor(t, func() bool { return memory.Len() == 0 })
	})

	t.Run("TPL-015/the editors never read secret values", func(t *testing.T) {
		presenter, screen, _, api, _ := newSecretPresenter(t)
		setValue(t, presenter, screen, api, api.BaseEnvironment.ID, "hunter2")
		hover := presenter.TemplateHover("{{secret.password}}", 3)
		if strings.Contains(hover, "hunter2") || !strings.Contains(hover, resolve.SecretMask) {
			t.Errorf("hover = %q", hover)
		}
	})
}

func TestVaultPresenter(t *testing.T) {
	t.Run("SEC-005/SEC-008/the vault asks for the master password and supplies secret values", func(t *testing.T) {
		var received string
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			received = request.Header.Get("X-Password")
		}))
		defer server.Close()
		path := filepath.Join(t.TempDir(), "workspace.json")
		presenter, screen := newTestPresenter(t)
		presenter.stores = func(path string, prompt secret.PasswordPrompt) secret.Store { return secret.NewVault(path, prompt, 0) }
		presenter.Command(`{"command":"new_workspace","path":"` + path + `"}`)
		pump(t, screen, func() bool { return presenter.lock != nil })
		requestID := addRequest(t, presenter, "login")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_secret","id":"` + string(api.ID) + `","name":"password"}`)
		screen.password = "master"
		before := len(screen.secretStates)
		presenter.Command(`{"command":"set_secret","id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `","value":"hunter2"}`)
		pump(t, screen, func() bool { return len(screen.secretStates) > before })
		if _, err := os.Stat(path + secret.VaultSuffix); err != nil || len(screen.passwordQuestions) != 1 {
			t.Fatalf("vault: %v, questions %v, messages %v", err, screen.passwordQuestions, screen.messages)
		}
		presenter.store.(*secret.Vault).Lock()
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		state := strings.Replace(editorJSON("GET", server.URL+"/", ""), `"headers":null`, `"headers":[{"name":"X-Password","value":"{{secret.password}}","enabled":true}]`, 1)
		presenter.Send(state)
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if received != "hunter2" || len(screen.passwordQuestions) != 2 {
			t.Errorf("server received %q, questions %v, error %q", received, screen.passwordQuestions, screen.responses[0].Error)
		}
	})

	t.Run("SEC-008/cancelling the master password refuses the request", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		presenter, screen := newTestPresenter(t)
		presenter.stores = func(path string, prompt secret.PasswordPrompt) secret.Store { return secret.NewVault(path, prompt, 0) }
		presenter.Command(`{"command":"new_workspace","path":"` + path + `"}`)
		pump(t, screen, func() bool { return presenter.lock != nil })
		addRequest(t, presenter, "login")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_secret","id":"` + string(api.ID) + `","name":"password"}`)
		screen.password = "master"
		before := len(screen.secretStates)
		presenter.Command(`{"command":"set_secret","id":"` + string(api.Secrets[0].ID) + `","environment":"` + string(api.BaseEnvironment.ID) + `","value":"hunter2"}`)
		pump(t, screen, func() bool { return len(screen.secretStates) > before })
		presenter.store.(*secret.Vault).Lock()
		screen.password = ""
		presenter.Send(editorJSON("GET", "http://example.org/{{secret.password}}", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		if response := screen.responses[0]; response.State != stateError || !strings.Contains(response.Error, "cancelled") {
			t.Errorf("response = %+v", response)
		}
	})
}

func TestMaskSecrets(t *testing.T) {
	t.Run("SEC-012/values are masked in all encoded forms", func(t *testing.T) {
		text := `GET /a%2Fb%3Fc?q=a%2Fb%3Fc HTTP/1.1` + "\r\n" + `X: a/b?c` + "\r\n\r\n" + `{"v":"a/b?c","w":"YS9iP2M="}`
		masked := maskSecrets(text, []string{"a/b?c", ""}, nil)
		if strings.Contains(masked, "a/b") || strings.Contains(masked, "a%2Fb") || strings.Contains(masked, "YS9iP2M=") {
			t.Errorf("masked = %q", masked)
		}
	})
}

// waitFor waits until condition holds, for results of goroutines that do
// not report back to the user interface.
func waitFor(t *testing.T, condition func() bool) {
	t.Helper()
	for range 1000 {
		if condition() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the condition was not reached")
}
