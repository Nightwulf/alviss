package model

import (
	"errors"
	"reflect"
	"testing"
)

func TestEnvironments(t *testing.T) {
	t.Run("ENV-001/an API has any number of environments", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		for _, name := range []string{"dev", "staging", "production"} {
			if _, err := workspace.AddEnvironment(api.ID, name); err != nil {
				t.Fatal(err)
			}
		}
		if len(api.Environments) != 3 || api.Environments[2].Name != "production" || len(api.AllEnvironments()) != 4 {
			t.Errorf("environments = %+v", api.Environments)
		}
		if _, err := workspace.AddEnvironment(api.ID, "dev"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("AddEnvironment() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	t.Run("ENV-002/ENV-003/a value missing in the active environment is taken from the base environment", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		version := mustVariable(t, workspace, api, "version")
		host := mustVariable(t, workspace, api, "host")
		unset := mustVariable(t, workspace, api, "unset")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		setValues(api.BaseEnvironment, Value{Variable: Reference{ID: version.ID}, Value: "v1"}, Value{Variable: Reference{ID: host.ID}, Value: "base"})
		setValues(staging, Value{Variable: Reference{ID: host.ID}, Value: "staging"})
		if value, ok := api.VariableValue(version.ID, staging.ID); !ok || value != "v1" {
			t.Errorf("version = %q, %v, want the base value", value, ok)
		}
		if value, ok := api.VariableValue(host.ID, staging.ID); !ok || value != "staging" {
			t.Errorf("host = %q, %v, want the staging value", value, ok)
		}
		if value, ok := api.VariableValue(host.ID, api.BaseEnvironment.ID); !ok || value != "base" {
			t.Errorf("host in the base environment = %q, %v", value, ok)
		}
		if _, ok := api.VariableValue(unset.ID, staging.ID); ok {
			t.Error("a variable without value has a value")
		}
	})

	t.Run("ENV-003/an explicitly empty value is a value", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		variable := mustVariable(t, workspace, api, "token")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		setValues(api.BaseEnvironment, Value{Variable: Reference{ID: variable.ID}, Value: "base"})
		setValues(staging, Value{Variable: Reference{ID: variable.ID}, Value: ""})
		if value, ok := api.VariableValue(variable.ID, staging.ID); !ok || value != "" {
			t.Errorf("value = %q, %v, want the empty value", value, ok)
		}
	})

	t.Run("ENV-004/the base URL of an environment overrides the base environment", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		local, _ := workspace.AddEnvironment(api.ID, "local")
		api.BaseEnvironment.Values.SetWorking(EnvironmentValues{BaseURL: "https://api.example.org"})
		staging.Values.SetWorking(EnvironmentValues{BaseURL: "https://staging.example.org"})
		if baseURL := api.BaseURL(staging.ID); baseURL != "https://staging.example.org" {
			t.Errorf("staging base URL = %q", baseURL)
		}
		if baseURL := api.BaseURL(local.ID); baseURL != "https://api.example.org" {
			t.Errorf("local base URL = %q", baseURL)
		}
	})

	t.Run("ORG-012/variable names are unique within the API", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		first := mustAPI(t, workspace, "First")
		second := mustAPI(t, workspace, "Second")
		mustVariable(t, workspace, first, "token")
		if _, err := workspace.AddVariable(first.ID, "token"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("AddVariable() error = %v, want %v", err, ErrDuplicateName)
		}
		mustVariable(t, workspace, second, "token")
		if _, err := workspace.AddSecret(first.ID, "token"); err != nil {
			t.Errorf("a secret may share the name of a variable: %v", err)
		}
		other := mustVariable(t, workspace, first, "other")
		if err := workspace.RenameDeclaration(other.ID, "token"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("RenameDeclaration() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	t.Run("deleting a variable removes its values from all environments", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		kept := mustVariable(t, workspace, api, "kept")
		removed := mustVariable(t, workspace, api, "removed")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		values := []Value{{Variable: Reference{ID: kept.ID}, Value: "1"}, {Variable: Reference{ID: removed.ID}, Value: "2"}}
		setValues(staging, values...)
		mustSucceed(t, workspace.DeleteDeclaration(removed.ID))
		want := []Value{{Variable: Reference{ID: kept.ID}, Value: "1"}}
		if got := staging.Values.Saved().Values; !reflect.DeepEqual(got, want) || staging.Values.Modified() {
			t.Errorf("values = %+v, modified = %v", got, staging.Values.Modified())
		}
		if len(api.Variables) != 1 || workspace.Kind(removed.ID) != "" {
			t.Errorf("variables = %+v", api.Variables)
		}
	})

	t.Run("ORG-011/requests referencing a variable are found, its values are not", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		variable := mustVariable(t, workspace, api, "version")
		setValues(api.BaseEnvironment, Value{Variable: Reference{Name: "version", ID: variable.ID}, Value: "v1"})
		request := mustRequest(t, workspace, api.ID, "request")
		mustRequest(t, workspace, api.ID, "unrelated")
		setURL(request, "/{{env.version@"+string(variable.ID)+"}}/items")
		if referencing := workspace.Referencing(variable.ID); !reflect.DeepEqual(referencing, []ULID{request.ID}) {
			t.Errorf("Referencing() = %v, want %v", referencing, []ULID{request.ID})
		}
	})

	t.Run("ENV-014/the base environment cannot be deleted, all other environments can", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		if err := workspace.DeleteEnvironment(api.BaseEnvironment.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("DeleteEnvironment() error = %v", err)
		}
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		mustSucceed(t, workspace.RenameEnvironment(staging.ID, "test"))
		mustSucceed(t, workspace.DeleteEnvironment(staging.ID))
		if len(api.Environments) != 0 || api.BaseEnvironment == nil {
			t.Errorf("environments = %+v, base = %+v", api.Environments, api.BaseEnvironment)
		}
		if err := workspace.RenameEnvironment("01JDX3K7Q4N9V8R2T6W5Y1Z0AZ", "x"); !errors.Is(err, ErrNotFound) {
			t.Errorf("RenameEnvironment() of a missing environment error = %v", err)
		}
	})

	t.Run("ENV-013/the base environment is called Base environment until it is renamed like any other environment", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		if name := api.EnvironmentName(api.BaseEnvironment); name != DefaultBaseEnvironmentName || api.BaseEnvironment.Name != "" {
			t.Errorf("EnvironmentName() = %q, Name = %q", name, api.BaseEnvironment.Name)
		}
		mustSucceed(t, workspace.RenameEnvironment(api.BaseEnvironment.ID, "Defaults"))
		if name := api.EnvironmentName(api.BaseEnvironment); name != "Defaults" {
			t.Errorf("EnvironmentName() = %q", name)
		}
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		if name := api.EnvironmentName(staging); name != "staging" {
			t.Errorf("EnvironmentName(staging) = %q", name)
		}
	})

	t.Run("ENV-013/environment names are unique within an API, the base environment included", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		if _, err := workspace.AddEnvironment(api.ID, DefaultBaseEnvironmentName); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("AddEnvironment(%q) error = %v", DefaultBaseEnvironmentName, err)
		}
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		if err := workspace.RenameEnvironment(api.BaseEnvironment.ID, "staging"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("RenameEnvironment(base, staging) error = %v", err)
		}
		if err := workspace.RenameEnvironment(api.BaseEnvironment.ID, " "); !errors.Is(err, ErrEmptyName) {
			t.Errorf("RenameEnvironment(base, blank) error = %v", err)
		}
		mustSucceed(t, workspace.RenameEnvironment(api.BaseEnvironment.ID, "Defaults"))
		mustSucceed(t, workspace.RenameEnvironment(staging.ID, DefaultBaseEnvironmentName))
		mustSucceed(t, workspace.RenameEnvironment(api.BaseEnvironment.ID, "Defaults"))
	})
}

