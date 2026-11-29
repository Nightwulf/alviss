package ui

import (
	"testing"

	"nightwulf.org/alviss/model"
)

func TestComposedURL(t *testing.T) {
	t.Run("HTTP-002/the composed URL follows the path and the active environment", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		requestID := addRequest(t, presenter, "Live")
		api := presenter.workspace.APIs[0]
		staging := addEnvironment(t, presenter, api, "staging")
		api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{BaseURL: "http://192.168.1.9:8080"})
		staging.Values.SetWorking(model.EnvironmentValues{BaseURL: "https://staging.example.org"})
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		presenter.EditorChanged(editorJSON("GET", "/live", ""))
		if got := screen.composed[len(screen.composed)-1]; got != "http://192.168.1.9:8080/live" {
			t.Errorf("composed = %q", got)
		}
		presenter.Command(`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"` + string(staging.ID) + `"}`)
		if got := screen.composed[len(screen.composed)-1]; got != "https://staging.example.org/live" {
			t.Errorf("composed after switching = %q", got)
		}
		if working := presenter.workspace.Request(requestID).Values.Working(); working.URL != "/live" {
			t.Errorf("the path changed: %q", working.URL)
		}
		presenter.Command(`{"command":"select","id":"` + string(requestID) + `"}`)
		if shown := screen.lastRequest(); shown.URL != "/live" || shown.ComposedURL != "https://staging.example.org/live" {
			t.Errorf("editor = %q, %q", shown.URL, shown.ComposedURL)
		}
	})
}
