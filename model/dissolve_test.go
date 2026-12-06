package model

import (
	"reflect"
	"testing"
)

// dissolveFixture is an API with nested groups whose requests inherit
// authentication and headers in all combinations.
type dissolveFixture struct {
	workspace *Workspace
	api       *API
	staging   *Environment
}

func newDissolveFixture(t *testing.T) *dissolveFixture {
	t.Helper()
	workspace, err := NewWorkspace("test")
	if err != nil {
		t.Fatal(err)
	}
	api, _ := workspace.AddAPI("Shop")
	staging, _ := workspace.AddEnvironment(api.ID, "staging")
	api.Values.SetWorking(APIValues{Auth: &Auth{Type: AuthBearer, Token: "api"},
		Headers: []Header{{Name: "X-Api", Value: "api", Enabled: true}, {Name: "X-Outer", Value: "api", Enabled: true}}})
	api.BaseEnvironment.Values.SetWorking(EnvironmentValues{Headers: []Header{{Name: "X-Env", Value: "base", Enabled: true}}})
	staging.Values.SetWorking(EnvironmentValues{Headers: []Header{{Name: "X-Env", Value: "staging", Enabled: true}}})

	add := func(parent ULID, name string, values RequestValues) {
		request, err := workspace.AddRequest(parent, name)
		if err != nil {
			t.Fatal(err)
		}
		values.Method = "GET"
		request.Values.SetWorking(values)
	}
	add(api.ID, "first", RequestValues{})
	outer := mustGroup(t, workspace, api.ID, "outer")
	outer.Values.SetWorking(GroupValues{Auth: &Auth{Type: AuthBasic, Username: "outer", ExtraParams: []Header{{Name: "p", Value: "1"}}},
		Headers:         []Header{{Name: "X-Outer", Value: "outer", Enabled: true}, {Name: "X-Disabled", Value: "outer"}},
		SuppressHeaders: []string{"X-Api"}})
	add(outer.ID, "plain", RequestValues{})
	add(outer.ID, "own", RequestValues{Auth: &Auth{Type: AuthAPIKey, Name: "key"}, Headers: []Header{{Name: "x-outer", Value: "own", Enabled: true}}})
	// Nested groups exist only in files of schema version 1 and in imports,
	// so they are built directly.
	inner := mustGroup(t, workspace, outer.ID, "inner")
	inner.Values.SetWorking(GroupValues{Auth: &Auth{Type: AuthNone},
		Headers:         []Header{{Name: "X-Api", Value: "inner", Enabled: true}, {Name: "X-Inner", Value: "inner", Enabled: true}},
		SuppressHeaders: []string{"X-Env", "X-Outer"}})
	add(inner.ID, "deep", RequestValues{SuppressHeaders: []string{"X-Inner"}})
	deepest := mustGroup(t, workspace, inner.ID, "deepest")
	deepest.Values.SetWorking(GroupValues{})
	add(deepest.ID, "deepest request", RequestValues{})
	empty := mustGroup(t, workspace, api.ID, "empty")
	empty.Values.SetWorking(GroupValues{})
	add(api.ID, "last", RequestValues{})
	return &dissolveFixture{workspace: workspace, api: api, staging: staging}
}

// sent describes how a request is sent in an environment.
type sent struct {
	Auth    *Auth
	Headers []Header
}

func (fixture *dissolveFixture) sending() map[string]sent {
	result := map[string]sent{}
	walkItems(fixture.api.Items, func(item Item) {
		request, ok := item.(*Request)
		if !ok {
			return
		}
		for _, environment := range []*Environment{fixture.api.BaseEnvironment, fixture.staging} {
			inheritance, _ := fixture.workspace.InheritedIn(request.ID, environment.ID)
			values := request.Values.Working()
			auth, _ := EffectiveAuth(inheritance, values.Auth, request.ID)
			result[request.Name+" in "+environment.Name] = sent{Auth: auth, Headers: EffectiveHeaders(inheritance.Headers, values.Headers, values.SuppressHeaders)}
		}
	})
	return result
}

