package resolve

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
)

// referenceFixture is a workspace with two APIs. The API "Shop" declares the
// variable "host" and the secret "password", has the environment "staging"
// and a group holding the request "login" with the extraction "token". The
// API "Billing" holds the request "invoice" with the extraction "number".
type referenceFixture struct {
	workspace  *model.Workspace
	shop       *model.API
	billing    *model.API
	staging    *model.Environment
	host       *model.Declaration
	password   *model.Declaration
	login      *model.Request
	token      model.ULID
	invoice    *model.Request
	number     model.ULID
	secretErr  error
	secretSeen map[model.ULID]string
}

func TestLookup(t *testing.T) {
	fixture := newReferenceFixture(t)
	refs := fixture.references(fixture.shop.BaseEnvironment)

	t.Run("TPL-010/names in display form are resolved to identifiers", func(t *testing.T) {
		cases := []struct {
			namespace string
			names     []string
			want      []model.ULID
		}{
			{template.Env, []string{"host"}, []model.ULID{fixture.host.ID}},
			{template.Secret, []string{"password"}, []model.ULID{fixture.password.ID}},
			{template.Ref, []string{"login", "token"}, []model.ULID{fixture.login.ID, fixture.token}},
			{template.Ref, []string{"Billing", "invoice", "number"}, []model.ULID{fixture.billing.ID, fixture.invoice.ID, fixture.number}},
		}
		for _, entry := range cases {
			if ids, ok := refs.Lookup(entry.namespace, entry.names); !ok || !reflect.DeepEqual(ids, entry.want) {
				t.Errorf("Lookup(%s, %v) = %v, %v", entry.namespace, entry.names, ids, ok)
			}
		}
	})

	t.Run("TPL-010/unknown names are not resolved", func(t *testing.T) {
		cases := []struct {
			namespace string
			names     []string
		}{
			{template.Env, []string{"nope"}},
			{template.Env, []string{"host", "more"}},
			{template.Ref, []string{"Nowhere", "invoice", "number"}},
			{template.Ref, []string{"login"}},
			{template.Ref, []string{"missing", "token"}},
			{template.Ref, []string{"login", "missing"}},
			{"other", []string{"host"}},
		}
		for _, entry := range cases {
			if ids, ok := refs.Lookup(entry.namespace, entry.names); ok {
				t.Errorf("Lookup(%s, %v) = %v", entry.namespace, entry.names, ids)
			}
		}
	})
}

func TestForms(t *testing.T) {
	fixture := newReferenceFixture(t)
	refs := fixture.references(fixture.shop.BaseEnvironment)
	stored := "https://{{env.host@" + string(fixture.host.ID) + "}}/"

	t.Run("TPL-010/stored templates are shown with current names", func(t *testing.T) {
		if got := refs.Display(stored); got != "https://{{env.host}}/" {
			t.Errorf("Display() = %q", got)
		}
	})

	t.Run("TPL-010/an unchanged template keeps its stored form, a changed one is looked up", func(t *testing.T) {
		if got := refs.Store("https://{{env.host}}/", stored); got != stored {
			t.Errorf("unchanged: Store() = %q", got)
		}
		if got := refs.Store("http://{{env.host}}/", stored); got != "http://{{env.host@"+string(fixture.host.ID)+"}}/" {
			t.Errorf("changed: Store() = %q", got)
		}
	})

	t.Run("TPL-010/the first previous template with the same display form is kept", func(t *testing.T) {
		if got := refs.StoreAny("https://{{env.host}}/", []string{"other", stored}); got != stored {
			t.Errorf("StoreAny() = %q", got)
		}
		if got := refs.StoreAny("{{env.host}}", []string{"other"}); got != "{{env.host@"+string(fixture.host.ID)+"}}" {
			t.Errorf("new: StoreAny() = %q", got)
		}
	})
}

