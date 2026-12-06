package model

import (
	"errors"
	"reflect"
	"testing"
)

// chainFixture is a chain that refers to three requests of its API.
type chainFixture struct {
	workspace           *Workspace
	api                 *API
	chain               *Chain
	first, second, last *Request
}

func newChainFixture(t *testing.T) *chainFixture {
	t.Helper()
	workspace := newTestWorkspace(t)
	api := mustAPI(t, workspace, "API")
	fixture := &chainFixture{workspace: workspace, api: api,
		first:  mustRequest(t, workspace, api.ID, "region search"),
		second: mustRequest(t, workspace, api.ID, "hotel search"),
		last:   mustRequest(t, workspace, api.ID, "offer search"),
		chain:  mustChain(t, workspace, api.ID, "Booking")}
	for idx, request := range []*Request{fixture.first, fixture.second, fixture.last} {
		mustSucceed(t, workspace.AddToChain(fixture.chain.ID, request.ID, idx))
	}
	return fixture
}

func (fixture *chainFixture) action(source, sourceExpression, target, targetExpression string) Action {
	return Action{From: fixture.first.ID, To: fixture.second.ID, Source: source, SourceExpression: sourceExpression,
		Target: target, TargetExpression: targetExpression}
}

func TestChainRequests(t *testing.T) {
	t.Run("ORG-018/CHN-014/a chain refers to requests that stay in their API", func(t *testing.T) {
		fixture := newChainFixture(t)
		want := []ULID{fixture.first.ID, fixture.second.ID, fixture.last.ID}
		if !reflect.DeepEqual(fixture.chain.Requests, want) || len(fixture.api.Items) != 4 {
			t.Errorf("chain = %v, API items = %d", fixture.chain.Requests, len(fixture.api.Items))
		}
		if parent, _ := fixture.workspace.Parent(fixture.second.ID); parent != fixture.api.ID {
			t.Errorf("the request moved into %s", parent)
		}
		other := mustChain(t, fixture.workspace, fixture.api.ID, "Other")
		mustSucceed(t, fixture.workspace.AddToChain(other.ID, fixture.second.ID, 0))
		if chains := fixture.api.Chains(fixture.second.ID); len(chains) != 2 {
			t.Errorf("a request in two chains is found in %d", len(chains))
		}
	})

	t.Run("ORG-018/a request is referred to at most once per chain, and only by chains of its API", func(t *testing.T) {
		fixture := newChainFixture(t)
		if err := fixture.workspace.AddToChain(fixture.chain.ID, fixture.first.ID, 3); !errors.Is(err, ErrInChain) {
			t.Errorf("AddToChain() twice error = %v", err)
		}
		other := mustAPI(t, fixture.workspace, "Other")
		foreign := mustRequest(t, fixture.workspace, other.ID, "foreign")
		for _, id := range []ULID{foreign.ID, fixture.chain.ID, other.ID, "unknown"} {
			if err := fixture.workspace.AddToChain(fixture.chain.ID, id, 0); !errors.Is(err, ErrInvalidMove) {
				t.Errorf("AddToChain(%s) error = %v", id, err)
			}
		}
		if err := fixture.workspace.AddToChain(fixture.api.ID, fixture.first.ID, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("AddToChain() into an API error = %v", err)
		}
	})

	t.Run("CHN-014/references are reordered and removed without deleting the request", func(t *testing.T) {
		fixture := newChainFixture(t)
		mustSucceed(t, fixture.workspace.MoveInChain(fixture.chain.ID, fixture.first.ID, 2))
		if want := []ULID{fixture.second.ID, fixture.last.ID, fixture.first.ID}; !reflect.DeepEqual(fixture.chain.Requests, want) {
			t.Errorf("order = %v", fixture.chain.Requests)
		}
		mustSucceed(t, fixture.workspace.RemoveFromChain(fixture.chain.ID, fixture.last.ID))
		if len(fixture.chain.Requests) != 2 || fixture.workspace.Request(fixture.last.ID) == nil {
			t.Errorf("chain = %v", fixture.chain.Requests)
		}
		for _, err := range []error{
			fixture.workspace.MoveInChain(fixture.chain.ID, fixture.last.ID, 0),
			fixture.workspace.RemoveFromChain(fixture.chain.ID, fixture.last.ID),
			fixture.workspace.MoveInChain("unknown", fixture.first.ID, 0),
			fixture.workspace.RemoveFromChain("unknown", fixture.first.ID),
		} {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("error = %v", err)
			}
		}
	})

	t.Run("ORG-018/a request is not moved into a chain, and a chain stays in its API", func(t *testing.T) {
		fixture := newChainFixture(t)
		if err := fixture.workspace.Move(fixture.first.ID, fixture.chain.ID, 0); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Move() into a chain error = %v", err)
		}
		other := mustAPI(t, fixture.workspace, "Other")
		if err := fixture.workspace.Move(fixture.chain.ID, other.ID, 0); !errors.Is(err, ErrInvalidMove) {
			t.Errorf("Move() of a chain into another API error = %v", err)
		}
		if err := fixture.workspace.Move(fixture.chain.ID, fixture.api.ID, 0); err != nil || fixture.api.Items[0] != Item(fixture.chain) {
			t.Errorf("Move() of a chain within its API error = %v", err)
		}
	})

	t.Run("CHN-021/moving a request to another API removes its references and actions", func(t *testing.T) {
		fixture := newChainFixture(t)
		fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceStatus, "", TargetQuery, "status"))
		other := mustAPI(t, fixture.workspace, "Other")
		mustSucceed(t, fixture.workspace.Move(fixture.first.ID, other.ID, 0))
		if len(fixture.chain.Requests) != 2 || len(fixture.chain.Values.Working().Actions) != 0 {
			t.Errorf("chain = %v, actions = %+v", fixture.chain.Requests, fixture.chain.Values.Working().Actions)
		}
	})
}

