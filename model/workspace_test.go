package model

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestTracked(t *testing.T) {
	t.Run("new values are not modified", func(t *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET"})
		if tracked.Modified() {
			t.Error("Modified() = true for new values")
		}
	})

	t.Run("an element is modified exactly when working and saved state differ", func(t *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET", Headers: []Header{{Name: "A", Value: "1", Enabled: true}}})
		working := tracked.Working()
		working.Method = "POST"
		tracked.SetWorking(working)
		if !tracked.Modified() {
			t.Fatal("Modified() = false after a change")
		}
		working.Method = "GET"
		tracked.SetWorking(working)
		if tracked.Modified() {
			t.Error("Modified() = true after changing the value back")
		}
	})

	t.Run("absent and empty lists are equal", func(t *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET"})
		tracked.SetWorking(RequestValues{Method: "GET", Headers: []Header{}, Query: []Header{}})
		if tracked.Modified() {
			t.Error("Modified() = true for an empty list instead of an absent one")
		}
	})

	t.Run("commit and revert", func(t *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET"})
		tracked.SetWorking(RequestValues{Method: "PUT"})
		tracked.Commit()
		if tracked.Modified() || tracked.Saved().Method != "PUT" {
			t.Errorf("after Commit(): modified = %v, saved = %q", tracked.Modified(), tracked.Saved().Method)
		}
		tracked.SetWorking(RequestValues{Method: "DELETE"})
		tracked.Revert()
		if tracked.Modified() || tracked.Working().Method != "PUT" {
			t.Errorf("after Revert(): modified = %v, working = %q", tracked.Modified(), tracked.Working().Method)
		}
	})

	t.Run("returned values are copies", func(t *testing.T) {
		tracked := NewTracked(RequestValues{Headers: []Header{{Name: "A"}}})
		working := tracked.Working()
		working.Headers[0].Name = "changed"
		if tracked.Modified() || tracked.Working().Headers[0].Name != "A" {
			t.Error("changing a returned value changed the tracked state")
		}
	})
}

