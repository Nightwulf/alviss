package model

import (
	"errors"
	"fmt"
	"strings"

	"nightwulf.org/alviss/jsonpath"
)

var (
	// ErrPathNotSingular reports a JSONPath of an action that can select
	// more than one value (CHN-004).
	ErrPathNotSingular = errors.New("the path must select exactly one value")
	// ErrInvalidPath reports a JSONPath of an action that cannot be parsed.
	ErrInvalidPath = errors.New("invalid JSONPath")
	// ErrMissingName reports an action without header or parameter name.
	ErrMissingName = errors.New("the name is missing")
	// ErrNotBefore reports an action whose source request does not come
	// before its target request in the chain (CHN-018).
	ErrNotBefore = errors.New("the source request does not come before the target request")
	// ErrInChain reports a request that a chain refers to already (ORG-018).
	ErrInChain = errors.New("the request is already in the chain")
	// ErrInvalidKind reports an unknown source or target of an action.
	ErrInvalidKind = errors.New("unknown source or target")
)

// index returns the position of the request id in chain, or -1.
func (chain *Chain) index(id ULID) int {
	for idx, request := range chain.Requests {
		if request == id {
			return idx
		}
	}
	return -1
}

// Precedes reports whether the request from comes before the request to in
// chain (CHN-018).
func (chain *Chain) Precedes(from, to ULID) bool {
	fromIndex, toIndex := chain.index(from), chain.index(to)
	return fromIndex >= 0 && toIndex > fromIndex
}

// InvalidActions returns the identifiers of the working actions of chain
// whose source request no longer precedes their target request (CHN-018).
func (chain *Chain) InvalidActions() []ULID {
	var invalid []ULID
	for _, action := range chain.Values.Working().Actions {
		if !chain.Precedes(action.From, action.To) {
			invalid = append(invalid, action.ID)
		}
	}
	return invalid
}

// CheckAction reports why action cannot be saved in chain, or nil
// (CHN-004, CHN-016, CHN-018).
func CheckAction(chain *Chain, action Action) error {
	if !chain.Precedes(action.From, action.To) {
		return ErrNotBefore
	}
	switch action.Source {
	case SourceBody:
		if err := checkSingular(action.SourceExpression); err != nil {
			return err
		}
	case SourceHeader:
		if strings.TrimSpace(action.SourceExpression) == "" {
			return ErrMissingName
		}
	case SourceStatus:
	default:
		return fmt.Errorf("%w: source %q", ErrInvalidKind, action.Source)
	}
	switch action.Target {
	case TargetBody:
		return checkSingular(action.TargetExpression)
	case TargetQuery, TargetHeader:
		if strings.TrimSpace(action.TargetExpression) == "" {
			return ErrMissingName
		}
		return nil
	}
	return fmt.Errorf("%w: target %q", ErrInvalidKind, action.Target)
}

func checkSingular(path string) error {
	query, err := jsonpath.Parse(path)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrInvalidPath, err)
	}
	if !query.Singular() {
		return ErrPathNotSingular
	}
	return nil
}

// SetAction checks action and stores it in the working values of the chain
// id: a new action if its identifier is empty, which then receives one,
// otherwise in place of the action with its identifier. It returns the
// stored action.
func (workspace *Workspace) SetAction(id ULID, action Action) (Action, error) {
	chain, err := workspace.chain(id)
	if err != nil {
		return Action{}, err
	}
	if err := CheckAction(chain, action); err != nil {
		return Action{}, err
	}
	values := chain.Values.Working()
	if action.ID == "" {
		if action.ID, err = NewULID(); err != nil {
			// not testable: see NewULID.
			return Action{}, err
		}
		values.Actions = append(values.Actions, action)
	} else {
		found := false
		for idx := range values.Actions {
			if values.Actions[idx].ID == action.ID {
				values.Actions[idx], found = action, true
			}
		}
		if !found {
			return Action{}, fmt.Errorf("%w: action %s", ErrNotFound, action.ID)
		}
	}
	chain.Values.SetWorking(values)
	return action, nil
}