func TestCheckAction(t *testing.T) {
	fixture := newChainFixture(t)

	t.Run("CHN-016/actions take a value from body, header or status and put it into body, query or header", func(t *testing.T) {
		for _, action := range []Action{
			fixture.action(SourceBody, "$.regions[0].id", TargetBody, "$.regionId"),
			fixture.action(SourceHeader, "Location", TargetHeader, "X-Region"),
			fixture.action(SourceStatus, "", TargetQuery, "status"),
		} {
			if err := CheckAction(fixture.chain, action); err != nil {
				t.Errorf("CheckAction(%+v) error = %v", action, err)
			}
		}
	})

	t.Run("CHN-016/the target is any later request of the chain", func(t *testing.T) {
		action := fixture.action(SourceStatus, "", TargetQuery, "id")
		action.To = fixture.last.ID
		if err := CheckAction(fixture.chain, action); err != nil {
			t.Errorf("CheckAction() to the last request error = %v", err)
		}
		action.From, action.To = fixture.last.ID, fixture.first.ID
		if err := CheckAction(fixture.chain, action); !errors.Is(err, ErrNotBefore) {
			t.Errorf("CheckAction() to an earlier request error = %v", err)
		}
		action.To = fixture.last.ID
		if err := CheckAction(fixture.chain, action); !errors.Is(err, ErrNotBefore) {
			t.Errorf("CheckAction() to the same request error = %v", err)
		}
	})

	t.Run("CHN-004/a source or target path that can select several values is refused", func(t *testing.T) {
		for _, action := range []Action{
			fixture.action(SourceBody, "$.hotels[*].code", TargetQuery, "code"),
			fixture.action(SourceStatus, "", TargetBody, "$..code"),
		} {
			if err := CheckAction(fixture.chain, action); !errors.Is(err, ErrPathNotSingular) {
				t.Errorf("CheckAction(%+v) error = %v", action, err)
			}
		}
		if err := CheckAction(fixture.chain, fixture.action(SourceBody, "$.hotels[0].code", TargetQuery, "code")); err != nil {
			t.Errorf("a path with an index is refused: %v", err)
		}
	})

	t.Run("CHN-016/invalid paths, missing names and unknown kinds are refused", func(t *testing.T) {
		cases := map[error]Action{
			ErrInvalidPath: fixture.action(SourceBody, "regions", TargetQuery, "id"),
			ErrMissingName: fixture.action(SourceHeader, " ", TargetQuery, "id"),
			ErrInvalidKind: fixture.action("cookie", "", TargetQuery, "id"),
		}
		for want, action := range cases {
			if err := CheckAction(fixture.chain, action); !errors.Is(err, want) {
				t.Errorf("CheckAction(%+v) error = %v, want %v", action, err, want)
			}
		}
		for want, action := range map[error]Action{
			ErrMissingName: fixture.action(SourceStatus, "", TargetHeader, ""),
			ErrInvalidKind: fixture.action(SourceStatus, "", "cookie", "id"),
		} {
			if err := CheckAction(fixture.chain, action); !errors.Is(err, want) {
				t.Errorf("CheckAction(%+v) error = %v, want %v", action, err, want)
			}
		}
	})
}