func TestValue(t *testing.T) {
	t.Run("ENV-003/a variable is resolved from the active environment, then from the base environment", func(t *testing.T) {
		fixture := newReferenceFixture(t)
		fixture.shop.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{Values: []model.Value{{Variable: model.Reference{ID: fixture.host.ID}, Value: "base.example"}}})
		staging := fixture.references(fixture.staging)
		if value, err := staging.Value(expression(t, "{{env.host}}")); err != nil || value.Value != "base.example" || value.Source != "the base environment" {
			t.Errorf("from base: Value() = %+v, %v", value, err)
		}
		fixture.staging.Values.SetWorking(model.EnvironmentValues{Values: []model.Value{{Variable: model.Reference{ID: fixture.host.ID}, Value: "staging.example"}}})
		if value, err := staging.Value(expression(t, "{{env.host}}")); err != nil || value.Value != "staging.example" || value.Source != "the environment staging" {
			t.Errorf("from staging: Value() = %+v, %v", value, err)
		}
	})

	t.Run("TPL-009/a variable without value names the environments looked in", func(t *testing.T) {
		fixture := newReferenceFixture(t)
		if _, err := fixture.references(fixture.staging).Value(expression(t, "{{env.host}}")); err == nil ||
			err.Error() != "{{env.host}} has no value in the environment staging or in the base environment." {
			t.Errorf("staging: error = %v", err)
		}
		if _, err := fixture.references(nil).Value(expression(t, "{{env.host}}")); err == nil ||
			err.Error() != "{{env.host}} has no value in the base environment." {
			t.Errorf("base: error = %v", err)
		}
	})

	t.Run("SEC-003/a secret is resolved from the active environment, then from the base environment", func(t *testing.T) {
		fixture := newReferenceFixture(t)
		fixture.secretSeen[fixture.shop.BaseEnvironment.ID] = "hunter2"
		value, err := fixture.references(fixture.staging).Value(expression(t, "{{secret.password}}"))
		if err != nil || value.Value != "hunter2" || !value.Secret || value.Source != "the base environment" {
			t.Errorf("Value() = %+v, %v", value, err)
		}
		delete(fixture.secretSeen, fixture.shop.BaseEnvironment.ID)
		if _, err := fixture.references(fixture.staging).Value(expression(t, "{{secret.password}}")); err == nil ||
			!strings.Contains(err.Error(), "has no value") {
			t.Errorf("without value: error = %v", err)
		}
	})

	t.Run("SEC-006/a secret store that fails is reported", func(t *testing.T) {
		fixture := newReferenceFixture(t)
		fixture.secretErr = errors.New("locked")
		if _, err := fixture.references(nil).Value(expression(t, "{{secret.password}}")); err == nil ||
			err.Error() != "{{secret.password}} cannot be resolved: locked" {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("TPL-009/references to nothing that exists are reported", func(t *testing.T) {
		fixture := newReferenceFixture(t)
		refs := fixture.references(nil)
		billingVariable, _ := fixture.workspace.AddVariable(fixture.billing.ID, "other")
		for _, text := range []string{
			"{{env.nope}}",
			"{{env.other@" + string(billingVariable.ID) + "}}",
			"{{secret.other@" + string(billingVariable.ID) + "}}",
			"{{ref.login@" + string(fixture.login.ID) + ".missing@01JDX3K7Q4N9V8R2T6W5Y1Z0AZ}}",
			"{{ref.invoice@" + string(fixture.invoice.ID) + ".number@" + string(fixture.number) + "}}",
			"{{ref.Gone@01JDX3K7Q4N9V8R2T6W5Y1Z0AY.invoice@" + string(fixture.invoice.ID) + ".number@" + string(fixture.number) + "}}",
		} {
			if _, err := refs.Value(expression(t, text)); err == nil || !strings.Contains(err.Error(), "refers to nothing that exists in the API Shop") {
				t.Errorf("%s: error = %v", text, err)
			}
		}
	})

	t.Run("TPL-009/references to extractions are recognized but not resolved yet", func(t *testing.T) {
		fixture := newReferenceFixture(t)
		refs := fixture.references(nil)
		for _, text := range []string{
			"{{ref.login.token}}",
			"{{ref.login@" + string(fixture.login.ID) + ".token@" + string(fixture.token) + "}}",
			"{{ref.Billing@" + string(fixture.billing.ID) + ".invoice@" + string(fixture.invoice.ID) + ".number@" + string(fixture.number) + "}}",
		} {
			_, err := refs.Value(expression(t, text))
			var unsupported *UnsupportedError
			if !errors.As(err, &unsupported) || !strings.Contains(unsupported.Error(), "chained requests are not supported yet") {
				t.Errorf("%s: error = %v", text, err)
			}
		}
	})
}

func TestCandidates(t *testing.T) {
	fixture := newReferenceFixture(t)
	refs := fixture.references(nil)

	t.Run("TPL-016/namespaces and names are offered for the segments typed", func(t *testing.T) {
		cases := map[string][]Candidate{
			"":                    {{Name: "env"}, {Name: "secret"}, {Name: "ref"}},
			"env":                 {{Name: "host", Final: true}},
			"secret":              {{Name: "password", Final: true}},
			"ref":                 {{Name: "login"}, {Name: "Billing"}},
			"ref.login":           {{Name: "token", Final: true}},
			"ref.Billing":         {{Name: "invoice"}},
			"ref.Billing.invoice": {{Name: "number", Final: true}},
			"ref.Nowhere":         nil,
			"ref.Billing.missing": nil,
			"ref.Nowhere.invoice": nil,
			"other.x.y.z":         nil,
		}
		for typed, want := range cases {
			var segments []string
			if typed != "" {
				segments = strings.Split(typed, ".")
			}
			if got := refs.Candidates(segments); !reflect.DeepEqual(got, want) {
				t.Errorf("Candidates(%q) = %+v, want %+v", typed, got, want)
			}
		}
	})
}

func newReferenceFixture(t *testing.T) *referenceFixture {
	t.Helper()
	workspace, err := model.NewWorkspace("references")
	if err != nil {
		t.Fatal(err)
	}
	fixture := &referenceFixture{workspace: workspace, secretSeen: map[model.ULID]string{}}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	fixture.shop, err = workspace.AddAPI("Shop")
	must(err)
	fixture.billing, err = workspace.AddAPI("Billing")
	must(err)
	fixture.staging, err = workspace.AddEnvironment(fixture.shop.ID, "staging")
	must(err)
	fixture.host, err = workspace.AddVariable(fixture.shop.ID, "host")
	must(err)
	fixture.password, err = workspace.AddSecret(fixture.shop.ID, "password")
	must(err)
	group, err := workspace.AddGroup(fixture.shop.ID, "auth")
	must(err)
	fixture.login, err = workspace.AddRequest(group.ID, "login")
	must(err)
	fixture.token, err = model.NewULID()
	must(err)
	fixture.login.Values.SetWorking(model.RequestValues{Extractions: []model.Extraction{{ID: fixture.token, Name: "token"}}})
	fixture.invoice, err = workspace.AddRequest(fixture.billing.ID, "invoice")
	must(err)
	fixture.number, err = model.NewULID()
	must(err)
	fixture.invoice.Values.SetWorking(model.RequestValues{Extractions: []model.Extraction{{ID: fixture.number, Name: "number"}}})
	return fixture
}

// references returns the references in the context of the API "Shop" and
// environment.
func (fixture *referenceFixture) references(environment *model.Environment) *References {
	return NewReferences(fixture.workspace, fixture.shop, environment, func(api *model.API, environment *model.Environment, secret *model.Declaration) (string, bool, error) {
		value, found := fixture.secretSeen[environment.ID]
		return value, found, fixture.secretErr
	})
}

// expression returns the only expression of text.
func expression(t *testing.T, text string) *template.Expression {
	t.Helper()
	parsed, errs := template.Scan(text)
	if len(errs) > 0 || len(parsed.Expressions()) != 1 {
		t.Fatalf("Scan(%q) = %v", text, errs)
	}
	return parsed.Expressions()[0]
}

func TestRenamedBaseEnvironmentLabel(t *testing.T) {
	t.Run("ENV-013/messages name a renamed base environment by its name", func(t *testing.T) {
		fixture := newSendFixture(t)
		staging := fixture.environment(t, "staging")
		if err := fixture.workspace.RenameEnvironment(fixture.api.BaseEnvironment.ID, "Defaults"); err != nil {
			t.Fatal(err)
		}
		if got := EnvironmentLabel(fixture.api, nil); got != "the base environment Defaults" {
			t.Errorf("EnvironmentLabel() = %q", got)
		}
		fixture.workspace.AddVariable(fixture.api.ID, "host")
		for environment, want := range map[*model.Environment]string{
			nil:     "{{env.host}} has no value in the base environment Defaults.",
			staging: "{{env.host}} has no value in the environment staging or in the base environment Defaults.",
		} {
			if _, err := fixture.refs(environment).Value(expression(t, "{{env.host}}")); err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
		}
	})
}
