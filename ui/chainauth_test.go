package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"nightwulf.org/alviss/model"
)

// chainTokenServer answers /token with a configurable body and status and counts
// the calls; every other path echoes the method and the header
// Authorization.
type chainTokenServer struct {
	*httptest.Server
	mutex  sync.Mutex
	body   string
	status int
	calls  int
}

func newChainTokenServer(t *testing.T, body string) *chainTokenServer {
	t.Helper()
	server := &chainTokenServer{body: body, status: http.StatusOK}
	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		server.mutex.Lock()
		defer server.mutex.Unlock()
		if request.URL.Path == "/token" {
			server.calls++
			writer.WriteHeader(server.status)
			io.WriteString(writer, server.body)
			return
		}
		io.WriteString(writer, request.Method+" "+request.Header.Get("Authorization")+" "+request.Header.Get("X-Token")+" "+request.URL.RawQuery)
	}))
	t.Cleanup(server.Close)
	return server
}

func (server *chainTokenServer) set(body string, status int) {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	server.body, server.status = body, status
}

func (server *chainTokenServer) count() int {
	server.mutex.Lock()
	defer server.mutex.Unlock()
	return server.calls
}

// chainAuthFixture is an API with the chain Login of the request token and the
// request orders, which takes its authentication from Login.
type chainAuthFixture struct {
	presenter     *Presenter
	screen        *fakeScreen
	server        *chainTokenServer
	api           *model.API
	login         *model.Chain
	token, orders model.ULID
}

func newChainAuthFixture(t *testing.T, body string) *chainAuthFixture {
	t.Helper()
	server := newChainTokenServer(t, body)
	presenter, screen, _ := newOpenPresenter(t)
	token := addRequest(t, presenter, "token")
	orders := addRequest(t, presenter, "orders")
	api := presenter.workspace.APIs[0]
	api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: server.URL})
	presenter.workspace.Request(token).Values.SetWorking(model.RequestValues{Method: "POST", URL: "/token", Body: model.Body{Type: model.BodyNone}})
	presenter.Command(`{"command":"new_chain","name":"Login","id":"` + string(api.ID) + `"}`)
	login, _ := presenter.workspace.Chain(presenter.selected)
	presenter.Command(`{"command":"move","id":"` + string(token) + `","parent":"` + string(login.ID) + `","position":0}`)
	fixture := &chainAuthFixture{presenter: presenter, screen: screen, server: server, api: api, login: login, token: token, orders: orders}
	fixture.setAuth(&model.Auth{Type: model.AuthChain, Chain: login.ID, Source: model.DefaultChainSource, Apply: model.ApplyBearer})
	return fixture
}

func (fixture *chainAuthFixture) setAuth(authentication *model.Auth) {
	fixture.presenter.workspace.Request(fixture.orders).Values.SetWorking(model.RequestValues{Method: "GET", URL: "/orders",
		Body: model.Body{Type: model.BodyNone}, Auth: authentication})
}

// send sends orders and returns the response shown.
func (fixture *chainAuthFixture) send(t *testing.T) responseView {
	t.Helper()
	fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.orders) + `"}`)
	shown := len(fixture.screen.responses)
	fixture.presenter.Send(editorJSONWithAuth(fixture.presenter.workspace.Request(fixture.orders)))
	pump(t, fixture.screen, func() bool { return len(fixture.screen.responses) > shown && fixture.presenter.cancel == nil })
	return fixture.screen.responses[len(fixture.screen.responses)-1]
}

// editorJSONWithAuth returns the editor state of request with its stored
// values, as the bridge sends it.
func editorJSONWithAuth(request *model.Request) string {
	values := request.Values.Working()
	state := editorState{Method: values.Method, URL: values.URL, Body: bodyState{Type: model.BodyNone}}
	encoded, _ := json.Marshal(state)
	return string(encoded)
}

