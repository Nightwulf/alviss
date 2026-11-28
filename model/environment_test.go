package model

import (
	"errors"
	"reflect"
	"testing"
)

func TestEnvironments(test *testing.T) {
	test.Run("ENV-001/an API has any number of environments", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		for _, name := range []string{"dev", "staging", "production"} {
			if _, err := workspace.AddEnvironment(api.ID, name); err != nil {
				test.Fatal(err)
			}
		}
		if len(api.Environments) != 3 || api.Environments[2].Name != "production" || len(api.AllEnvironments()) != 4 {
			test.Errorf("environments = %+v", api.Environments)
		}
		if _, err := workspace.AddEnvironment(api.ID, "dev"); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("AddEnvironment() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	test.Run("ENV-002/ENV-003/a value missing in the active environment is taken from the base environment", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		version := mustVariable(test, workspace, api, "version")
		host := mustVariable(test, workspace, api, "host")
		unset := mustVariable(test, workspace, api, "unset")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		setValues(api.BaseEnvironment, Value{Variable: Reference{ID: version.ID}, Value: "v1"}, Value{Variable: Reference{ID: host.ID}, Value: "base"})
		setValues(staging, Value{Variable: Reference{ID: host.ID}, Value: "staging"})
		if value, ok := api.VariableValue(version.ID, staging.ID); !ok || value != "v1" {
			test.Errorf("version = %q, %v, want the base value", value, ok)
		}
		if value, ok := api.VariableValue(host.ID, staging.ID); !ok || value != "staging" {
			test.Errorf("host = %q, %v, want the staging value", value, ok)
		}
		if value, ok := api.VariableValue(host.ID, api.BaseEnvironment.ID); !ok || value != "base" {
			test.Errorf("host in the base environment = %q, %v", value, ok)
		}
		if _, ok := api.VariableValue(unset.ID, staging.ID); ok {
			test.Error("a variable without value has a value")
		}
	})

	test.Run("ENV-003/an explicitly empty value is a value", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		variable := mustVariable(test, workspace, api, "token")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		setValues(api.BaseEnvironment, Value{Variable: Reference{ID: variable.ID}, Value: "base"})
		setValues(staging, Value{Variable: Reference{ID: variable.ID}, Value: ""})
		if value, ok := api.VariableValue(variable.ID, staging.ID); !ok || value != "" {
			test.Errorf("value = %q, %v, want the empty value", value, ok)
		}
	})

	test.Run("ENV-004/the base URL of an environment overrides the base environment", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		local, _ := workspace.AddEnvironment(api.ID, "local")
		api.BaseEnvironment.Values.SetWorking(EnvironmentValues{BaseURL: "https://api.example.org"})
		staging.Values.SetWorking(EnvironmentValues{BaseURL: "https://staging.example.org"})
		if baseURL := api.BaseURL(staging.ID); baseURL != "https://staging.example.org" {
			test.Errorf("staging base URL = %q", baseURL)
		}
		if baseURL := api.BaseURL(local.ID); baseURL != "https://api.example.org" {
			test.Errorf("local base URL = %q", baseURL)
		}
	})

	test.Run("ORG-012/variable names are unique within the API", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		first := mustAPI(test, workspace, "First")
		second := mustAPI(test, workspace, "Second")
		mustVariable(test, workspace, first, "token")
		if _, err := workspace.AddVariable(first.ID, "token"); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("AddVariable() error = %v, want %v", err, ErrDuplicateName)
		}
		mustVariable(test, workspace, second, "token")
		if _, err := workspace.AddSecret(first.ID, "token"); err != nil {
			test.Errorf("a secret may share the name of a variable: %v", err)
		}
		other := mustVariable(test, workspace, first, "other")
		if err := workspace.RenameDeclaration(other.ID, "token"); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("RenameDeclaration() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	test.Run("deleting a variable removes its values from all environments", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		kept := mustVariable(test, workspace, api, "kept")
		removed := mustVariable(test, workspace, api, "removed")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		values := []Value{{Variable: Reference{ID: kept.ID}, Value: "1"}, {Variable: Reference{ID: removed.ID}, Value: "2"}}
		setValues(staging, values...)
		mustSucceed(test, workspace.DeleteDeclaration(removed.ID))
		want := []Value{{Variable: Reference{ID: kept.ID}, Value: "1"}}
		if got := staging.Values.Saved().Values; !reflect.DeepEqual(got, want) || staging.Values.Modified() {
			test.Errorf("values = %+v, modified = %v", got, staging.Values.Modified())
		}
		if len(api.Variables) != 1 || workspace.Kind(removed.ID) != "" {
			test.Errorf("variables = %+v", api.Variables)
		}
	})

	test.Run("ORG-011/requests referencing a variable are found, its values are not", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		variable := mustVariable(test, workspace, api, "version")
		setValues(api.BaseEnvironment, Value{Variable: Reference{Name: "version", ID: variable.ID}, Value: "v1"})
		request := mustRequest(test, workspace, api.ID, "request")
		mustRequest(test, workspace, api.ID, "unrelated")
		setURL(request, "/{{env.version@"+string(variable.ID)+"}}/items")
		if referencing := workspace.Referencing(variable.ID); !reflect.DeepEqual(referencing, []ULID{request.ID}) {
			test.Errorf("Referencing() = %v, want %v", referencing, []ULID{request.ID})
		}
	})

	test.Run("the base environment cannot be renamed or deleted", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		if err := workspace.DeleteEnvironment(api.BaseEnvironment.ID); !errors.Is(err, ErrNotFound) {
			test.Errorf("DeleteEnvironment() error = %v", err)
		}
		if err := workspace.RenameEnvironment(api.BaseEnvironment.ID, "x"); !errors.Is(err, ErrNotFound) {
			test.Errorf("RenameEnvironment() error = %v", err)
		}
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		mustSucceed(test, workspace.RenameEnvironment(staging.ID, "test"))
		mustSucceed(test, workspace.DeleteEnvironment(staging.ID))
		if len(api.Environments) != 0 {
			test.Errorf("environments = %+v", api.Environments)
		}
	})
}