// DeleteAction removes the action actionID from the working values of the
// chain id.
func (workspace *Workspace) DeleteAction(id, actionID ULID) error {
	chain, err := workspace.chain(id)
	if err != nil {
		return err
	}
	values := chain.Values.Working()
	kept := values.Actions[:0:0]
	for _, action := range values.Actions {
		if action.ID != actionID {
			kept = append(kept, action)
		}
	}
	if len(kept) == len(values.Actions) {
		return fmt.Errorf("%w: action %s", ErrNotFound, actionID)
	}
	values.Actions = kept
	chain.Values.SetWorking(values)
	return nil
}

// Chain returns the chain id and its API, or nil.
func (workspace *Workspace) Chain(id ULID) (*Chain, *API) {
	item, api := workspace.Item(id)
	chain, ok := item.(*Chain)
	if !ok {
		return nil, nil
	}
	return chain, api
}

func (workspace *Workspace) chain(id ULID) (*Chain, error) {
	chain, _ := workspace.Chain(id)
	if chain == nil {
		return nil, fmt.Errorf("%w: chain %s", ErrNotFound, id)
	}
	return chain, nil
}

// AddToChain adds a reference to the request of the same API to the chain
// id at position (CHN-014). The request stays where it is.
func (workspace *Workspace) AddToChain(id, request ULID, position int) error {
	chain, api := workspace.Chain(id)
	if chain == nil {
		return fmt.Errorf("%w: chain %s", ErrNotFound, id)
	}
	if target, owner := workspace.Item(request); owner != api || target == nil || workspace.Kind(request) != KindRequest {
		return fmt.Errorf("%w: only a request of the API of the chain can be added", ErrInvalidMove)
	}
	if chain.index(request) >= 0 {
		return ErrInChain
	}
	chain.Requests = insertAt(chain.Requests, clamp(position, len(chain.Requests)), request)
	return nil
}

// MoveInChain moves the reference to the request within the chain id to
// position (CHN-014).
func (workspace *Workspace) MoveInChain(id, request ULID, position int) error {
	chain, err := workspace.chain(id)
	if err != nil {
		return err
	}
	from := chain.index(request)
	if from < 0 {
		return fmt.Errorf("%w: request %s in chain %s", ErrNotFound, request, id)
	}
	chain.Requests = append(chain.Requests[:from], chain.Requests[from+1:]...)
	chain.Requests = insertAt(chain.Requests, clamp(position, len(chain.Requests)), request)
	return nil
}

// RemoveFromChain removes the reference to the request from the chain id
// together with the actions that refer to it; the request is kept
// (CHN-014, CHN-018).
func (workspace *Workspace) RemoveFromChain(id, request ULID) error {
	chain, err := workspace.chain(id)
	if err != nil {
		return err
	}
	from := chain.index(request)
	if from < 0 {
		return fmt.Errorf("%w: request %s in chain %s", ErrNotFound, request, id)
	}
	chain.Requests = append(chain.Requests[:from], chain.Requests[from+1:]...)
	removeActions(chain, map[ULID]bool{request: true})
	return nil
}

// Chains returns the chains of api that refer to the request id.
func (api *API) Chains(id ULID) []*Chain {
	var chains []*Chain
	for _, item := range api.Items {
		if chain, ok := item.(*Chain); ok && chain.index(id) >= 0 {
			chains = append(chains, chain)
		}
	}
	return chains
}

// removeReferences removes the references to the requests ids and the
// actions that refer to them from every chain of api (CHN-021).
func removeReferences(api *API, ids map[ULID]bool) {
	for _, item := range api.Items {
		chain, ok := item.(*Chain)
		if !ok {
			continue
		}
		kept := chain.Requests[:0:0]
		for _, request := range chain.Requests {
			if !ids[request] {
				kept = append(kept, request)
			}
		}
		chain.Requests = kept
		removeActions(chain, ids)
	}
}

// removeActions removes the actions that refer to one of the requests ids
// from the saved and working values of chain.
func removeActions(chain *Chain, ids map[ULID]bool) {
	chain.Values.Update(func(values *ChainValues) {
		kept := values.Actions[:0:0]
		for _, action := range values.Actions {
			if !ids[action.From] && !ids[action.To] {
				kept = append(kept, action)
			}
		}
		values.Actions = kept
	})
}