func TestHeaderInheritance(t *testing.T) {
	enabled := func(name, value string) Header { return Header{Name: name, Value: value, Enabled: true} }

	t.Run("HTTP-022/headers of API and groups apply to contained requests", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "application/json"), enabled("X-API", "1")}})
		outer := mustGroup(t, workspace, api.ID, "outer")
		outer.Values.SetWorking(GroupValues{Headers: []Header{enabled("X-Outer", "o")}})
		inner := mustGroup(t, workspace, outer.ID, "inner")
		request := mustRequest(t, workspace, inner.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("X-Own", "r")}, nil)
		want := []Header{enabled("Accept", "application/json"), enabled("X-API", "1"), enabled("X-Outer", "o"), enabled("X-Own", "r")}
		if !reflect.DeepEqual(headers, want) {
			t.Errorf("headers = %v, want %v", headers, want)
		}
		if inheritance.Headers[2].From != outer.ID || inheritance.Headers[0].From != api.ID {
			t.Errorf("sources = %+v", inheritance.Headers)
		}
	})

	t.Run("HTTP-022/the level closest to the request takes precedence, names compared case-insensitively", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "api"), enabled("X-Level", "api")}})
		group := mustGroup(t, workspace, api.ID, "group")
		group.Values.SetWorking(GroupValues{Headers: []Header{enabled("x-level", "group")}})
		request := mustRequest(t, workspace, group.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("ACCEPT", "request")}, nil)
		want := []Header{enabled("x-level", "group"), enabled("ACCEPT", "request")}
		if !reflect.DeepEqual(headers, want) {
			t.Errorf("headers = %v, want %v", headers, want)
		}
	})

	t.Run("HTTP-022/disabled headers neither apply nor override", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "api"), {Name: "X-Off", Value: "1"}}})
		request := mustRequest(t, workspace, api.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{{Name: "Accept", Value: "off"}}, nil)
		if want := []Header{enabled("Accept", "api")}; !reflect.DeepEqual(headers, want) {
			t.Errorf("headers = %v, want %v", headers, want)
		}
	})

	t.Run("HTTP-023/a request or group suppresses inherited headers", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "api"), enabled("X-Trace", "1"), enabled("X-Debug", "1")}})
		group := mustGroup(t, workspace, api.ID, "group")
		group.Values.SetWorking(GroupValues{SuppressHeaders: []string{"x-trace"}, Headers: []Header{enabled("X-Group", "g")}})
		request := mustRequest(t, workspace, group.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("X-Debug", "own")}, []string{"X-DEBUG", "x-group"})
		want := []Header{enabled("Accept", "api"), enabled("X-Debug", "own")}
		if !reflect.DeepEqual(headers, want) {
			t.Errorf("headers = %v, want %v", headers, want)
		}
	})
}