func TestChainAuthentication(t *testing.T) {
	const question = "Perform chain Login to sync data first?"

	t.Run("AUTH-020/without retained response the user is asked, and declining aborts the send operation", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"access_token": "T1", "expires_in": 60}`)
		fixture.screen.answer = false
		if response := fixture.send(t); response.State != stateCancelled || fixture.server.count() != 0 ||
			len(fixture.screen.questions) != 1 || fixture.screen.questions[0] != question {
			t.Errorf("response = %+v, questions = %q", response, fixture.screen.questions)
		}
	})

	t.Run("AUTH-019/AUTH-020/AUTH-023/after running the chain the token is used until its expiry", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"access_token": "T1", "expires_in": 60}`)
		fixture.screen.answer = true
		if response := fixture.send(t); response.Body != "GET Bearer T1  " || fixture.server.count() != 1 {
			t.Fatalf("first send: %q, token calls %d", response.Body, fixture.server.count())
		}
		if response := fixture.send(t); response.Body != "GET Bearer T1  " || fixture.server.count() != 1 || len(fixture.screen.questions) != 1 {
			t.Errorf("second send: %q, token calls %d, questions %q", response.Body, fixture.server.count(), fixture.screen.questions)
		}
		fixture.server.set(`{"access_token": "T2", "expires_in": 60}`, http.StatusOK)
		fixture.presenter.now = func() time.Time { return time.Now().Add(2 * time.Minute) }
		if response := fixture.send(t); response.Body != "GET Bearer T2  " || fixture.server.count() != 2 || len(fixture.screen.questions) != 2 {
			t.Errorf("after expiry: %q, token calls %d, questions %q", response.Body, fixture.server.count(), fixture.screen.questions)
		}
	})

	t.Run("AUTH-022/without determinable expiry the chain runs before every send without asking", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"access_token": "T1"}`)
		fixture.screen.answer = true
		fixture.send(t)
		for attempt := 2; attempt <= 3; attempt++ {
			if response := fixture.send(t); response.Body != "GET Bearer T1  " || fixture.server.count() != attempt || len(fixture.screen.questions) != 1 {
				t.Errorf("send %d: %q, token calls %d, questions %q", attempt, response.Body, fixture.server.count(), fixture.screen.questions)
			}
		}
	})

	t.Run("AUTH-015/the value is applied as header or query parameter", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"data": {"token": "T1"}, "expires_in": 60}`)
		fixture.screen.answer = true
		fixture.setAuth(&model.Auth{Type: model.AuthChain, Chain: fixture.login.ID, Source: "$.data.token", Apply: model.ApplyHeader, Name: "X-Token"})
		if response := fixture.send(t); response.Body != "GET  T1 " {
			t.Errorf("header: %q", response.Body)
		}
		fixture.setAuth(&model.Auth{Type: model.AuthChain, Chain: fixture.login.ID, Source: "$.data.token", Apply: model.ApplyQuery, Name: "token"})
		if response := fixture.send(t); response.Body != "GET   token=T1" {
			t.Errorf("query: %q", response.Body)
		}
	})

	t.Run("AUTH-015/a chain that is missing, empty, failing or itself authenticated by a chain refuses the send operation", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"access_token": "T1"}`)
		fixture.screen.answer = true
		expect := func(want string) {
			t.Helper()
			if response := fixture.send(t); response.State != stateError || !strings.Contains(response.Error, want) {
				t.Errorf("response = %+v, want %q", response, want)
			}
		}
		fixture.server.set(`{"error": "denied"}`, http.StatusUnauthorized)
		expect("The chain Login failed at token with the status 401.")
		fixture.server.set(`{"token": "T1"}`, http.StatusOK)
		expect("The path $.access_token selects no value in the response.")
		fixture.server.Close()
		expect("The chain Login failed at token: ")
		token := fixture.presenter.workspace.Request(fixture.token)
		values := token.Values.Working()
		values.Auth = &model.Auth{Type: model.AuthChain, Chain: fixture.login.ID, Apply: model.ApplyBearer}
		token.Values.SetWorking(values)
		expect("The chain Login cannot be used for authentication, because its request token takes its authentication from a chain itself.")
		fixture.presenter.Command(`{"command":"delete","id":"` + referenceID(fixture.login.ID, fixture.token) + `"}`)
		expect("The chain Login contains no requests.")
		fixture.setAuth(&model.Auth{Type: model.AuthChain, Chain: "01JDX3K7Q4N9V8R2T6W5Y1Z0AB", Apply: model.ApplyBearer})
		expect("The chain of the authentication does not exist in the API")
	})

	t.Run("AUTH-020/HTTP-026/a chain with invalid actions or a declined warning refuses the send operation", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"access_token": "T1"}`)
		fixture.screen.answer = true
		values := fixture.presenter.workspace.Request(fixture.token).Values.Working()
		values.WarnBeforeExecute = true
		fixture.presenter.workspace.Request(fixture.token).Values.SetWorking(values)
		answers := []bool{true, false}
		fixture.screen.answers = answers
		if response := fixture.send(t); response.State != stateCancelled || fixture.server.count() != 0 {
			t.Errorf("declined warning: %+v", response)
		}
		fixture.screen.answers = []bool{true, true}
		if response := fixture.send(t); response.Body != "GET Bearer T1  " || fixture.server.count() != 1 {
			t.Errorf("confirmed warning: %+v", response)
		}
		fixture.screen.answers = nil
		fixture.login.Values.SetWorking(model.ChainValues{Actions: []model.Action{{ID: "01JDX3K7Q4N9V8R2T6W5Y1Z0AB", From: fixture.orders, To: fixture.token}}})
		if response := fixture.send(t); response.State != stateError || !strings.Contains(response.Error, "The chain Login has invalid actions.") {
			t.Errorf("invalid actions: %+v", response)
		}
	})

	t.Run("AUTH-020/a cancelled send operation is cancelled while the user is asked", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"access_token": "T1"}`)
		fixture.screen.answer = true
		fixture.screen.onConfirm = fixture.presenter.Cancel
		if response := fixture.send(t); response.State != stateCancelled || fixture.server.count() != 0 {
			t.Errorf("response = %+v", response)
		}
	})

	t.Run("AUTH-019/without retained responses the user is asked", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{"access_token": "T1", "expires_in": 60}`)
		fixture.presenter.responses = nil
		fixture.screen.answer = true
		if response := fixture.send(t); response.Body != "GET Bearer T1  " || len(fixture.screen.questions) != 1 {
			t.Errorf("response = %q, questions = %q", response.Body, fixture.screen.questions)
		}
	})
}

