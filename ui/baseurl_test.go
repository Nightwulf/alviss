package ui

import (
	"testing"

	"nightwulf.org/alviss/model"
)

func TestLeaveBaseURL(t *testing.T) {
	leave := func(presenter *Presenter, id model.ULID) {
		presenter.Command(`{"command":"leave_base_url","id":"` + string(id) + `"}`)
	}

	t.Run("ENV-015/leaving the base URL field completes it for local and public hosts", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		dev := addEnvironment(t, presenter, api, "dev")
		staging := addEnvironment(t, presenter, api, "staging")
		cases := []struct {
			environment *model.Environment
			entered     string
			want        string
		}{
			{dev, "192.168.1.4:8100", "http://192.168.1.4:8100"},
			{staging, "staging.example.org", "https://staging.example.org"},
		}
		for _, test := range cases {
			environment, want := test.environment, test.want
			editEnvironment(presenter, environment.ID, environmentState{BaseURL: test.entered})
			leave(presenter, environment.ID)
			if got := environment.Values.Working().BaseURL; got != want {
				t.Errorf("base URL = %q, want %q", got, want)
			}
			if !environment.Values.Modified() {
				t.Error("the environment is not modified")
			}
			if shown := screen.baseURLs[len(screen.baseURLs)-1]; shown != (shownBaseURL{ID: string(environment.ID), BaseURL: want}) {
				t.Errorf("shown = %+v", shown)
			}
		}
	})

	t.Run("ENV-016/a base URL with another scheme is kept and marked", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		editEnvironment(presenter, api.BaseEnvironment.ID, environmentState{BaseURL: "ftp://host"})
		leave(presenter, api.BaseEnvironment.ID)
		if got := api.BaseEnvironment.Values.Working().BaseURL; got != "ftp://host" {
			t.Errorf("base URL = %q", got)
		}
		if shown := screen.baseURLs[len(screen.baseURLs)-1]; shown.BaseURL != "ftp://host" || shown.Problem != "The base URL must start with http:// or https://." {
			t.Errorf("shown = %+v", shown)
		}
	})

	t.Run("ENV-015/a base URL that needs no completion leaves the environment unmodified", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		leave(presenter, api.BaseEnvironment.ID)
		if api.BaseEnvironment.Values.Modified() {
			t.Error("leaving an empty field modified the environment")
		}
		if shown := screen.baseURLs[len(screen.baseURLs)-1]; shown != (shownBaseURL{ID: string(api.BaseEnvironment.ID)}) {
			t.Errorf("shown = %+v", shown)
		}
	})

	t.Run("ENV-015/leaving the field of an unknown environment or without workspace is ignored", func(t *testing.T) {
		presenter, screen := newTestPresenter(t)
		leave(presenter, "unknown")
		presenter, screen, _ = newOpenPresenter(t)
		leave(presenter, "unknown")
		if len(screen.baseURLs) != 0 {
			t.Errorf("shown = %+v", screen.baseURLs)
		}
	})
}

func TestStoredInvalidBaseURL(t *testing.T) {
	t.Run("ENV-017/HTTP-024/HTTP-025/a stored base URL without scheme loads unchanged, is marked and refuses sending", func(t *testing.T) {
		presenter, _, path := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "list")
		api := presenter.workspace.APIs[0]
		staging := addEnvironment(t, presenter, api, "staging")
		staging.Values.SetWorking(model.EnvironmentValues{BaseURL: "staging.example.org"})
		presenter.Command(`{"command":"save"}`)
		flush(t, presenter)
		before := readFile(t, path)
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(staging.ID) + `"}`)
		saved := presenter.Shutdown()

		presenter, screen := reopen(t, path, saved)
		api = presenter.workspace.APIs[0]
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		shown := screen.apis[len(screen.apis)-1].Environments[1]
		if shown.BaseURL != "staging.example.org" || shown.BaseURLProblem != "The base URL must start with http:// or https://." {
			t.Errorf("environment = %+v", shown)
		}
		if base := screen.apis[len(screen.apis)-1].Environments[0]; base.BaseURLProblem != "" {
			t.Errorf("base environment = %+v", base)
		}
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if view := screen.lastRequest(); !view.ComposedIncomplete {
			t.Errorf("editor = %+v", view)
		}
		presenter.Send(editorJSON("GET", "/items", ""))
		pump(t, screen, func() bool { return len(screen.responses) > 0 })
		want := "The request cannot be sent: The base URL staging.example.org of the environment staging is not an absolute http or https URL."
		if got := screen.responses[0].Error; got != want {
			t.Errorf("error = %q", got)
		}
		if complete := screen.composedComplete[len(screen.composedComplete)-1]; complete {
			t.Error("the composed URL is not marked as incomplete")
		}
		flush(t, presenter)
		if readFile(t, path) != before {
			t.Error("the stored base URL was changed")
		}
	})
}