func TestChainActions(t *testing.T) {
	t.Run("CHN-016/actions are added, changed and deleted as working values", func(t *testing.T) {
		fixture := newChainFixture(t)
		added, err := fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceBody, "$.regions[0].id", TargetBody, "$.regionId"))
		if err != nil || added.ID == "" || !fixture.chain.Modified() {
			t.Fatalf("SetAction() = %+v, %v", added, err)
		}
		added.Template = "R-{{value}}"
		if _, err := fixture.workspace.SetAction(fixture.chain.ID, added); err != nil {
			t.Fatal(err)
		}
		if actions := fixture.chain.Values.Working().Actions; len(actions) != 1 || actions[0].Template != "R-{{value}}" {
			t.Errorf("actions = %+v", actions)
		}
		unknown := added
		unknown.ID = "01JDX3K7Q4N9V8R2T6W5Y1Z0AB"
		if _, err := fixture.workspace.SetAction(fixture.chain.ID, unknown); !errors.Is(err, ErrNotFound) {
			t.Errorf("SetAction() of an unknown action error = %v", err)
		}
		if err := fixture.workspace.DeleteAction(fixture.chain.ID, unknown.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("DeleteAction() of an unknown action error = %v", err)
		}
		if err := fixture.workspace.DeleteAction(fixture.chain.ID, added.ID); err != nil || len(fixture.chain.Values.Working().Actions) != 0 {
			t.Errorf("DeleteAction() error = %v", err)
		}
		fixture.workspace.Commit()
		if fixture.chain.Modified() {
			t.Error("the committed chain is modified")
		}
	})

	t.Run("CHN-004/an action that cannot be saved is not stored", func(t *testing.T) {
		fixture := newChainFixture(t)
		if _, err := fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceBody, "$.hotels[*].code", TargetQuery, "code")); !errors.Is(err, ErrPathNotSingular) {
			t.Errorf("SetAction() error = %v", err)
		}
		if fixture.chain.Modified() {
			t.Error("the refused action was stored")
		}
	})

	t.Run("CHN-016/actions exist only in chains", func(t *testing.T) {
		fixture := newChainFixture(t)
		for _, id := range []ULID{fixture.api.ID, fixture.first.ID, "unknown"} {
			if _, err := fixture.workspace.SetAction(id, Action{}); !errors.Is(err, ErrNotFound) {
				t.Errorf("SetAction(%s) error = %v", id, err)
			}
			if err := fixture.workspace.DeleteAction(id, "x"); !errors.Is(err, ErrNotFound) {
				t.Errorf("DeleteAction(%s) error = %v", id, err)
			}
		}
	})

	t.Run("CHN-018/reordering or removing marks actions whose source no longer precedes their target as invalid", func(t *testing.T) {
		fixture := newChainFixture(t)
		first, _ := fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceStatus, "", TargetQuery, "status"))
		second, _ := fixture.workspace.SetAction(fixture.chain.ID, Action{From: fixture.first.ID, To: fixture.last.ID,
			Source: SourceStatus, Target: TargetQuery, TargetExpression: "status"})
		// hotel search moves to the front: hotel search, region search, offer search.
		mustSucceed(t, fixture.workspace.MoveInChain(fixture.chain.ID, fixture.second.ID, 0))
		if invalid := fixture.chain.InvalidActions(); !reflect.DeepEqual(invalid, []ULID{first.ID}) {
			t.Errorf("invalid = %v, want only %s", invalid, first.ID)
		}
		fixture.chain.Requests = fixture.chain.Requests[:2]
		if invalid := fixture.chain.InvalidActions(); !reflect.DeepEqual(invalid, []ULID{first.ID, second.ID}) {
			t.Errorf("invalid after removing = %v", invalid)
		}
	})

	t.Run("ORG-011/CHN-021/chains refer to their requests, and deleting a request removes its references and actions", func(t *testing.T) {
		fixture := newChainFixture(t)
		fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceStatus, "", TargetQuery, "status"))
		kept, _ := fixture.workspace.SetAction(fixture.chain.ID, Action{From: fixture.second.ID, To: fixture.last.ID,
			Source: SourceStatus, Target: TargetQuery, TargetExpression: "status"})
		fixture.chain.Values.Commit()
		if referencing := fixture.workspace.Referencing(fixture.first.ID); !reflect.DeepEqual(referencing, []ULID{fixture.chain.ID}) {
			t.Errorf("Referencing() = %v", referencing)
		}
		if referencing := fixture.workspace.Referencing(fixture.chain.ID); len(referencing) != 0 {
			t.Errorf("Referencing() of the chain itself = %v", referencing)
		}
		outside := mustRequest(t, fixture.workspace, fixture.api.ID, "outside")
		if referencing := fixture.workspace.Referencing(outside.ID); len(referencing) != 0 {
			t.Errorf("Referencing() of a request without chain = %v", referencing)
		}
		mustSucceed(t, fixture.workspace.Delete(fixture.first.ID))
		saved, working := fixture.chain.Values.Saved().Actions, fixture.chain.Values.Working().Actions
		if len(saved) != 1 || len(working) != 1 || working[0].ID != kept.ID || saved[0].ID != kept.ID ||
			!reflect.DeepEqual(fixture.chain.Requests, []ULID{fixture.second.ID, fixture.last.ID}) {
			t.Errorf("chain = %v, saved %+v, working %+v", fixture.chain.Requests, saved, working)
		}
	})

	t.Run("ORG-011/a chain referred to by an action only is listed", func(t *testing.T) {
		fixture := newChainFixture(t)
		fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceStatus, "", TargetQuery, "status"))
		fixture.chain.Requests = nil
		if referencing := fixture.workspace.Referencing(fixture.second.ID); !reflect.DeepEqual(referencing, []ULID{fixture.chain.ID}) {
			t.Errorf("Referencing() = %v", referencing)
		}
	})

	t.Run("ORG-010/ORG-017/a copied chain refers to the same requests with new identifiers for its actions", func(t *testing.T) {
		fixture := newChainFixture(t)
		action, _ := fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceStatus, "", TargetQuery, "status"))
		id, err := fixture.workspace.Duplicate(fixture.chain.ID, func(name string, attempt int) string { return name + " copy" })
		mustSucceed(t, err)
		copied, _ := fixture.workspace.Chain(id)
		actions := copied.Values.Working().Actions
		if !reflect.DeepEqual(copied.Requests, fixture.chain.Requests) || len(actions) != 1 || actions[0].ID == action.ID ||
			actions[0].From != fixture.first.ID || actions[0].To != fixture.second.ID || copied.Name != "Booking copy" {
			t.Errorf("copy = %+v, actions = %+v", copied, actions)
		}
	})

	t.Run("ORG-010/a chain of a copied API refers to the copied requests", func(t *testing.T) {
		fixture := newChainFixture(t)
		fixture.workspace.SetAction(fixture.chain.ID, fixture.action(SourceStatus, "", TargetQuery, "status"))
		id, err := fixture.workspace.Duplicate(fixture.api.ID, func(name string, attempt int) string { return name + " copy" })
		mustSucceed(t, err)
		copied := fixture.workspace.API(id)
		chain := copied.Items[3].(*Chain)
		action := chain.Values.Working().Actions[0]
		if chain.Requests[0] != copied.Items[0].ItemID() || action.From != copied.Items[0].ItemID() || action.To != copied.Items[1].ItemID() {
			t.Errorf("chain = %v, action = %+v", chain.Requests, action)
		}
	})
}

func TestChainAuthReferences(t *testing.T) {
	t.Run("ORG-011/AUTH-015/a chain used for authentication is referred to by the API and its requests", func(t *testing.T) {
		fixture := newChainFixture(t)
		token := mustChain(t, fixture.workspace, fixture.api.ID, "Login")
		auth := &Auth{Type: AuthChain, Chain: token.ID, Apply: ApplyBearer}
		fixture.api.Values.SetWorking(APIValues{Auth: auth})
		values := fixture.last.Values.Working()
		values.Auth = auth
		fixture.last.Values.SetWorking(values)
		if referencing := fixture.workspace.Referencing(token.ID); !reflect.DeepEqual(referencing, []ULID{fixture.api.ID, fixture.last.ID}) {
			t.Errorf("Referencing() = %v", referencing)
		}
	})
}