func TestChainAuthenticationInRuns(t *testing.T) {
	newRun := func(t *testing.T, body string) (*chainAuthFixture, *chainPresenter) {
		t.Helper()
		fixture := newChainAuthFixture(t, body)
		fixture.presenter.Command(`{"command":"new_chain","name":"Orders","id":"` + string(fixture.api.ID) + `"}`)
		chain, _ := fixture.presenter.workspace.Chain(fixture.presenter.selected)
		fixture.presenter.Command(`{"command":"move","id":"` + string(fixture.orders) + `","parent":"` + string(chain.ID) + `","position":0}`)
		return fixture, &chainPresenter{presenter: fixture.presenter, screen: fixture.screen, api: fixture.api, chain: chain}
	}

	t.Run("AUTH-015/a request of a run takes its token from the chain of its authentication", func(t *testing.T) {
		fixture, orders := newRun(t, `{"access_token": "T1", "expires_in": 60}`)
		fixture.screen.answer = true
		run := orders.run(t, "run_chain")
		if states(run) != "done" || run.views[0].view.Body != "GET Bearer T1  " {
			t.Errorf("states = %s, body %q", states(run), run.views[0].view.Body)
		}
	})

	t.Run("AUTH-020/a declined question, a failing chain or cancelling stops the run", func(t *testing.T) {
		fixture, orders := newRun(t, `{"access_token": "T1", "expires_in": 60}`)
		fixture.screen.answer = false
		if run := orders.run(t, "run_chain"); run.entries[0].Reason != "The request was not confirmed." {
			t.Errorf("declined: %+v", run.entries)
		}
		fixture.screen.answer = true
		fixture.server.set(`{}`, http.StatusInternalServerError)
		if run := orders.run(t, "run_chain"); run.entries[0].Reason != "The chain Login failed at token with the status 500." {
			t.Errorf("failing: %+v", run.entries)
		}
		fixture.screen.onConfirm = fixture.presenter.Cancel
		if run := orders.run(t, "run_chain"); run.entries[0].Reason != "The run was cancelled." {
			t.Errorf("cancelled: %+v", run.entries)
		}
	})
}

func TestChainAuthenticationEditor(t *testing.T) {
	t.Run("AUTH-015/the authentication editor offers the chains of the API and stores the configuration", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{}`)
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.orders) + `"}`)
		shown := fixture.screen.lastRequest().Auth
		if shown.Type != model.AuthChain || shown.Chain != string(fixture.login.ID) || len(shown.Chains) != 1 || shown.Chains[0].Name != "Login" ||
			shown.Applied != "Applied: Value from the chain Login, defined here" {
			t.Errorf("auth = %+v", shown)
		}
		cases := map[string]model.Auth{
			`{"type":"chain","chain":"` + string(fixture.login.ID) + `","source":" ","apply":"header","name":"X-Token"}`: {Type: model.AuthChain, Chain: fixture.login.ID,
				Source: model.DefaultChainSource, Apply: model.ApplyHeader, Name: "X-Token"},
			`{"type":"chain","chain":"` + string(fixture.login.ID) + `","source":"$.t","apply":"cookie","name":"x"}`: {Type: model.AuthChain, Chain: fixture.login.ID,
				Source: "$.t", Apply: model.ApplyBearer},
		}
		for state, want := range cases {
			fixture.presenter.EditorChanged(`{"method":"GET","url":"/orders","body":{"type":"none"},"auth":` + state + `}`)
			if got := fixture.presenter.workspace.Request(fixture.orders).Values.Working().Auth; !reflect.DeepEqual(*got, want) {
				t.Errorf("%s: auth = %+v", state, got)
			}
		}
	})

	t.Run("AUTH-015/the API offers the chains for its authentication and describes it", func(t *testing.T) {
		fixture := newChainAuthFixture(t, `{}`)
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.DefaultSettings(), Auth: &model.Auth{Type: model.AuthChain, Chain: fixture.login.ID, Apply: model.ApplyBearer}})
		fixture.presenter.Command(`{"command":"select","id":"` + string(fixture.api.ID) + `"}`)
		shown := fixture.screen.apis[len(fixture.screen.apis)-1].Auth
		if len(shown.Chains) != 1 || shown.Applied != "Applied: Value from the chain Login" {
			t.Errorf("auth = %+v", shown)
		}
	})
}
