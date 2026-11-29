package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

func TestEnvironmentCommandsIgnored(t *testing.T) {
	t.Run("ENV-006/WS-005/commands without workspace or for unknown elements change nothing", func(t *testing.T) {
		withoutWorkspace, screen := newTestPresenter(t)
		for _, command := range []string{
			`{"command":"delete_variable","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`,
			`{"command":"delete_environment","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`,
			`{"command":"edit_environment","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","state":{}}`,
			`{"command":"edit_api","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","state":{}}`,
		} {
			withoutWorkspace.Command(command)
		}
		presenter, openScreen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		api := presenter.workspace.APIs[0]
		for _, command := range []string{
			`{"command":"activate_environment","id":"` + string(api.ID) + `","environment":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`,
			`{"command":"delete_variable","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV"}`,
			`{"command":"delete_environment","id":"` + string(api.BaseEnvironment.ID) + `"}`,
			`{"command":"edit_environment","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","state":{}}`,
			`{"command":"edit_environment","id":"` + string(api.BaseEnvironment.ID) + `","state":"invalid"}`,
			`{"command":"edit_api","id":"01ARZ3NDEKTSV4RRFFQ69G5FAV","state":{}}`,
			`{"command":"edit_api","id":"` + string(api.ID) + `","state":"invalid"}`,
			`{"command":"preferences","state":"invalid"}`,
		} {
			presenter.Command(command)
		}
		if len(screen.questions) != 0 || len(openScreen.questions) != 0 || api.Values.Modified() || api.BaseEnvironment.Values.Modified() ||
			len(openScreen.appearances) != 0 {
			t.Errorf("questions = %v, %v, appearances = %v", screen.questions, openScreen.questions, openScreen.appearances)
		}
	})
}

func TestEditAPI(t *testing.T) {
	t.Run("WS-005/AUTH-002/edited API headers and authentication become working values", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		api := presenter.workspace.APIs[0]
		state, _ := json.Marshal(apiState{Headers: []editorRow{{Name: "X-API", Value: "1", Enabled: true}}, Auth: &authState{Type: model.AuthBearer, Token: "token"}})
		titles := len(screen.titles)
		presenter.Command(`{"command":"edit_api","id":"` + string(api.ID) + `","state":` + string(state) + `}`)
		values := api.Values.Working()
		if !api.Values.Modified() || len(values.Headers) != 1 || values.Auth == nil || values.Auth.Token != "token" || len(screen.titles) == titles {
			t.Errorf("values = %+v, titles = %v", values, screen.titles)
		}
		presenter.Command(`{"command":"select","id":"` + string(api.ID) + `"}`)
		if view := screen.apis[len(screen.apis)-1]; !strings.Contains(view.Auth.Applied, "Bearer") {
			t.Errorf("applied = %q", view.Auth.Applied)
		}
	})
}

func TestDeleteReferencedVariable(t *testing.T) {
	t.Run("ORG-011/an environment referencing the variable is named", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		api := presenter.workspace.APIs[0]
		presenter.Command(`{"command":"new_variable","id":"` + string(api.ID) + `","name":"host"}`)
		state, _ := json.Marshal(environmentState{BaseURL: "https://{{env.host}}"})
		presenter.Command(`{"command":"edit_environment","id":"` + string(api.BaseEnvironment.ID) + `","state":` + string(state) + `}`)
		presenter.Command(`{"command":"delete_variable","id":"` + string(api.Variables[0].ID) + `"}`)
		if len(screen.questions) != 1 || !strings.Contains(screen.questions[0], "the base environment of the API API") {
			t.Errorf("questions = %v", screen.questions)
		}
	})
}

func TestSettingsSaveError(t *testing.T) {
	t.Run("PLAT-009/settings that cannot be saved are reported", func(t *testing.T) {
		blocked := filepath.Join(t.TempDir(), "file")
		if err := os.WriteFile(blocked, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("XDG_CONFIG_HOME", blocked)
		presenter, screen := newTestPresenter(t)
		presenter.Command(`{"command":"preferences","state":{"appearance":"light","secret_store":"system","vault_lock_minutes":15}}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.HasPrefix(screen.messages[0], "The settings cannot be saved: ") {
			t.Errorf("messages = %v", screen.messages)
		}
	})
}

func TestEnvironmentValues(t *testing.T) {
	t.Run("ENV-003/the API editor shows variables and their values per environment", func(t *testing.T) {
		fixture := newEditorFixture(t)
		declaration, err := fixture.workspace.AddVariable(fixture.api.ID, "version")
		if err != nil {
			t.Fatal(err)
		}
		fixture.workspace.AddVariable(fixture.api.ID, "unset")
		fixture.environment.Values.SetWorking(model.EnvironmentValues{Values: []model.Value{{Variable: model.Reference{ID: declaration.ID}, Value: "v2"}}})
		view := apiView(fixture.api, fixture.refs)
		if len(view.Variables) != 2 || view.Variables[0].Name != "version" {
			t.Fatalf("variables = %+v", view.Variables)
		}
		var staging environmentView
		for _, entry := range view.Environments {
			if entry.ID == string(fixture.environment.ID) {
				staging = entry
			}
		}
		want := []valueRow{{Variable: string(declaration.ID), Name: "version", Set: true, Value: "v2"}, {Variable: string(fixture.api.Variables[1].ID), Name: "unset"}}
		if !reflect.DeepEqual(staging.Values, want) {
			t.Errorf("values = %+v", staging.Values)
		}
	})

	t.Run("ENV-003/edited values are changed, unset or kept in their order", func(t *testing.T) {
		fixture := newEditorFixture(t)
		first, _ := fixture.workspace.AddVariable(fixture.api.ID, "first")
		second, _ := fixture.workspace.AddVariable(fixture.api.ID, "second")
		third, _ := fixture.workspace.AddVariable(fixture.api.ID, "third")
		undeclared := model.ULID("01ARZ3NDEKTSV4RRFFQ69G5FAV")
		values := model.EnvironmentValues{Values: []model.Value{
			{Variable: model.Reference{ID: first.ID}, Value: "1"},
			{Variable: model.Reference{ID: undeclared}, Value: "gone"},
			{Variable: model.Reference{ID: second.ID}, Value: "2"},
			{Variable: model.Reference{ID: third.ID}, Value: "3"},
		}}
		applyEnvironment(&values, environmentState{Values: []valueRow{
			{Variable: string(first.ID), Set: true, Value: "one"},
			{Variable: string(undeclared), Set: true, Value: "changed"},
			{Variable: string(second.ID), Set: false},
		}}, fixture.api, false, fixture.refs)
		want := []model.Value{
			{Variable: model.Reference{ID: first.ID}, Value: "one"},
			{Variable: model.Reference{ID: undeclared}, Value: "gone"},
			{Variable: model.Reference{ID: third.ID}, Value: "3"},
		}
		if !reflect.DeepEqual(values.Values, want) {
			t.Errorf("values = %+v", values.Values)
		}
	})
}
