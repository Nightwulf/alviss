package model

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestTracked(test *testing.T) {
	test.Run("new values are not modified", func(test *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET"})
		if tracked.Modified() {
			test.Error("Modified() = true for new values")
		}
	})

	test.Run("an element is modified exactly when working and saved state differ", func(test *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET", Headers: []Header{{Name: "A", Value: "1", Enabled: true}}})
		working := tracked.Working()
		working.Method = "POST"
		tracked.SetWorking(working)
		if !tracked.Modified() {
			test.Fatal("Modified() = false after a change")
		}
		working.Method = "GET"
		tracked.SetWorking(working)
		if tracked.Modified() {
			test.Error("Modified() = true after changing the value back")
		}
	})

	test.Run("absent and empty lists are equal", func(test *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET"})
		tracked.SetWorking(RequestValues{Method: "GET", Headers: []Header{}, Query: []Header{}})
		if tracked.Modified() {
			test.Error("Modified() = true for an empty list instead of an absent one")
		}
	})

	test.Run("commit and revert", func(test *testing.T) {
		tracked := NewTracked(RequestValues{Method: "GET"})
		tracked.SetWorking(RequestValues{Method: "PUT"})
		tracked.Commit()
		if tracked.Modified() || tracked.Saved().Method != "PUT" {
			test.Errorf("after Commit(): modified = %v, saved = %q", tracked.Modified(), tracked.Saved().Method)
		}
		tracked.SetWorking(RequestValues{Method: "DELETE"})
		tracked.Revert()
		if tracked.Modified() || tracked.Working().Method != "PUT" {
			test.Errorf("after Revert(): modified = %v, working = %q", tracked.Modified(), tracked.Working().Method)
		}
	})

	test.Run("returned values are copies", func(test *testing.T) {
		tracked := NewTracked(RequestValues{Headers: []Header{{Name: "A"}}})
		working := tracked.Working()
		working.Headers[0].Name = "changed"
		if tracked.Modified() || tracked.Working().Headers[0].Name != "A" {
			test.Error("changing a returned value changed the tracked state")
		}
	})
}