func TestDissolveGroups(t *testing.T) {
	t.Run("ORG-016/the requests of all groups lie directly in the API in tree order", func(t *testing.T) {
		fixture := newDissolveFixture(t)
		fixture.api.DissolveGroups()
		var names []string
		for _, item := range fixture.api.Items {
			request, ok := item.(*Request)
			if !ok {
				t.Fatalf("%s is no request", item.ItemName())
			}
			names = append(names, request.Name)
		}
		if want := []string{"first", "plain", "own", "deep", "deepest request", "last"}; !reflect.DeepEqual(names, want) {
			t.Errorf("items = %v", names)
		}
	})

	t.Run("ORG-016/every request is sent with the same authentication and headers in every environment", func(t *testing.T) {
		fixture := newDissolveFixture(t)
		before := fixture.sending()
		fixture.api.DissolveGroups()
		after := fixture.sending()
		if len(after) != len(before) {
			t.Fatalf("%d requests sent after, %d before", len(after), len(before))
		}
		for name, want := range before {
			got := after[name]
			if !reflect.DeepEqual(got.Auth, want.Auth) {
				t.Errorf("%s: auth = %+v, want %+v", name, got.Auth, want.Auth)
			}
			if !sameHeaders(got.Headers, want.Headers) {
				t.Errorf("%s: headers = %+v, want %+v", name, got.Headers, want.Headers)
			}
		}
	})

	t.Run("ORG-016/inherited settings are transferred, own settings kept", func(t *testing.T) {
		fixture := newDissolveFixture(t)
		fixture.api.DissolveGroups()
		values := func(name string) RequestValues {
			for _, item := range fixture.api.Items {
				if item.ItemName() == name {
					return item.(*Request).Values.Working()
				}
			}
			t.Fatalf("no request %s", name)
			return RequestValues{}
		}
		plain := values("plain")
		if plain.Auth == nil || plain.Auth.Type != AuthBasic || plain.Auth.Username != "outer" ||
			!reflect.DeepEqual(plain.Headers, []Header{{Name: "X-Outer", Value: "outer", Enabled: true}}) ||
			!reflect.DeepEqual(plain.SuppressHeaders, []string{"X-Api"}) {
			t.Errorf("plain = %+v", plain)
		}
		if own := values("own"); own.Auth.Type != AuthAPIKey || len(own.Headers) != 1 || own.Headers[0].Value != "own" {
			t.Errorf("own = %+v", own)
		}
		if deep := values("deep"); deep.Auth == nil || deep.Auth.Type != AuthNone ||
			!reflect.DeepEqual(deep.Headers, []Header{{Name: "X-Api", Value: "inner", Enabled: true}}) {
			t.Errorf("deep = %+v", deep)
		}
		if first, last := values("first"), values("last"); first.Auth != nil || last.Auth != nil || len(first.Headers) != 0 {
			t.Errorf("requests outside groups changed: %+v, %+v", first, last)
		}
	})

	t.Run("ORG-016/the authentication is copied, not shared", func(t *testing.T) {
		fixture := newDissolveFixture(t)
		outer := fixture.api.Items[1].(*Group).Values.Working().Auth
		fixture.api.DissolveGroups()
		plain := fixture.api.Items[1].(*Request).Values.Working().Auth
		if plain == outer || &plain.ExtraParams[0] == &outer.ExtraParams[0] {
			t.Error("the request shares the authentication of the group")
		}
	})

	t.Run("ORG-016/saved and working values are converted separately", func(t *testing.T) {
		fixture := newDissolveFixture(t)
		fixture.workspace.Commit()
		outer := fixture.api.Items[1].(*Group)
		values := outer.Values.Working()
		values.Auth = &Auth{Type: AuthBearer, Token: "edited"}
		outer.Values.SetWorking(values)
		fixture.api.DissolveGroups()
		plain := fixture.api.Items[1].(*Request)
		if saved, working := plain.Values.Saved().Auth, plain.Values.Working().Auth; saved.Type != AuthBasic || working.Token != "edited" || !plain.Modified() {
			t.Errorf("saved %+v, working %+v", saved, working)
		}
	})
}

// sameHeaders reports whether both lists hold the same headers, ignoring the
// order between different names.
func sameHeaders(left, right []Header) bool {
	if len(left) != len(right) {
		return false
	}
	count := map[Header]int{}
	for _, header := range left {
		count[header]++
	}
	for _, header := range right {
		count[header]--
	}
	for _, value := range count {
		if value != 0 {
			return false
		}
	}
	return true
}
