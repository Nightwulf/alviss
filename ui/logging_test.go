package ui

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
)

// echoKeyServer answers with the API key it receives and a fixed body part.
func echoKeyServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("X-Echo", request.Header.Get("X-Api-Key"))
		io.WriteString(writer, "body content "+request.Header.Get("X-Api-Key"))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestRequestLog(t *testing.T) {
	setup := func(t *testing.T) (*Presenter, *fakeScreen, string, *httptest.Server) {
		t.Helper()
		server := echoKeyServer(t)
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list orders")
		api := presenter.workspace.APIs[0]
		api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(),
			Auth: &model.Auth{Type: model.AuthAPIKey, Name: "X-Api-Key", Value: "k3y-v4lu3", In: "header"}})
		path := filepath.Join(t.TempDir(), "logs", logFileName)
		presenter.log.path = path
		return presenter, screen, path, server
	}
	send := func(t *testing.T, presenter *Presenter, screen *fakeScreen, address string) {
		t.Helper()
		shown := len(screen.responses)
		presenter.Send(editorJSON("GET", address, ""))
		pump(t, screen, func() bool { return len(screen.responses) > shown && presenter.cancel == nil })
	}

	t.Run("PRIV-003/without debug logging no request or response content appears in the log", func(t *testing.T) {
		presenter, screen, path, server := setup(t)
		send(t, presenter, screen, server.URL+"/secret-path")
		log := readFile(t, path)
		if !strings.Contains(log, `api=API request="list orders" environment="Base environment" method=GET`) || !strings.Contains(log, "status=200") || strings.Contains(log, "chain=") {
			t.Errorf("log:\n%s", log)
		}
		for _, content := range []string{"secret-path", "body content", "k3y-v4lu3", "X-Echo"} {
			if strings.Contains(log, content) {
				t.Errorf("the log contains %q:\n%s", content, log)
			}
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("log file mode = %v, %v", info, err)
		}
	})

	t.Run("PRIV-003/with debug logging the content is logged, masked", func(t *testing.T) {
		presenter, screen, path, server := setup(t)
		presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"system","vault_lock_minutes":15,"display_limit_mib":10,"log_level":"debug"}}`)
		send(t, presenter, screen, server.URL+"/secret-path")
		log := readFile(t, path)
		for _, content := range []string{"secret-path", "body content " + resolve.SecretMask, "X-Echo: " + resolve.SecretMask} {
			if !strings.Contains(log, content) {
				t.Errorf("the log lacks %q:\n%s", content, log)
			}
		}
		if strings.Contains(log, "k3y-v4lu3") {
			t.Errorf("the API key appears in the log:\n%s", log)
		}
		presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"system","vault_lock_minutes":15,"display_limit_mib":10,"log_level":"info"}}`)
		before := len(readFile(t, path))
		send(t, presenter, screen, server.URL+"/again")
		if added := readFile(t, path)[before:]; strings.Contains(added, "again") || !strings.Contains(added, "method=GET") {
			t.Errorf("after disabling debug logging:\n%s", added)
		}
	})

	t.Run("PRIV-003/requests of a chain run name the chain", func(t *testing.T) {
		server := bookingServer(t)
		fixture := newBookingChain(t, server)
		path := filepath.Join(t.TempDir(), logFileName)
		fixture.presenter.log.path = path
		fixture.run(t, "run_chain")
		if log := readFile(t, path); strings.Count(log, `chain=Booking`) != 3 || !strings.Contains(log, `request="hotel search"`) {
			t.Errorf("log:\n%s", log)
		}
	})

	t.Run("PRIV-003/a log file that cannot be written is skipped", func(t *testing.T) {
		presenter, screen, _, server := setup(t)
		directory := t.TempDir()
		blocker := filepath.Join(directory, "file")
		os.WriteFile(blocker, nil, 0o600)
		for _, path := range []string{filepath.Join(blocker, "inner", logFileName), directory} {
			presenter.log.path = path
			send(t, presenter, screen, server.URL+"/")
			if presenter.log.logger != nil {
				t.Errorf("%s was opened", path)
			}
		}
	})
}

func TestNetworkPolicy(t *testing.T) {
	t.Run("PRIV-001/working without sending requests produces no network connection", func(t *testing.T) {
		var connections atomic.Int32
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {}))
		server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				connections.Add(1)
			}
		}
		server.Start()
		defer server.Close()
		presenter, _, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: server.URL})
		staging := addEnvironment(t, presenter, api, "staging")
		for _, command := range []string{
			`{"command":"select","id":"` + string(requestID) + `"}`,
			`{"command":"select","id":"` + string(api.ID) + `"}`,
			`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(staging.ID) + `"}`,
			`{"command":"new_chain","name":"Booking","id":"` + string(api.ID) + `"}`,
			`{"command":"save"}`,
		} {
			presenter.Command(command)
		}
		presenter.EditorChanged(editorJSON("POST", "/orders", "{}"))
		flush(t, presenter)
		presenter, _ = reopen(t, path, presenter.Shutdown())
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if count := connections.Load(); count != 0 {
			t.Errorf("%d connections without sending", count)
		}
	})
}