func TestHeaderInheritance(test *testing.T) {
	enabled := func(name, value string) Header { return Header{Name: name, Value: value, Enabled: true} }

	test.Run("HTTP-022/headers of API and groups apply to contained requests", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "application/json"), enabled("X-API", "1")}})
		outer := mustGroup(test, workspace, api.ID, "outer")
		outer.Values.SetWorking(GroupValues{Headers: []Header{enabled("X-Outer", "o")}})
		inner := mustGroup(test, workspace, outer.ID, "inner")
		request := mustRequest(test, workspace, inner.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("X-Own", "r")}, nil)
		want := []Header{enabled("Accept", "application/json"), enabled("X-API", "1"), enabled("X-Outer", "o"), enabled("X-Own", "r")}
		if !reflect.DeepEqual(headers, want) {
			test.Errorf("headers = %v, want %v", headers, want)
		}
		if inheritance.Headers[2].From != outer.ID || inheritance.Headers[0].From != api.ID {
			test.Errorf("sources = %+v", inheritance.Headers)
		}
	})

	test.Run("HTTP-022/the level closest to the request takes precedence, names compared case-insensitively", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "api"), enabled("X-Level", "api")}})
		group := mustGroup(test, workspace, api.ID, "group")
		group.Values.SetWorking(GroupValues{Headers: []Header{enabled("x-level", "group")}})
		request := mustRequest(test, workspace, group.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("ACCEPT", "request")}, nil)
		want := []Header{enabled("x-level", "group"), enabled("ACCEPT", "request")}
		if !reflect.DeepEqual(headers, want) {
			test.Errorf("headers = %v, want %v", headers, want)
		}
	})

	test.Run("HTTP-022/disabled headers neither apply nor override", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "api"), {Name: "X-Off", Value: "1"}}})
		request := mustRequest(test, workspace, api.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{{Name: "Accept", Value: "off"}}, nil)
		if want := []Header{enabled("Accept", "api")}; !reflect.DeepEqual(headers, want) {
			test.Errorf("headers = %v, want %v", headers, want)
		}
	})

	test.Run("HTTP-023/a request or group suppresses inherited headers", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("Accept", "api"), enabled("X-Trace", "1"), enabled("X-Debug", "1")}})
		group := mustGroup(test, workspace, api.ID, "group")
		group.Values.SetWorking(GroupValues{SuppressHeaders: []string{"x-trace"}, Headers: []Header{enabled("X-Group", "g")}})
		request := mustRequest(test, workspace, group.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("X-Debug", "own")}, []string{"X-DEBUG", "x-group"})
		want := []Header{enabled("Accept", "api"), enabled("X-Debug", "own")}
		if !reflect.DeepEqual(headers, want) {
			test.Errorf("headers = %v, want %v", headers, want)
		}
	})
}