func TestEnvironmentHeaders(t *testing.T) {
	enabled := func(name, value string) Header { return Header{Name: name, Value: value, Enabled: true} }

	t.Run("ENV-010/ENV-011/the active environment replaces headers of the base environment", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		local, _ := workspace.AddEnvironment(api.ID, "local")
		api.BaseEnvironment.Values.SetWorking(EnvironmentValues{Headers: []Header{enabled("X-Tenant", "base"), enabled("X-Base", "1"), {Name: "X-Off", Value: "x"}}})
		staging.Values.SetWorking(EnvironmentValues{Headers: []Header{enabled("x-tenant", "staging"), enabled("X-Staging", "1")}})
		request := mustRequest(t, workspace, api.ID, "request")
		cases := map[ULID][]Header{
			staging.ID:             {enabled("X-Base", "1"), enabled("x-tenant", "staging"), enabled("X-Staging", "1")},
			local.ID:               {enabled("X-Tenant", "base"), enabled("X-Base", "1")},
			api.BaseEnvironment.ID: {enabled("X-Tenant", "base"), enabled("X-Base", "1")},
		}
		for active, want := range cases {
			inheritance, _ := workspace.InheritedIn(request.ID, active)
			if headers := EffectiveHeaders(inheritance.Headers, nil, nil); !reflect.DeepEqual(headers, want) {
				t.Errorf("headers in %s = %v, want %v", active, headers, want)
			}
		}
	})

	t.Run("ENV-012/API, group and request headers take precedence and environment headers can be suppressed", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		api.BaseEnvironment.Values.SetWorking(EnvironmentValues{Headers: []Header{enabled("Accept", "environment"), enabled("X-Env", "1"), enabled("X-Trace", "1")}})
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("accept", "api")}})
		group := mustGroup(t, workspace, api.ID, "group")
		group.Values.SetWorking(GroupValues{SuppressHeaders: []string{"x-trace"}})
		request := mustRequest(t, workspace, group.ID, "request")
		inheritance, _ := workspace.InheritedIn(request.ID, api.BaseEnvironment.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("X-Env", "request")}, nil)
		want := []Header{enabled("accept", "api"), enabled("X-Env", "request")}
		if !reflect.DeepEqual(headers, want) {
			t.Errorf("headers = %v, want %v", headers, want)
		}
		if inheritance.Headers[0].From != api.BaseEnvironment.ID {
			t.Errorf("source = %s, want the base environment", inheritance.Headers[0].From)
		}
	})
}

func mustVariable(t *testing.T, workspace *Workspace, api *API, name string) *Declaration {
	t.Helper()
	declaration, err := workspace.AddVariable(api.ID, name)
	if err != nil {
		t.Fatal(err)
	}
	return declaration
}

func setValues(environment *Environment, values ...Value) {
	environment.Values = NewTracked(EnvironmentValues{Values: values})
}
