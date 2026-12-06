package model

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

// failingReader is a random source that fails.
type failingReader struct{}

// foreignItem is an item type the model does not know.
type foreignItem struct{}

// opaque encodes to JSON that cannot be decoded into it again.
type opaque int

func TestIdentifierFailures(t *testing.T) {
	t.Run("ORG-004/no element is created without identifier", func(t *testing.T) {
		workspace, api, group, request := newEdgeWorkspace(t)
		failIDs(t)
		checks := map[string]error{}
		_, checks["NewWorkspace"] = NewWorkspace("w")
		_, checks["NewAPI"] = NewAPI("a")
		_, checks["NewChain"] = NewChain("g")
		_, checks["NewRequest"] = NewRequest("r")
		_, checks["AddAPI"] = workspace.AddAPI("new")
		_, checks["AddChain"] = workspace.AddChain(api.ID, "new")
		_, checks["AddRequest"] = workspace.AddRequest(api.ID, "new")
		_, checks["AddVariable"] = workspace.AddVariable(api.ID, "new")
		_, checks["AddEnvironment"] = workspace.AddEnvironment(api.ID, "new")
		_, checks["Duplicate API"] = workspace.Duplicate(api.ID, edgeCopyName)
		_, checks["Duplicate group"] = workspace.Duplicate(group.ID, edgeCopyName)
		_, checks["Duplicate request"] = workspace.Duplicate(request.ID, edgeCopyName)
		for name, err := range checks {
			if err == nil {
				t.Errorf("%s succeeded", name)
			}
		}
	})
}

func TestEdgeErrors(t *testing.T) {
	t.Run("ORG-004/changes of unknown elements are refused", func(t *testing.T) {
		workspace, api, group, _ := newEdgeWorkspace(t)
		unknown := ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AZ")
		checks := map[string]error{
			"RenameDeclaration": workspace.RenameDeclaration(unknown, "x"),
			"DeleteDeclaration": workspace.DeleteDeclaration(unknown),
			"Rename":            workspace.Rename(unknown, "x"),
			"Move":              workspace.Move(unknown, api.ID, 0),
			"Move into nothing": workspace.Move(group.ID, unknown, 0),
			"Delete":            workspace.Delete(unknown),
		}
		_, checks["AddEnvironment"] = workspace.AddEnvironment(unknown, "x")
		_, checks["AddVariable"] = workspace.AddVariable(unknown, "x")
		_, checks["AddChain"] = workspace.AddChain(unknown, "x")
		_, checks["AddRequest"] = workspace.AddRequest(unknown, "x")
		_, checks["Duplicate"] = workspace.Duplicate(unknown, edgeCopyName)
		for name, err := range checks {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("%s: error = %v", name, err)
			}
		}
	})

	t.Run("ORG-006/empty names are refused", func(t *testing.T) {
		workspace, api, _, _ := newEdgeWorkspace(t)
		staging, _ := workspace.AddEnvironment(api.ID, "staging")
		chain, _ := workspace.AddChain(api.ID, "chain")
		checks := map[string]error{
			"Rename chain":      workspace.Rename(chain.ID, " "),
			"RenameEnvironment": workspace.RenameEnvironment(staging.ID, ""),
			"RenameDeclaration": workspace.RenameDeclaration(api.Variables[0].ID, ""),
		}
		_, checks["AddAPI"] = workspace.AddAPI(" ")
		_, checks["AddChain"] = workspace.AddChain(api.ID, "")
		_, checks["AddRequest"] = workspace.AddRequest(api.ID, "")
		_, checks["AddEnvironment"] = workspace.AddEnvironment(api.ID, "")
		for name, err := range checks {
			if !errors.Is(err, ErrEmptyName) {
				t.Errorf("%s: error = %v", name, err)
			}
		}
	})

	t.Run("ORG-006/duplicate environment names are refused", func(t *testing.T) {
		workspace, api, _, _ := newEdgeWorkspace(t)
		workspace.AddEnvironment(api.ID, "staging")
		production, _ := workspace.AddEnvironment(api.ID, "production")
		if _, err := workspace.AddEnvironment(api.ID, "staging"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("AddEnvironment() error = %v", err)
		}
		if err := workspace.RenameEnvironment(production.ID, "staging"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("RenameEnvironment() error = %v", err)
		}
	})

	t.Run("ORG-009/an API is moved within the workspace only", func(t *testing.T) {
		workspace, api, group, _ := newEdgeWorkspace(t)
		if err := workspace.Move(api.ID, group.ID, 0); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Move() error = %v", err)
		}
	})
}

