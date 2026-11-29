package ui

import (
	"reflect"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
)

// editorFixture is a workspace with an API, a named environment and a
// request.
type editorFixture struct {
	workspace   *model.Workspace
	api         *model.API
	environment *model.Environment
	request     *model.Request
	refs        *resolve.References
}

func TestApplyEditor(t *testing.T) {
	t.Run("HTTP-004/multipart parts are stored with text values and file paths", func(t *testing.T) {
		fixture := newEditorFixture(t)
		values := model.RequestValues{Body: model.Body{Type: model.BodyMultipart, Parts: []model.Part{{Name: "old", Kind: model.PartText, Value: "kept"}}}}
		applyEditor(&values, editorState{Method: "POST", Body: bodyState{Type: model.BodyMultipart, Parts: []partRow{
			{Name: "note", Kind: "unknown", Value: "kept", Enabled: true},
			{Name: "upload", Kind: model.PartFile, Value: "files/a.bin", ContentType: "image/png", Enabled: true},
		}}}, fixture.refs)
		want := []model.Part{
			{Name: "note", Kind: model.PartText, Value: "kept", Enabled: true},
			{Name: "upload", Kind: model.PartFile, Path: "files/a.bin", ContentType: "image/png", Enabled: true},
		}
		if !reflect.DeepEqual(values.Body.Parts, want) {
			t.Errorf("parts = %+v", values.Body.Parts)
		}
	})

	t.Run("HTTP-004/form fields keep the stored form of unchanged values", func(t *testing.T) {
		fixture := newEditorFixture(t)
		values := model.RequestValues{Body: model.Body{Type: model.BodyFormURLEncoded, Fields: []model.Header{{Name: "a", Value: "1", Enabled: true}}}}
		applyEditor(&values, editorState{Body: bodyState{Type: model.BodyFormURLEncoded, Fields: []editorRow{{Name: "a", Value: "1", Enabled: true}}}}, fixture.refs)
		if !reflect.DeepEqual(values.Body.Fields, []model.Header{{Name: "a", Value: "1", Enabled: true}}) {
			t.Errorf("fields = %+v", values.Body.Fields)
		}
	})

	t.Run("AUTH-002/the authentication of the editor is stored", func(t *testing.T) {
		fixture := newEditorFixture(t)
		var values model.RequestValues
		applyEditor(&values, editorState{Auth: &authState{Type: model.AuthBearer, Token: "token"}}, fixture.refs)
		if values.Auth == nil || values.Auth.Type != model.AuthBearer || values.Auth.Token != "token" {
			t.Errorf("auth = %+v", values.Auth)
		}
	})
}

func TestApplyGroup(t *testing.T) {
	t.Run("AUTH-002/the authentication of a group is stored", func(t *testing.T) {
		fixture := newEditorFixture(t)
		var values model.GroupValues
		applyGroup(&values, groupState{Auth: &authState{Type: model.AuthBasic, Username: "user"}}, fixture.refs)
		if values.Auth == nil || values.Auth.Type != model.AuthBasic || values.Auth.Username != "user" {
			t.Errorf("auth = %+v", values.Auth)
		}
	})
}

func TestEditorView(t *testing.T) {
	t.Run("HTTP-004/multipart parts are shown with file paths, a missing body type as none", func(t *testing.T) {
		fixture := newEditorFixture(t)
		fixture.request.Values.SetWorking(model.RequestValues{Body: model.Body{Parts: []model.Part{
			{Name: "note", Kind: model.PartText, Value: "text"},
			{Name: "upload", Kind: model.PartFile, Path: "a.bin"},
		}}})
		view := editorView(fixture.workspace, fixture.request, fixture.refs)
		want := []partRow{{Name: "note", Kind: model.PartText, Value: "text"}, {Name: "upload", Kind: model.PartFile, Value: "a.bin"}}
		if view.Body.Type != model.BodyNone || !reflect.DeepEqual(view.Body.Parts, want) {
			t.Errorf("body = %+v", view.Body)
		}
	})
}

func TestInheritedRows(t *testing.T) {
	t.Run("HTTP-023/suppressed names that are not inherited are listed once", func(t *testing.T) {
		fixture := newEditorFixture(t)
		rows := inheritedRows(fixture.workspace, nil, []string{"X-Trace", "x-trace"}, fixture.refs)
		if !reflect.DeepEqual(rows, []inheritedRow{{Name: "X-Trace"}}) {
			t.Errorf("rows = %+v", rows)
		}
	})

	t.Run("ENV-010/headers of a named environment name it as their source", func(t *testing.T) {
		fixture := newEditorFixture(t)
		if label := sourceLabel(fixture.workspace, fixture.environment.ID); label != "Environment staging" {
			t.Errorf("label = %q", label)
		}
	})
}

func newEditorFixture(t *testing.T) *editorFixture {
	t.Helper()
	workspace, err := model.NewWorkspace("editor")
	if err != nil {
		t.Fatal(err)
	}
	api, err := workspace.AddAPI("API")
	if err != nil {
		t.Fatal(err)
	}
	environment, err := workspace.AddEnvironment(api.ID, "staging")
	if err != nil {
		t.Fatal(err)
	}
	request, err := workspace.AddRequest(api.ID, "request")
	if err != nil {
		t.Fatal(err)
	}
	return &editorFixture{workspace: workspace, api: api, environment: environment, request: request,
		refs: resolve.NewReferences(workspace, api, api.BaseEnvironment, nil)}
}