func TestWorkspaceStructure(test *testing.T) {
	test.Run("ORG-001/APIs contain groups and requests, groups contain groups and requests", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		group := mustGroup(test, workspace, api.ID, "Group")
		inner := mustGroup(test, workspace, group.ID, "Inner")
		mustRequest(test, workspace, api.ID, "top")
		mustRequest(test, workspace, group.ID, "in group")
		mustRequest(test, workspace, inner.ID, "in inner")
		if len(api.Items) != 2 || len(group.Items) != 2 || len(inner.Items) != 1 {
			test.Errorf("items: API %d, group %d, inner %d", len(api.Items), len(group.Items), len(inner.Items))
		}
	})

	test.Run("ORG-002/groups nest to arbitrary depth", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		parent := mustAPI(test, workspace, "API").ID
		for depth := range 100 {
			parent = mustGroup(test, workspace, parent, fmt.Sprint("level ", depth)).ID
		}
		request := mustRequest(test, workspace, parent, "deep")
		if found, _ := workspace.Item(request.ID); found != request {
			test.Error("the deeply nested request is not found")
		}
	})

	test.Run("ORG-003/every element has a unique identifier and a name", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		ids := map[ULID]bool{workspace.ID: true}
		for apiIdx := range 5 {
			api := mustAPI(test, workspace, fmt.Sprint("API ", apiIdx))
			ids[api.ID], ids[api.BaseEnvironment.ID] = true, true
			for idx := range 20 {
				group := mustGroup(test, workspace, api.ID, fmt.Sprint("group ", idx))
				request := mustRequest(test, workspace, group.ID, fmt.Sprint("request ", idx))
				ids[group.ID], ids[request.ID] = true, true
				if group.Name == "" || request.Name == "" {
					test.Fatal("an element has no name")
				}
			}
		}
		if want := 1 + 5*(2+40); len(ids) != want {
			test.Errorf("got %d distinct identifiers, want %d", len(ids), want)
		}
	})

	test.Run("ORG-004/renaming and moving keep the identifier", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		group := mustGroup(test, workspace, api.ID, "Group")
		request := mustRequest(test, workspace, api.ID, "request")
		id := request.ID
		mustSucceed(test, workspace.Rename(id, "renamed"))
		mustSucceed(test, workspace.Move(id, group.ID, 0))
		if found, _ := workspace.Item(id); found == nil || found.ItemName() != "renamed" {
			test.Errorf("request %s not found under its identifier after rename and move", id)
		}
	})

	test.Run("ORG-006/API names are unique in the workspace", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		mustAPI(test, workspace, "API")
		other := mustAPI(test, workspace, "Other")
		if _, err := workspace.AddAPI("API"); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("AddAPI() error = %v, want %v", err, ErrDuplicateName)
		}
		if err := workspace.Rename(other.ID, "API"); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("Rename() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	test.Run("ORG-006/request names are unique within their API", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		first := mustAPI(test, workspace, "First")
		second := mustAPI(test, workspace, "Second")
		group := mustGroup(test, workspace, first.ID, "Group")
		mustRequest(test, workspace, first.ID, "getToken")
		if _, err := workspace.AddRequest(group.ID, "getToken"); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("AddRequest() in a group error = %v, want %v", err, ErrDuplicateName)
		}
		moved := mustRequest(test, workspace, second.ID, "getToken")
		if err := workspace.Move(moved.ID, first.ID, 0); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("Move() to another API error = %v, want %v", err, ErrDuplicateName)
		}
		other := mustRequest(test, workspace, first.ID, "other")
		if err := workspace.Rename(other.ID, "getToken"); !errors.Is(err, ErrDuplicateName) {
			test.Errorf("Rename() error = %v, want %v", err, ErrDuplicateName)
		}
	})

	test.Run("ORG-007/moving a request within its API keeps references valid", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		group := mustGroup(test, workspace, api.ID, "Group")
		producer := mustRequest(test, workspace, api.ID, "getToken")
		consumer := mustRequest(test, workspace, api.ID, "consumer")
		setURL(consumer, "/items?token={{ref.getToken@"+string(producer.ID)+".token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}")
		mustSucceed(test, workspace.Move(producer.ID, group.ID, 0))
		if found := workspace.Request(producer.ID); found == nil {
			test.Fatal("the producing request is not found after the move")
		}
		if referencing := workspace.Referencing(producer.ID); !reflect.DeepEqual(referencing, []ULID{consumer.ID}) {
			test.Errorf("Referencing() = %v, want %v", referencing, []ULID{consumer.ID})
		}
	})

	test.Run("ORG-008/moving to another API changes the inherited settings", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		first := mustAPI(test, workspace, "First")
		second := mustAPI(test, workspace, "Second")
		first.Values.SetWorking(APIValues{
			Settings: DefaultSettings(),
			Auth:     &Auth{Type: AuthBearer, Token: "fake-token"},
			Headers:  []Header{{Name: "Accept", Value: "application/json", Enabled: true}},
		})
		request := mustRequest(test, workspace, first.ID, "request")
		before, _ := workspace.Inherited(request.ID)
		mustSucceed(test, workspace.Move(request.ID, second.ID, 0))
		after, _ := workspace.Inherited(request.ID)
		if before.Auth == nil || before.AuthFrom != first.ID || after.Auth != nil {
			test.Errorf("auth before = %+v from %s, after = %+v", before.Auth, before.AuthFrom, after.Auth)
		}
		if len(before.Headers) != 1 || len(after.Headers) != 0 {
			test.Errorf("headers before = %v, after = %v", before.Headers, after.Headers)
		}
	})

	test.Run("groups override and suppress inherited settings", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		api.Values.SetWorking(APIValues{
			Auth:    &Auth{Type: AuthBasic, Username: "user"},
			Headers: []Header{{Name: "Accept", Value: "a", Enabled: true}, {Name: "X-Trace", Value: "1", Enabled: true}},
		})
		group := mustGroup(test, workspace, api.ID, "Group")
		group.Values.SetWorking(GroupValues{Auth: &Auth{Type: AuthNone}, SuppressHeaders: []string{"x-trace"}})
		request := mustRequest(test, workspace, group.ID, "request")
		inheritance, _ := workspace.Inherited(request.ID)
		if inheritance.Auth != nil || inheritance.AuthFrom != group.ID {
			test.Errorf("auth = %+v from %s, want none from the group", inheritance.Auth, inheritance.AuthFrom)
		}
		if len(inheritance.Headers) != 1 || inheritance.Headers[0].Name != "Accept" || inheritance.Headers[0].From != api.ID {
			test.Errorf("headers = %v, want only Accept", inheritance.Headers)
		}
	})

	test.Run("ORG-009/the user-defined order is kept and can be changed", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		for _, name := range []string{"a", "b", "c"} {
			mustRequest(test, workspace, api.ID, name)
		}
		mustSucceed(test, workspace.Move(api.Items[2].ItemID(), api.ID, 0))
		if got := itemNames(api.Items); !reflect.DeepEqual(got, []string{"c", "a", "b"}) {
			test.Errorf("order = %v, want [c a b]", got)
		}
		mustAPI(test, workspace, "Second")
		mustSucceed(test, workspace.Move(api.ID, workspace.ID, 5))
		if workspace.APIs[1] != api {
			test.Error("the API was not moved to the end")
		}
	})

	test.Run("an element cannot be moved into itself", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		group := mustGroup(test, workspace, api.ID, "Group")
		inner := mustGroup(test, workspace, group.ID, "Inner")
		for _, target := range []ULID{group.ID, inner.ID} {
			if err := workspace.Move(group.ID, target, 0); !errors.Is(err, ErrInvalidMove) {
				test.Errorf("Move() into %s error = %v, want %v", target, err, ErrInvalidMove)
			}
		}
	})

	test.Run("ORG-010/duplicates receive new identifiers for all descendants", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		group := mustGroup(test, workspace, api.ID, "Group")
		producer := mustRequest(test, workspace, group.ID, "getToken")
		values := producer.Values.Working()
		values.Extractions = []Extraction{{ID: mustID(test), Name: "token", Source: SourceBody, Expression: "$.token"}}
		producer.Values = NewTracked(values)
		consumer := mustRequest(test, workspace, group.ID, "consumer")
		setURL(consumer, "/x/{{ref.getToken@"+string(producer.ID)+".token@"+string(values.Extractions[0].ID)+"}}")

		copyID, err := workspace.Duplicate(group.ID, testCopyName)
		mustSucceed(test, err)
		copied, _ := workspace.Item(copyID)
		originalIDs, copiedIDs := map[ULID]bool{}, map[ULID]bool{}
		collectItemIDs(group, originalIDs)
		collectItemIDs(copied, copiedIDs)
		if len(copiedIDs) != len(originalIDs) {
			test.Fatalf("copy has %d identifiers, original %d", len(copiedIDs), len(originalIDs))
		}
		for id := range copiedIDs {
			if originalIDs[id] {
				test.Errorf("identifier %s is shared by original and copy", id)
			}
		}
		copiedGroup := copied.(*Group)
		copiedProducer := copiedGroup.Items[0].(*Request)
		copiedConsumer := copiedGroup.Items[1].(*Request)
		wantURL := "/x/{{ref.getToken@" + string(copiedProducer.ID) + ".token@" +
			string(copiedProducer.Values.Working().Extractions[0].ID) + "}}"
		if got := copiedConsumer.Values.Working().URL; got != wantURL {
			test.Errorf("copied reference = %q, want %q", got, wantURL)
		}
		if copiedGroup.Name != "Group copy" || copiedProducer.Name != "getToken copy" {
			test.Errorf("copy names = %q, %q", copiedGroup.Name, copiedProducer.Name)
		}
		if api.Items[1] != copied {
			test.Error("the copy is not placed after the original")
		}
	})

	test.Run("ORG-010/a duplicated API has new identifiers and its own references", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		variable := &Declaration{ID: mustID(test), Name: "version"}
		api.Variables = []*Declaration{variable}
		api.BaseEnvironment.Values = NewTracked(EnvironmentValues{Values: []Value{{Variable: Reference{Name: "version", ID: variable.ID}, Value: "v1"}}})
		mustRequest(test, workspace, api.ID, "request")
		copyID, err := workspace.Duplicate(api.ID, testCopyName)
		mustSucceed(test, err)
		copied := workspace.API(copyID)
		if copied.Name != "API copy" || copied.Variables[0].ID == variable.ID {
			test.Fatalf("copy = %q with variable %s", copied.Name, copied.Variables[0].ID)
		}
		reference := copied.BaseEnvironment.Values.Working().Values[0].Variable
		if reference.ID != copied.Variables[0].ID {
			test.Errorf("copied environment refers to %s, want %s", reference.ID, copied.Variables[0].ID)
		}
		if copied.Items[0].ItemName() != "request" {
			test.Errorf("request in the copied API renamed to %q", copied.Items[0].ItemName())
		}
	})

	test.Run("ORG-011/the elements referencing a deleted element are listed", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		group := mustGroup(test, workspace, api.ID, "Auth")
		producer := mustRequest(test, workspace, group.ID, "getToken")
		inside := mustRequest(test, workspace, group.ID, "inside")
		outside := mustRequest(test, workspace, api.ID, "outside")
		reference := "{{ref.getToken@" + string(producer.ID) + ".token@01JDX3K7Q4N9V8R2T6W5Y1Z0AK}}"
		setURL(inside, "/"+reference)
		setURL(outside, "/"+reference)
		api.Values.SetWorking(APIValues{Auth: &Auth{Type: AuthBearer, Token: reference}})
		want := []ULID{api.ID, outside.ID}
		if got := workspace.Referencing(group.ID); !reflect.DeepEqual(got, want) {
			test.Errorf("Referencing(group) = %v, want %v", got, want)
		}
		if got := workspace.Referencing(outside.ID); len(got) != 0 {
			test.Errorf("Referencing(unreferenced) = %v, want none", got)
		}
		mustSucceed(test, workspace.Delete(group.ID))
		if workspace.Request(producer.ID) != nil || len(api.Items) != 1 {
			test.Error("the group was not deleted with its requests")
		}
	})

	test.Run("modification and commit cover all elements", func(test *testing.T) {
		workspace := newTestWorkspace(test)
		api := mustAPI(test, workspace, "API")
		request := mustRequest(test, workspace, api.ID, "request")
		if workspace.Modified() {
			test.Fatal("a new workspace is modified")
		}
		setURL(request, "/changed")
		if !workspace.Modified() || !request.Modified() {
			test.Fatal("a changed request does not make the workspace modified")
		}
		workspace.Commit()
		if workspace.Modified() || request.Values.Saved().URL != "/changed" {
			test.Error("Commit() did not save the working values")
		}
	})
}

func newTestWorkspace(test *testing.T) *Workspace {
	test.Helper()
	workspace, err := NewWorkspace("Test")
	mustSucceed(test, err)
	return workspace
}

func mustAPI(test *testing.T, workspace *Workspace, name string) *API {
	test.Helper()
	api, err := workspace.AddAPI(name)
	mustSucceed(test, err)
	return api
}

func mustGroup(test *testing.T, workspace *Workspace, parent ULID, name string) *Group {
	test.Helper()
	group, err := workspace.AddGroup(parent, name)
	mustSucceed(test, err)
	return group
}

func mustRequest(test *testing.T, workspace *Workspace, parent ULID, name string) *Request {
	test.Helper()
	request, err := workspace.AddRequest(parent, name)
	mustSucceed(test, err)
	return request
}

func mustID(test *testing.T) ULID {
	test.Helper()
	id, err := NewULID()
	mustSucceed(test, err)
	return id
}

func mustSucceed(test *testing.T, err error) {
	test.Helper()
	if err != nil {
		test.Fatal(err)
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