func TestEdgeChanges(t *testing.T) {
	t.Run("ORG-004/APIs, chains and declarations are renamed", func(t *testing.T) {
		workspace, api, _, _ := newEdgeWorkspace(t)
		chain, _ := workspace.AddChain(api.ID, "chain")
		if err := workspace.Rename(api.ID, "Renamed"); err != nil || api.Name != "Renamed" {
			t.Errorf("API: %v, %q", err, api.Name)
		}
		if err := workspace.Rename(chain.ID, "Folder"); err != nil || chain.ItemName() != "Folder" {
			t.Errorf("chain: %v, %q", err, chain.Name)
		}
		if err := workspace.RenameDeclaration(api.Variables[0].ID, "server"); err != nil || api.Variables[0].Name != "server" {
			t.Errorf("declaration: %v, %q", err, api.Variables[0].Name)
		}
	})

	t.Run("ORG-012/secrets are deleted, unknown declarations stay", func(t *testing.T) {
		workspace, api, _, _ := newEdgeWorkspace(t)
		if err := workspace.DeleteDeclaration(api.Secrets[0].ID); err != nil || len(api.Secrets) != 0 {
			t.Errorf("DeleteDeclaration() = %v, secrets %v", err, api.Secrets)
		}
		if kept := removeDeclaration(api.Variables, "01JDX3K7Q4N9V8R2T6W5Y1Z0AZ"); len(kept) != 1 {
			t.Errorf("removeDeclaration() = %v", kept)
		}
	})

	t.Run("XCH-005/an API is inserted unless its name is in use", func(t *testing.T) {
		workspace, api, _, _ := newEdgeWorkspace(t)
		duplicate, _ := NewAPI(api.Name)
		if err := workspace.InsertAPI(duplicate); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("InsertAPI(duplicate) = %v", err)
		}
		other, _ := NewAPI("Billing")
		if err := workspace.InsertAPI(other); err != nil || workspace.API(other.ID) != other {
			t.Errorf("InsertAPI() = %v", err)
		}
	})

	t.Run("ORG-004/APIs are deleted", func(t *testing.T) {
		workspace, api, _, _ := newEdgeWorkspace(t)
		if err := workspace.Delete(api.ID); err != nil || len(workspace.APIs) != 0 {
			t.Errorf("Delete() = %v", err)
		}
	})

	t.Run("ORG-010/a duplicated API copies its secrets and environments", func(t *testing.T) {
		workspace, api, _, _ := newEdgeWorkspace(t)
		workspace.AddEnvironment(api.ID, "staging")
		id, err := workspace.Duplicate(api.ID, edgeCopyName)
		copied := workspace.API(id)
		if err != nil || len(copied.Secrets) != 1 || copied.Secrets[0].ID == api.Secrets[0].ID || len(copied.Environments) != 1 ||
			copied.Environments[0].Name != "staging" || copied.Environments[0].ID == api.Environments[0].ID {
			t.Errorf("copy = %+v, %v", copied, err)
		}
	})

	t.Run("WS-007/committing makes the working values of groups saved", func(t *testing.T) {
		workspace, _, group, _ := newEdgeWorkspace(t)
		group.Values.SetWorking(GroupValues{SuppressHeaders: []string{"x"}})
		workspace.Commit()
		if group.Modified() {
			t.Error("group still modified")
		}
	})
}