func TestWorkspaceStructure(t *testing.T) {
	t.Run("ORG-018/APIs contain chains and requests", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		chain := mustChain(t, workspace, api.ID, "Chain")
		mustRequest(t, workspace, api.ID, "top")
		if len(api.Items) != 2 || workspace.Kind(chain.ID) != KindChain {
			t.Errorf("items: API %d", len(api.Items))
		}
		if _, err := workspace.AddRequest(chain.ID, "in chain"); !errors.Is(err, ErrNotFound) {
			t.Errorf("AddRequest() into a chain error = %v", err)
		}
	})

	t.Run("ORG-018/chains are not nested", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		chain := mustChain(t, workspace, api.ID, "Chain")
		other := mustChain(t, workspace, api.ID, "Other")
		request := mustRequest(t, workspace, api.ID, "request")
		for _, parent := range []ULID{chain.ID, request.ID} {
			if _, err := workspace.AddChain(parent, "inner"); !errors.Is(err, ErrInvalidMove) {
				t.Errorf("AddChain(%s) error = %v", parent, err)
			}
		}
		if _, err := workspace.AddChain("unknown", "inner"); !errors.Is(err, ErrNotFound) {
			t.Errorf("AddChain(unknown) error = %v", err)
		}
		if err := workspace.Move(other.ID, chain.ID, 0); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Move() of a chain into a chain error = %v", err)
		}
	})

	t.Run("ORG-018/chain names are unique among the chains of an API", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		chain := mustChain(t, workspace, api.ID, "Chain")
		other := mustChain(t, workspace, api.ID, "Other")
		if _, err := workspace.AddChain(api.ID, "Chain"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("AddChain() error = %v", err)
		}
		if _, err := workspace.AddChain(api.ID, " "); !errors.Is(err, ErrEmptyName) {
			t.Errorf("AddChain() error = %v", err)
		}
		if err := workspace.Rename(other.ID, "Chain"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("Rename() error = %v", err)
		}
		if err := workspace.Rename(chain.ID, "Chain"); err != nil {
			t.Errorf("renaming a chain to its own name: %v", err)
		}
		copied, err := workspace.Duplicate(chain.ID, func(name string, attempt int) string {
			return fmt.Sprintf("%s copy %d", name, attempt)
		})
		if found, _ := workspace.Item(copied); err != nil || found.ItemName() != "Chain copy 1" {
			t.Errorf("Duplicate() = %v, %v", found, err)
		}
		mustChain(t, workspace, api.ID, "Chain copy 2")
		copied, _ = workspace.Duplicate(chain.ID, func(name string, attempt int) string {
			return fmt.Sprintf("%s copy %d", name, attempt)
		})
		if found, _ := workspace.Item(copied); found.ItemName() != "Chain copy 3" {
			t.Errorf("second copy = %s", found.ItemName())
		}
	})

	t.Run("ORG-003/every element has a unique identifier and a name", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		ids := map[ULID]bool{workspace.ID: true}
		for apiIdx := range 5 {
			api := mustAPI(t, workspace, fmt.Sprint("API ", apiIdx))
			ids[api.ID], ids[api.BaseEnvironment.ID] = true, true
			for idx := range 20 {
				group := mustGroup(t, workspace, api.ID, fmt.Sprint("group ", idx))
				request := mustRequest(t, workspace, group.ID, fmt.Sprint("request ", idx))
				ids[group.ID], ids[request.ID] = true, true
				if group.Name == "" || request.Name == "" {
					t.Fatal("an element has no name")
				}
			}
		}
		if want := 1 + 5*(2+40); len(ids) != want {
			t.Errorf("got %d distinct identifiers, want %d", len(ids), want)
		}
	})

	t.Run("ORG-004/renaming and moving keep the identifier", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		group := mustGroup(t, workspace, api.ID, "Group")
		request := mustRequest(t, workspace, api.ID, "request")
		id := request.ID
		mustSucceed(t, workspace.Rename(id, "renamed"))
		mustSucceed(t, workspace.Move(id, group.ID, 0))
		if found, _ := workspace.Item(id); found == nil || found.ItemName() != "renamed" {
			t.Errorf("request %s not found under its identifier after rename and move", id)
		}
	})

	t.Run("ORG-006/API names are unique in the workspace", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		mustAPI(t, workspace, "API")
		other := mustAPI(t, workspace, "Other")
		if _, err := workspace.AddAPI("API"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("AddAPI() error = %v, want %v", err, ErrDuplicateName)
		}
		if err := workspace.Rename(other.ID, "API"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("Rename() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	t.Run("ORG-006/request names are unique within their API", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		first := mustAPI(t, workspace, "First")
		second := mustAPI(t, workspace, "Second")
		group := mustGroup(t, workspace, first.ID, "Group")
		mustRequest(t, workspace, first.ID, "getToken")
		if _, err := workspace.AddRequest(group.ID, "getToken"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("AddRequest() in a group error = %v, want %v", err, ErrDuplicateName)
		}
		moved := mustRequest(t, workspace, second.ID, "getToken")
		if err := workspace.Move(moved.ID, first.ID, 0); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("Move() to another API error = %v, want %v", err, ErrDuplicateName)
		}
		other := mustRequest(t, workspace, first.ID, "other")
		if err := workspace.Rename(other.ID, "getToken"); !errors.Is(err, ErrDuplicateName) {
			t.Errorf("Rename() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	t.Run("ORG-007/moving a request within its API keeps references valid", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		group := mustGroup(t, workspace, api.ID, "Group")
		producer := mustRequest(t, workspace, api.ID, "getToken")
		consumer := mustRequest(t, workspace, api.ID, "consumer")
		setURL(consumer, "/items?token={{ref.getToken@"+string(producer.ID)+".token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}")
		mustSucceed(t, workspace.Move(producer.ID, group.ID, 0))
		if found := workspace.Request(producer.ID); found == nil {
			t.Fatal("the producing request is not found after the move")
		}
		if referencing := workspace.Referencing(producer.ID); !reflect.DeepEqual(referencing, []ULID{consumer.ID}) {
			t.Errorf("Referencing() = %v, want %v", referencing, []ULID{consumer.ID})
		}
	})

	t.Run("ORG-008/moving to another API changes the inherited settings", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		first := mustAPI(t, workspace, "First")
		second := mustAPI(t, workspace, "Second")
		first.Values.SetWorking(APIValues{
			Settings: DefaultSettings(),
			Auth:     &Auth{Type: AuthBearer, Token: "fake-token"},
			Headers:  []Header{{Name: "Accept", Value: "application/json", Enabled: true}},
		})
		request := mustRequest(t, workspace, first.ID, "request")
		before, _ := workspace.Inherited(request.ID)
		mustSucceed(t, workspace.Move(request.ID, second.ID, 0))
		after, _ := workspace.Inherited(request.ID)
		if before.Auth == nil || before.AuthFrom != first.ID || after.Auth != nil {
			t.Errorf("auth before = %+v from %s, after = %+v", before.Auth, before.AuthFrom, after.Auth)
		}
		if len(before.Headers) != 1 || len(after.Headers) != 0 {
			t.Errorf("headers before = %v, after = %v", before.Headers, after.Headers)
		}
	})

	t.Run("groups override and suppress inherited settings", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		api.Values.SetWorking(APIValues{
			Auth:    &Auth{Type: AuthBasic, Username: "user"},
			Headers: []Header{{Name: "Accept", Value: "a", Enabled: true}, {Name: "X-Trace", Value: "1", Enabled: true}},
		})
		group := mustGroup(t, workspace, api.ID, "Group")
		group.Values.SetWorking(GroupValues{Auth: &Auth{Type: AuthNone}, SuppressHeaders: []string{"x-trace"}})
		request := mustRequest(t, workspace, group.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		if inheritance.Auth != nil || inheritance.AuthFrom != group.ID {
			t.Errorf("auth = %+v from %s, want none from the group", inheritance.Auth, inheritance.AuthFrom)
		}
		if len(inheritance.Headers) != 1 || inheritance.Headers[0].Name != "Accept" || inheritance.Headers[0].From != api.ID {
			t.Errorf("headers = %v, want only Accept", inheritance.Headers)
		}
	})

	t.Run("ORG-009/the user-defined order is kept and can be changed", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		for _, name := range []string{"a", "b", "c"} {
			mustRequest(t, workspace, api.ID, name)
		}
		mustSucceed(t, workspace.Move(api.Items[2].ItemID(), api.ID, 0))
		if got := itemNames(api.Items); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
			t.Errorf("order = %v, want [c a b]", got)
		}
		mustAPI(t, workspace, "Second")
		mustSucceed(t, workspace.Move(api.ID, workspace.ID, 5))
		if workspace.APIs[1] != api {
			t.Error("the API was not moved to the end")
		}
	})

	t.Run("an element cannot be moved into itself", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		group := mustGroup(t, workspace, api.ID, "Group")
		if err := workspace.Move(group.ID, group.ID, 0); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Move() into itself error = %v, want %v", err, ErrInvalidMove)
		}
	})

	t.Run("ORG-010/duplicates receive new identifiers for all descendants", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		group := mustGroup(t, workspace, api.ID, "Group")
		producer := mustRequest(t, workspace, group.ID, "getToken")
		values := producer.Values.Working()
		values.Extractions = []Extraction{{ID: mustID(t), Name: "token", Source: SourceBody, Expression: "$.token"}}
		producer.Values = NewTracked(values)
		consumer := mustRequest(t, workspace, group.ID, "consumer")
		setURL(consumer, "/x/{{ref.getToken@"+string(producer.ID)+".token@"+string(values.Extractions[0].ID)+"}}")

		copyID, err := workspace.Duplicate(group.ID, testCopyName)
		mustSucceed(t, err)
		copied, _ := workspace.Item(copyID)
		originalIDs, copiedIDs := map[ULID]bool{}, map[ULID]bool{}
		collectItemIDs(group, originalIDs)
		collectItemIDs(copied, copiedIDs)
		if len(copiedIDs) != len(originalIDs) {
			t.Fatalf("copy has %d identifiers, original %d", len(copiedIDs), len(originalIDs))
		}
		for id := range copiedIDs {
			if originalIDs[id] {
				t.Errorf("identifier %s is shared by original and copy", id)
			}
		}
		copiedGroup := copied.(*Group)
		copiedProducer := copiedGroup.Items[0].(*Request)
		copiedConsumer := copiedGroup.Items[1].(*Request)
		wantURL := "/x/{{ref.getToken@" + string(copiedProducer.ID) + ".token@" +
			string(copiedProducer.Values.Working().Extractions[0].ID) + "}}"
		if got := copiedConsumer.Values.Working().URL; got != wantURL {
			t.Errorf("copied reference = %q, want %q", got, wantURL)
		}
		if copiedGroup.Name != "Group copy" || copiedProducer.Name != "getToken copy" {
			t.Errorf("copy names = %q, %q", copiedGroup.Name, copiedProducer.Name)
		}
		if api.Items[1] != copied {
			t.Error("the copy is not placed after the original")
		}
	})

	t.Run("ORG-010/a duplicated API has new identifiers and its own references", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		variable := &Declaration{ID: mustID(t), Name: "version"}
		api.Variables = []*Declaration{variable}
		api.BaseEnvironment.Values = NewTracked(EnvironmentValues{Values: []Value{{Variable: Reference{Name: "version", ID: variable.ID}, Value: "v1"}}})
		mustRequest(t, workspace, api.ID, "request")
		copyID, err := workspace.Duplicate(api.ID, testCopyName)
		mustSucceed(t, err)
		copied := workspace.API(copyID)
		if copied.Name != "API copy" || copied.Variables[0].ID == variable.ID {
			t.Fatalf("copy = %q with variable %s", copied.Name, copied.Variables[0].ID)
		}
		reference := copied.BaseEnvironment.Values.Working().Values[0].Variable
		if reference.ID != copied.Variables[0].ID {
			t.Errorf("copied environment refers to %s, want %s", reference.ID, copied.Variables[0].ID)
		}
		if copied.Items[0].ItemName() != "request" {
			t.Errorf("request in the copied API renamed to %q", copied.Items[0].ItemName())
		}
	})

	t.Run("ORG-011/the elements referencing a deleted element are listed", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		group := mustGroup(t, workspace, api.ID, "Auth")
		producer := mustRequest(t, workspace, group.ID, "getToken")
		inside := mustRequest(t, workspace, group.ID, "inside")
		outside := mustRequest(t, workspace, api.ID, "outside")
		reference := "{{ref.getToken@" + string(producer.ID) + ".token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}"
		setURL(inside, "/"+reference)
		setURL(outside, "/"+reference)
		api.Values.SetWorking(APIValues{Auth: &Auth{Type: AuthBearer, Token: reference}})
		want := []ULID{api.ID, outside.ID}
		if got := workspace.Referencing(group.ID); !reflect.DeepEqual(got, want) {
			t.Errorf("Referencing(group) = %v, want %v", got, want)
		}
		if got := workspace.Referencing(outside.ID); len(got) != 0 {
			t.Errorf("Referencing(unreferenced) = %v, want none", got)
		}
		mustSucceed(t, workspace.Delete(group.ID))
		if workspace.Request(producer.ID) != nil || len(api.Items) != 1 {
			t.Error("the group was not deleted with its requests")
		}
	})

	t.Run("modification and commit cover all elements", func(t *testing.T) {
		workspace := newTestWorkspace(t)
		api := mustAPI(t, workspace, "API")
		request := mustRequest(t, workspace, api.ID, "request")
		if workspace.Modified() {
			t.Fatal("a new workspace is modified")
		}
		setURL(request, "/changed")
		if !workspace.Modified() || !request.Modified() {
			t.Fatal("a changed request does not make the workspace modified")
		}
		workspace.Commit()
		if workspace.Modified() || request.Values.Saved().URL != "/changed" {
			t.Error("Commit() did not save the working values")
		}
	})
}