func TestEnvironmentHeaders(test *testing.T) {
	enabled := func(name, value string) Header { return Header{Name: name, Value: value, Enabled: true} }

	test.Run("ENV-010/ENV-011/the active environment replaces headers of the base environment", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		local, _ := workspace.AddEnvironment(api.ID, "local")
		api.BaseEnvironment.Values.SetWorking(EnvironmentValues{Headers: []Header{enabled("X-Tenant", "base"), enabled("X-Base", "1"), {Name: "X-Off", Value: "x"}}})
		staging.Values.SetWorking(EnvironmentValues{Headers: []Header{enabled("x-tenant", "staging"), enabled("X-Staging", "1")}})
		request := mustRequest(test, workspace, api.ID, "request")
		cases := map[ULID][]Header{
			staging.ID:             {enabled("X-Base", "1"), enabled("x-tenant", "staging"), enabled("X-Staging", "1")},
			local.ID:               {enabled("X-Tenant", "base"), enabled("X-Base", "1")},
			api.BaseEnvironment.ID: {enabled("X-Tenant", "base"), enabled("X-Base", "1")},
		}
		for active, want := range cases {
			inheritance, _ := workspace.InheritedIn(request.ID, active)
			if headers := EffectiveHeaders(inheritance.Headers, nil, nil); !reflect.DeepEqual(headers, want) {
				test.Errorf("headers in %s = %v, want %v", active, headers, want)
			}
		}
	})

	test.Run("ENV-012/API, group and request headers take precedence and environment headers can be suppressed", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		api.BaseEnvironment.Values.SetWorking(EnvironmentValues{Headers: []Header{enabled("Accept", "environment"), enabled("X-Env", "1"), enabled("X-Trace", "1")}})
		api.Values.SetWorking(APIValues{Headers: []Header{enabled("accept", "api")}})
		group := mustGroup(test, workspace, api.ID, "group")
		group.Values.SetWorking(GroupValues{SuppressHeaders: []string{"x-trace"}})
		request := mustRequest(test, workspace, group.ID, "request")
		inheritance, _ := workspace.InheritedIn(request.ID, api.BaseEnvironment.ID)
		headers := EffectiveHeaders(inheritance.Headers, []Header{enabled("X-Env", "request")}, nil)
		want := []Header{enabled("accept", "api"), enabled("X-Env", "request")}
		if !reflect.DeepEqual(headers, want) {
			test.Errorf("headers = %v, want %v", headers, want)
		}
		if inheritance.Headers[0].From != api.BaseEnvironment.ID {
			test.Errorf("source = %s, want the base environment", inheritance.Headers[0].From)
		}
	})
}

func mustVariable(test *testing.T, workspace *Workspace, api *API, name string) *Declaration {
	test.Helper()
	declaration, err := workspace.AddVariable(api.ID, name)
	if err != nil {
		test.Fatal(err)
	}
	return declaration
}

func setValues(environment *Environment, values ...Value) {
	environment.Values = NewTracked(EnvironmentValues{Values: values})
}
