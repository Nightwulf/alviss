package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"nightwulf.org/alviss/model"
)

// cookieServer sets the cookie session to the query parameter set and
// answers with the session cookie it receives; /redirect redirects to /.
func cookieServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path == "/redirect" {
			http.Redirect(writer, request, "/", http.StatusFound)
			return
		}
		if value := request.URL.Query().Get("set"); value != "" {
			http.SetCookie(writer, &http.Cookie{Name: "session", Value: value, Path: "/"})
		}
		if cookie, err := request.Cookie("session"); err == nil {
			io.WriteString(writer, cookie.Value)
		}
	}))
	t.Cleanup(server.Close)
	return server
}

func TestCookieJars(t *testing.T) {
	send := func(t *testing.T, presenter *Presenter, screen *fakeScreen, address string) string {
		t.Helper()
		shown := len(screen.responses)
		presenter.Send(editorJSON("GET", address, ""))
		pump(t, screen, func() bool { return len(screen.responses) > shown && presenter.cancel == nil })
		return screen.responses[len(screen.responses)-1].Body
	}

	t.Run("HTTP-016/cookies of one environment are never sent in another", func(t *testing.T) {
		server := cookieServer(t)
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "session")
		api := presenter.workspace.APIs[0]
		staging := addEnvironment(t, presenter, api, "staging")
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if body := send(t, presenter, screen, server.URL+"/?set=base"); body != "" {
			t.Errorf("first request received %q", body)
		}
		if body := send(t, presenter, screen, server.URL+"/"); body != "base" {
			t.Errorf("base environment received %q", body)
		}
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(staging.ID) + `"}`)
		if body := send(t, presenter, screen, server.URL+"/"); body != "" {
			t.Errorf("staging received the cookie of the base environment: %q", body)
		}
	})

	t.Run("HTTP-018/clearing the jar discards its cookies", func(t *testing.T) {
		server := cookieServer(t)
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "session")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		send(t, presenter, screen, server.URL+"/?set=s1")
		presenter.Command(`{"command":"clear_cookies","id":"` + string(api.ID) + `"}`)
		if body := send(t, presenter, screen, server.URL+"/"); body != "" || screen.messages[len(screen.messages)-1] != "The cookies of the API API in the base environment were discarded." {
			t.Errorf("after clearing: %q, messages %q", body, screen.messages)
		}
		presenter.Command(`{"command":"clear_cookies","id":"unknown"}`)
		closed, _ := newTestPresenter(t)
		closed.Command(`{"command":"clear_cookies","id":"unknown"}`)
	})

	t.Run("HTTP-017/without cookie handling no cookies are stored or sent", func(t *testing.T) {
		server := cookieServer(t)
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "session")
		api := presenter.workspace.APIs[0]
		settings := model.DefaultSettings()
		settings.Cookies = false
		api.Values.SetWorking(model.APIValues{Settings: settings})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		send(t, presenter, screen, server.URL+"/?set=s1")
		if body := send(t, presenter, screen, server.URL+"/"); body != "" {
			t.Errorf("a cookie was sent: %q", body)
		}
	})

	t.Run("HTTP-011/MET-006/the hops of a redirect are shown with the response", func(t *testing.T) {
		server := cookieServer(t)
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "redirect")
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		send(t, presenter, screen, server.URL+"/redirect")
		metrics := screen.responses[len(screen.responses)-1].Metrics
		if len(metrics.Hops) != 1 || metrics.Hops[0].Status != http.StatusFound || metrics.Hops[0].URL != server.URL+"/redirect" || metrics.Hops[0].Metrics == nil {
			t.Errorf("hops = %+v", metrics.Hops)
		}
	})
}

func TestConnectionSettings(t *testing.T) {
	t.Run("HTTP-010/HTTP-011/HTTP-015/HTTP-017/the settings of an API are shown and edited", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		if shown := screen.apis[len(screen.apis)-1].Settings; shown != toSettingsState(model.DefaultSettings()) {
			t.Errorf("settings = %+v", shown)
		}
		state, _ := json.Marshal(apiState{Settings: &settingsState{TimeoutMS: -5, FollowRedirects: false, MaxRedirects: -1, Cookies: false, Proxy: " http://proxy:3128 "}})
		presenter.Command(`{"command":"edit_api","id":"` + string(api.ID) + `","state":` + string(state) + `}`)
		if settings := api.Values.Working().Settings; settings != (model.Settings{Proxy: "http://proxy:3128"}) || !api.Values.Modified() {
			t.Errorf("settings = %+v", settings)
		}
	})

	t.Run("HTTP-012/HTTP-013/HTTP-014/the TLS settings of an environment are edited and the disabled verification is indicated", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		password, _ := presenter.workspace.AddSecret(api.ID, "key password")
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		if shown := screen.apis[len(screen.apis)-1].Environments[0].TLS; shown.Own || !shown.Verify {
			t.Errorf("TLS = %+v", shown)
		}
		edit := func(tls tlsState) {
			state, _ := json.Marshal(environmentState{TLS: &tls})
			presenter.Command(`{"command":"edit_environment","id":"` + string(api.BaseEnvironment.ID) + `","state":` + string(state) + `}`)
		}
		edit(tlsState{Verify: false, CAFiles: []string{" ca.pem ", ""}, CertFile: "client.pem", KeyFile: "client.key", KeyPasswordSecret: string(password.ID)})
		want := &model.TLS{CAFiles: []string{"ca.pem"}, ClientCert: &model.ClientCertificate{CertFile: "client.pem", KeyFile: "client.key",
			KeyPasswordSecret: &model.Reference{Name: "key password", ID: password.ID}}}
		if got := api.BaseEnvironment.Values.Working().TLS; got == nil || got.Verify || len(got.CAFiles) != 1 || *got.ClientCert.KeyPasswordSecret != *want.ClientCert.KeyPasswordSecret {
			t.Errorf("TLS = %+v", got)
		}
		if selector := screen.selectors[len(screen.selectors)-1]; !selector.Insecure {
			t.Error("the disabled verification is not indicated")
		}
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		if shown := screen.apis[len(screen.apis)-1].Environments[0].TLS; !shown.Own || shown.KeyPasswordSecret != string(password.ID) || shown.CertFile != "client.pem" {
			t.Errorf("TLS = %+v", shown)
		}
		edit(tlsState{Verify: true, CAFiles: []string{}, KeyFile: "client.key", KeyPasswordSecret: "unknown"})
		if got := api.BaseEnvironment.Values.Working().TLS; got == nil || got.ClientCert.KeyPasswordSecret != nil {
			t.Errorf("TLS with unknown secret = %+v", got)
		}
		edit(tlsState{Verify: true})
		if got, selector := api.BaseEnvironment.Values.Working().TLS, screen.selectors[len(screen.selectors)-1]; got != nil || selector.Insecure {
			t.Errorf("TLS without changes = %+v, insecure %v", got, selector.Insecure)
		}
	})
}