func newTestWorkspace(t *testing.T) *Workspace {
	t.Helper()
	workspace, err := NewWorkspace("Test")
	mustSucceed(t, err)
	return workspace
}

func mustAPI(t *testing.T, workspace *Workspace, name string) *API {
	t.Helper()
	api, err := workspace.AddAPI(name)
	mustSucceed(t, err)
	return api
}

// mustGroup adds a group of schema version 1 to the API or group parent.
// Groups exist only while such a file is read, so they are added directly.
func mustGroup(t *testing.T, workspace *Workspace, parent ULID, name string) *Group {
	t.Helper()
	items, _, err := workspace.container(parent)
	mustSucceed(t, err)
	id, err := NewULID()
	mustSucceed(t, err)
	group := &Group{ID: id, Name: name, Values: NewTracked(GroupValues{})}
	*items = append(*items, group)
	return group
}

func mustChain(t *testing.T, workspace *Workspace, api ULID, name string) *Chain {
	t.Helper()
	chain, err := workspace.AddChain(api, name)
	mustSucceed(t, err)
	return chain
}

func mustRequest(t *testing.T, workspace *Workspace, parent ULID, name string) *Request {
	t.Helper()
	request, err := workspace.AddRequest(parent, name)
	mustSucceed(t, err)
	return request
}

func mustID(t *testing.T) ULID {
	t.Helper()
	id, err := NewULID()
	mustSucceed(t, err)
	return id
}

func mustSucceed(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func setURL(request *Request, url string) {
	values := request.Values.Working()
	values.URL = url
	request.Values.SetWorking(values)
}

func itemNames(items []Item) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		names = append(names, item.ItemName())
	}
	return names
}

func testCopyName(name string, attempt int) string {
	if attempt == 1 {
		return name + " copy"
	}
	return strings.Join([]string{name, "copy", fmt.Sprint(attempt)}, " ")
}