func TestEdgeQueries(t *testing.T) {
	workspace, api, group, request := newEdgeWorkspace(t)
	chain, _ := workspace.AddChain(api.ID, "chain")
	staging, _ := workspace.AddEnvironment(api.ID, "staging")
	unknown := ULID("01JDX3K7Q4N9V8R2T6W5Y1Z0AZ")

	t.Run("ORG-001/kinds and names of all elements are known", func(t *testing.T) {
		cases := map[ULID][2]string{
			workspace.ID:        {KindWorkspace, "edges"},
			api.ID:              {KindAPI, "Shop"},
			group.ID:            {"", "auth"},
			chain.ID:            {KindChain, "chain"},
			request.ID:          {KindRequest, "login"},
			api.Variables[0].ID: {KindVariable, "host"},
			api.Secrets[0].ID:   {KindSecret, "password"},
			staging.ID:          {KindEnvironment, "staging"},
			unknown:             {"", ""},
		}
		for id, want := range cases {
			if kind, name := workspace.Kind(id), workspace.ElementName(id); kind != want[0] || name != want[1] {
				t.Errorf("%s: kind %q, name %q, want %v", id, kind, name, want)
			}
		}
	})

	t.Run("ORG-001/the parent of an API is the workspace", func(t *testing.T) {
		if parent, ok := workspace.Parent(api.ID); !ok || parent != workspace.ID {
			t.Errorf("Parent(API) = %s, %v", parent, ok)
		}
		if parent, ok := workspace.Parent(request.ID); !ok || parent != group.ID {
			t.Errorf("Parent(request) = %s, %v", parent, ok)
		}
	})

	t.Run("ORG-011/an API is referenced by elements of other APIs, unknown elements by none", func(t *testing.T) {
		if got := workspace.Referencing(api.ID); got != nil {
			t.Errorf("Referencing(API) = %v", got)
		}
		if got := workspace.Referencing(unknown); got != nil {
			t.Errorf("Referencing(unknown) = %v", got)
		}
	})

	t.Run("ENV-003/declarations and values are found", func(t *testing.T) {
		if declaration, owner, secret := workspace.Declaration(api.Secrets[0].ID); declaration == nil || owner != api || !secret {
			t.Errorf("Declaration() = %v, %v, %v", declaration, owner, secret)
		}
		if !api.DeclaresVariable(api.Variables[0].ID) || api.DeclaresVariable(api.Secrets[0].ID) {
			t.Error("DeclaresVariable() is wrong")
		}
		if value, ok := api.VariableValue(api.Variables[0].ID, unknown); ok {
			t.Errorf("VariableValue() = %q", value)
		}
	})

	t.Run("ENV-004/an API without base environment has no base URL", func(t *testing.T) {
		if got := (&API{}).BaseURL(""); got != "" {
			t.Errorf("BaseURL() = %q", got)
		}
	})

	t.Run("AUTH-003/an element without own authentication inherits it", func(t *testing.T) {
		inherited := &Auth{Type: AuthBearer}
		if auth, from := EffectiveAuth(Inheritance{Auth: inherited, AuthFrom: api.ID}, nil, request.ID); auth != inherited || from != api.ID {
			t.Errorf("EffectiveAuth() = %v, %s", auth, from)
		}
	})

	t.Run("AUTH-004/own authentication applies, none switches it off", func(t *testing.T) {
		own := &Auth{Type: AuthBasic}
		if auth, from := EffectiveAuth(Inheritance{}, own, request.ID); auth != own || from != request.ID {
			t.Errorf("own: EffectiveAuth() = %v, %s", auth, from)
		}
		if auth, from := EffectiveAuth(Inheritance{Auth: own}, &Auth{Type: AuthNone}, request.ID); auth != nil || from != request.ID {
			t.Errorf("none: EffectiveAuth() = %v, %s", auth, from)
		}
	})

	t.Run("AUTH-003/unknown elements inherit nothing", func(t *testing.T) {
		if _, ok := workspace.InheritedIn(unknown, ""); ok {
			t.Error("InheritedIn() found an unknown element")
		}
	})

	t.Run("ORG-016/the enclosing groups of a file of schema version 1 are found behind other groups", func(t *testing.T) {
		other := mustGroup(t, workspace, api.ID, "other")
		nested := mustGroup(t, workspace, other.ID, "nested")
		inner, _ := workspace.AddRequest(nested.ID, "inner")
		if got := workspace.ancestors(api, inner.ID); !reflect.DeepEqual(got, []*Group{other, nested}) {
			t.Errorf("ancestors() = %v", got)
		}
		if got := workspace.ancestors(api, unknown); len(got) != 0 {
			t.Errorf("ancestors(unknown) = %v", got)
		}
	})
}

func TestPlainData(t *testing.T) {
	t.Run("an unknown item type is kept as it is", func(t *testing.T) {
		item := foreignItem{}
		if got := remapItem(item, nil); got != item {
			t.Errorf("remapItem() = %v", got)
		}
	})

	t.Run("ORG-011/an unknown item type holds no templates", func(t *testing.T) {
		if got := itemTexts(foreignItem{}); got != nil {
			t.Errorf("itemTexts() = %v", got)
		}
	})

	t.Run("values that are no plain data are refused loudly", func(t *testing.T) {
		cases := map[string]func(){
			"canonical": func() { canonical(func() {}) },
			"clone":     func() { clone(opaque(1)) },
			"remap":     func() { remap(1, map[ULID]ULID{"1": `"`}) },
		}
		for name, call := range cases {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s did not panic", name)
					}
				}()
				call()
			}()
		}
	})
}

// Read implements io.Reader.
func (failingReader) Read([]byte) (int, error) {
	return 0, errors.New("no randomness")
}

func (foreignItem) ItemID() ULID     { return "" }
func (foreignItem) ItemName() string { return "" }
func (foreignItem) Modified() bool   { return false }

// MarshalJSON encodes the value as a string, which cannot be decoded into an
// int.
func (value opaque) MarshalJSON() ([]byte, error) {
	return []byte(`"opaque"`), nil
}

// failIDs makes generating ULIDs fail until the test ends.
func failIDs(t *testing.T) {
	t.Helper()
	original := defaultGenerator
	defaultGenerator = &Generator{now: time.Now, random: failingReader{}}
	t.Cleanup(func() { defaultGenerator = original })
}

// newEdgeWorkspace returns a workspace with the API "Shop", which declares
// the variable "host" and the secret "password" and holds the group "auth"
// with the request "login".
func newEdgeWorkspace(t *testing.T) (*Workspace, *API, *Group, *Request) {
	t.Helper()
	workspace, err := NewWorkspace("edges")
	if err != nil {
		t.Fatal(err)
	}
	api, _ := workspace.AddAPI("Shop")
	workspace.AddVariable(api.ID, "host")
	workspace.AddSecret(api.ID, "password")
	group := mustGroup(t, workspace, api.ID, "auth")
	request, _ := workspace.AddRequest(group.ID, "login")
	return workspace, api, group, request
}

func edgeCopyName(name string, attempt int) string {
	return name + " copy"
}
