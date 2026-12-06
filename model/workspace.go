package model

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

var (
	// ErrNotFound reports an identifier that does not exist in the workspace.
	ErrNotFound = errors.New("element not found")
	// ErrDuplicateName reports a name that is already in use where names
	// must be unique (ORG-006).
	ErrDuplicateName = errors.New("name already in use")
	// ErrEmptyName reports an empty name.
	ErrEmptyName = errors.New("name is empty")
	// ErrInvalidMove reports a move to an impossible location.
	ErrInvalidMove = errors.New("invalid move")

	// referencePattern matches the identifier of a reference in storage form,
	// name@identifier, inside a template or a field.
	referencePattern = regexp.MustCompile(`@([0-9A-HJKMNP-TV-Z]{26})`)
	// referenceObject matches the identifier of a Reference in the canonical
	// encoding of values.
	referenceObject = regexp.MustCompile(`"id":"([0-9A-HJKMNP-TV-Z]{26})"`)
)

// Kinds of elements in the workspace tree.
const (
	KindWorkspace = "workspace"
	KindAPI       = "api"
	KindChain     = "chain"
	KindRequest   = "request"
)

// Inheritance describes the settings a request or group inherits from its
// ancestors.
type Inheritance struct {
	// Auth is the inherited authentication, nil for none. AuthFrom is the
	// identifier of the element defining it, or empty.
	Auth     *Auth
	AuthFrom ULID
	// Headers are the inherited headers in the order of their levels, from
	// the API inwards.
	Headers  []InheritedHeader
	Settings Settings
}

// InheritedHeader is a header defined by an ancestor.
type InheritedHeader struct {
	Header
	// From is the identifier of the API or group defining the header.
	From ULID
}

// location describes where an item is stored.
type location struct {
	api    *API
	parent ULID
	items  *[]Item
	index  int
}

// NewWorkspace returns an empty workspace with a new identifier.
func NewWorkspace(name string) (*Workspace, error) {
	id, err := NewULID()
	if err != nil {
		return nil, err
	}
	return &Workspace{ID: id, Name: name}, nil
}

// NewAPI returns an empty API with a new identifier and an empty base
// environment.
func NewAPI(name string) (*API, error) {
	ids, err := newIDs(2)
	if err != nil {
		return nil, err
	}
	return &API{
		ID:              ids[0],
		Name:            name,
		Values:          NewTracked(APIValues{Settings: DefaultSettings()}),
		BaseEnvironment: &Environment{ID: ids[1], Values: NewTracked(EnvironmentValues{})},
	}, nil
}

// NewChain returns an empty chain with a new identifier.
func NewChain(name string) (*Chain, error) {
	id, err := NewULID()
	if err != nil {
		return nil, err
	}
	return &Chain{ID: id, Name: name, Values: NewTracked(ChainValues{})}, nil
}

// NewRequest returns a GET request without body with a new identifier.
func NewRequest(name string) (*Request, error) {
	id, err := NewULID()
	if err != nil {
		return nil, err
	}
	return &Request{ID: id, Name: name, Values: NewTracked(RequestValues{Method: "GET", Body: Body{Type: BodyNone}})}, nil
}

// AddAPI appends a new API named name.
func (workspace *Workspace) AddAPI(name string) (*API, error) {
	if err := workspace.checkAPIName(name, ""); err != nil {
		return nil, err
	}
	api, err := NewAPI(name)
	if err != nil {
		return nil, err
	}
	workspace.APIs = append(workspace.APIs, api)
	return api, nil
}

// InsertAPI appends api, which must not belong to a workspace yet, for
// example an imported one (XCH-005).
func (workspace *Workspace) InsertAPI(api *API) error {
	if err := workspace.checkAPIName(api.Name, ""); err != nil {
		return err
	}
	workspace.APIs = append(workspace.APIs, api)
	return nil
}

// AddChain appends a new chain named name to the API parent. Chains are not
// nested (ORG-013).
func (workspace *Workspace) AddChain(parent ULID, name string) (*Chain, error) {
	api := workspace.API(parent)
	if api == nil {
		if _, ok := workspace.find(parent); !ok {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, parent)
		}
		return nil, fmt.Errorf("%w: a chain can only be created directly in an API", ErrInvalidMove)
	}
	if err := checkChainName(api, name, ""); err != nil {
		return nil, err
	}
	chain, err := NewChain(name)
	if err != nil {
		return nil, err
	}
	api.Items = append(api.Items, chain)
	return chain, nil
}

// AddRequest appends a new request named name to the API or chain parent.
func (workspace *Workspace) AddRequest(parent ULID, name string) (*Request, error) {
	items, api, err := workspace.container(parent)
	if err != nil {
		return nil, err
	}
	if err := checkRequestName(api, name, ""); err != nil {
		return nil, err
	}
	request, err := NewRequest(name)
	if err != nil {
		return nil, err
	}
	*items = append(*items, request)
	return request, nil
}

// Rename renames the API, chain or request id. It keeps the identifier
// (ORG-004).
func (workspace *Workspace) Rename(id ULID, name string) error {
	if api := workspace.API(id); api != nil {
		if err := workspace.checkAPIName(name, id); err != nil {
			return err
		}
		api.Name = name
		return nil
	}
	place, ok := workspace.find(id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	switch item := (*place.items)[place.index].(type) {
	case *Chain:
		if err := checkChainName(place.api, name, id); err != nil {
			return err
		}
		item.Name = name
	case *Request:
		if err := checkRequestName(place.api, name, id); err != nil {
			return err
		}
		item.Name = name
	}
	return nil
}

// Move moves the element id to position within parent. An API is moved
// within the workspace, whose identifier is then parent. A chain is moved into
// an API, a request into an API or chain of any API. Identifiers stay unchanged, so
// that all references stay valid (ORG-004, ORG-007).
func (workspace *Workspace) Move(id, parent ULID, position int) error {
	if from := workspace.apiIndex(id); from >= 0 {
		if parent != workspace.ID {
			return fmt.Errorf("%w: an API can only be moved within the workspace", ErrInvalidMove)
		}
		api := workspace.APIs[from]
		workspace.APIs = append(workspace.APIs[:from], workspace.APIs[from+1:]...)
		workspace.APIs = insertAt(workspace.APIs, clamp(position, len(workspace.APIs)), api)
		return nil
	}
	place, ok := workspace.find(id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	item := (*place.items)[place.index]
	if parent == id || containsID(item, parent) || workspace.Kind(parent) == KindChain {
		return fmt.Errorf("%w: an element cannot be moved into itself or a chain", ErrInvalidMove)
	}
	targetItems, targetAPI, err := workspace.container(parent)
	if err != nil {
		return err
	}
	if _, isChain := item.(*Chain); isChain && targetAPI != place.api {
		// A chain refers to requests of its API only (ORG-018).
		return fmt.Errorf("%w: a chain stays in its API", ErrInvalidMove)
	}
	if targetAPI != place.api {
		for _, name := range requestNames(item) {
			if err := checkRequestName(targetAPI, name, ""); err != nil {
				return err
			}
		}
	}
	*place.items = append((*place.items)[:place.index], (*place.items)[place.index+1:]...)
	*targetItems = insertAt(*targetItems, clamp(position, len(*targetItems)), item)
	if targetAPI != place.api {
		moved := map[ULID]bool{}
		collectItemIDs(item, moved)
		removeReferences(place.api, moved)
	}
	return nil
}

// Duplicate inserts a copy of the API, chain or request id after the original
// and returns the identifier of the copy. The copy and all its descendants
// receive new identifiers (ORG-010); references among them are rewritten.
// copyName returns the name of a copy for the given attempt, starting with 1,
// until it is unique where names must be unique.
func (workspace *Workspace) Duplicate(id ULID, copyName func(name string, attempt int) string) (ULID, error) {
	if from := workspace.apiIndex(id); from >= 0 {
		original := workspace.APIs[from]
		copied, err := copyAPI(original)
		if err != nil {
			return "", err
		}
		copied.Name = uniqueName(original.Name, copyName, func(name string) bool {
			return workspace.checkAPIName(name, "") != nil
		})
		workspace.APIs = insertAt(workspace.APIs, from+1, copied)
		return copied.ID, nil
	}
	place, ok := workspace.find(id)
	if !ok {
		return "", fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	copied, err := copyItem((*place.items)[place.index])
	if err != nil {
		return "", err
	}
	taken := func(name string) bool { return checkRequestName(place.api, name, "") != nil }
	renameCopies(copied, copyName, taken)
	if chain, isChain := copied.(*Chain); isChain {
		original := (*place.items)[place.index].ItemName()
		chain.Name = uniqueName(original, copyName, func(name string) bool { return checkChainName(place.api, name, "") != nil })
	}
	*place.items = insertAt(*place.items, place.index+1, copied)
	return copied.ItemID(), nil
}

// Delete removes the API, chain or request id with all its descendants. The
// actions of chains that refer to a removed request are removed as well.
func (workspace *Workspace) Delete(id ULID) error {
	if from := workspace.apiIndex(id); from >= 0 {
		workspace.APIs = append(workspace.APIs[:from], workspace.APIs[from+1:]...)
		return nil
	}
	place, ok := workspace.find(id)
	if !ok {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	removed := map[ULID]bool{}
	collectItemIDs((*place.items)[place.index], removed)
	*place.items = append((*place.items)[:place.index], (*place.items)[place.index+1:]...)
	removeReferences(place.api, removed)
	return nil
}

// Referencing returns the identifiers of the APIs, chains and requests outside
// the element id that reference id or one of its descendants (ORG-011).
func (workspace *Workspace) Referencing(id ULID) []ULID {
	targets := map[ULID]bool{}
	if api := workspace.API(id); api != nil {
		collectAPIIDs(api, targets)
	} else if place, ok := workspace.find(id); ok {
		collectItemIDs((*place.items)[place.index], targets)
	} else if declaration, _, _ := workspace.Declaration(id); declaration != nil {
		targets[id] = true
	} else {
		return nil
	}
	var result []ULID
	references := func(owner ULID, texts []string) {
		if targets[owner] {
			return
		}
		for _, text := range texts {
			for _, match := range referencePattern.FindAllStringSubmatch(text, -1) {
				if targets[ULID(match[1])] {
					result = append(result, owner)
					return
				}
			}
		}
	}
	for _, api := range workspace.APIs {
		references(api.ID, append(valueTexts(api.Values.saved, api.Values.working), chainAuthTexts(api.Values.saved.Auth, api.Values.working.Auth)...))
		for _, environment := range allEnvironments(api) {
			references(environment.ID, environmentTexts(environment))
		}
		walkItems(api.Items, func(item Item) {
			texts := itemTexts(item)
			if request, ok := item.(*Request); ok {
				texts = append(texts, chainAuthTexts(request.Values.saved.Auth, request.Values.working.Auth)...)
			}
			references(item.ItemID(), texts)
			listed := len(result) > 0 && result[len(result)-1] == item.ItemID()
			if chain, ok := item.(*Chain); ok && !listed && !targets[chain.ID] && actionsRefer(chain, targets) {
				result = append(result, chain.ID)
			}
		})
	}
	return result
}

// chainAuthTexts returns the chains the authentications of type chain refer
// to in the form of a stored reference, so that they are found like
// references in templates (ORG-011, AUTH-015).
func chainAuthTexts(auths ...*Auth) []string {
	var texts []string
	for _, auth := range auths {
		if auth != nil && auth.Type == AuthChain {
			texts = append(texts, "chain@"+string(auth.Chain))
		}
	}
	return texts
}

// actionsRefer reports whether chain refers to one of targets, as request
// of the chain or in an action.
func actionsRefer(chain *Chain, targets map[ULID]bool) bool {
	for _, request := range chain.Requests {
		if targets[request] {
			return true
		}
	}
	for _, values := range []ChainValues{chain.Values.saved, chain.Values.working} {
		for _, action := range values.Actions {
			if targets[action.From] || targets[action.To] {
				return true
			}
		}
	}
	return false
}

// API returns the API id, or nil.
func (workspace *Workspace) API(id ULID) *API {
	if idx := workspace.apiIndex(id); idx >= 0 {
		return workspace.APIs[idx]
	}
	return nil
}

// Item returns the group or request id and the API containing it.
func (workspace *Workspace) Item(id ULID) (Item, *API) {
	place, ok := workspace.find(id)
	if !ok {
		return nil, nil
	}
	return (*place.items)[place.index], place.api
}

// Request returns the request id, or nil.
func (workspace *Workspace) Request(id ULID) *Request {
	item, _ := workspace.Item(id)
	request, _ := item.(*Request)
	return request
}

// Parent returns the identifier of the API or group containing the item id,
// or of the workspace for an API.
func (workspace *Workspace) Parent(id ULID) (ULID, bool) {
	if workspace.apiIndex(id) >= 0 {
		return workspace.ID, true
	}
	place, ok := workspace.find(id)
	return place.parent, ok
}

// Kind returns the kind of the element id, or an empty string.
func (workspace *Workspace) Kind(id ULID) string {
	switch {
	case id == workspace.ID:
		return KindWorkspace
	case workspace.apiIndex(id) >= 0:
		return KindAPI
	}
	switch item, _ := workspace.Item(id); item.(type) {
	case *Chain:
		return KindChain
	case *Request:
		return KindRequest
	}
	if declaration, _, secret := workspace.Declaration(id); declaration != nil {
		if secret {
			return KindSecret
		}
		return KindVariable
	}
	if environment, _ := workspace.Environment(id); environment != nil {
		return KindEnvironment
	}
	return ""
}

// ElementName returns the name of the element id, or an empty string.
func (workspace *Workspace) ElementName(id ULID) string {
	if id == workspace.ID {
		return workspace.Name
	}
	if api := workspace.API(id); api != nil {
		return api.Name
	}
	if item, _ := workspace.Item(id); item != nil {
		return item.ItemName()
	}
	if declaration, _, _ := workspace.Declaration(id); declaration != nil {
		return declaration.Name
	}
	if environment, _ := workspace.Environment(id); environment != nil {
		return environment.Name
	}
	return ""
}

// Modified reports whether any element has unsaved values.
func (workspace *Workspace) Modified() bool {
	modified := false
	workspace.walkTracked(func(tracked interface{ Modified() bool }) {
		modified = modified || tracked.Modified()
	})
	return modified
}

// Commit makes the working state of every element its saved state.
func (workspace *Workspace) Commit() {
	for _, api := range workspace.APIs {
		api.Values.Commit()
		for _, environment := range allEnvironments(api) {
			environment.Values.Commit()
		}
		walkItems(api.Items, func(item Item) {
			switch typed := item.(type) {
			case *Group:
				typed.Values.Commit()
			case *Chain:
				typed.Values.Commit()
			case *Request:
				typed.Values.Commit()
			}
		})
	}
}

// Inherited returns what the group or request id inherits from its ancestors.
func (workspace *Workspace) Inherited(id ULID) (Inheritance, bool) {
	return workspace.InheritedIn(id, "")
}

// InheritedIn returns what the group or request id inherits from its
// ancestors while the environment active is active. The headers of the
// environments come first, so that every level of the API takes precedence
// over them (ENV-012).
func (workspace *Workspace) InheritedIn(id, active ULID) (Inheritance, bool) {
	place, ok := workspace.find(id)
	if !ok {
		return Inheritance{}, false
	}
	apiValues := place.api.Values.Working()
	inheritance := Inheritance{Settings: apiValues.Settings}
	if apiValues.Auth != nil && apiValues.Auth.Type != AuthNone {
		inheritance.Auth, inheritance.AuthFrom = apiValues.Auth, place.api.ID
	}
	inheritance.Headers = mergeHeaders(place.api.EnvironmentHeaders(active), apiValues.Headers, nil, place.api.ID)
	for _, group := range workspace.ancestors(place.api, id) {
		values := group.Values.Working()
		if values.Auth != nil {
			inheritance.Auth, inheritance.AuthFrom = values.Auth, group.ID
			if values.Auth.Type == AuthNone {
				inheritance.Auth = nil
			}
		}
		inheritance.Headers = mergeHeaders(inheritance.Headers, values.Headers, values.SuppressHeaders, group.ID)
	}
	return inheritance, true
}

func (workspace *Workspace) walkTracked(visit func(interface{ Modified() bool })) {
	for _, api := range workspace.APIs {
		visit(&api.Values)
		for _, environment := range allEnvironments(api) {
			visit(&environment.Values)
		}
		walkItems(api.Items, func(item Item) { visit(item) })
	}
}

func (workspace *Workspace) checkAPIName(name string, except ULID) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyName
	}
	for _, api := range workspace.APIs {
		if api.ID != except && api.Name == name {
			return fmt.Errorf("%w: API %q", ErrDuplicateName, name)
		}
	}
	return nil
}

func (workspace *Workspace) apiIndex(id ULID) int {
	for idx, api := range workspace.APIs {
		if api.ID == id {
			return idx
		}
	}
	return -1
}

// container returns the item list of the API or group id and its API.
func (workspace *Workspace) container(id ULID) (*[]Item, *API, error) {
	if api := workspace.API(id); api != nil {
		return &api.Items, api, nil
	}
	if place, ok := workspace.find(id); ok {
		if group, isGroup := (*place.items)[place.index].(*Group); isGroup {
			return &group.Items, place.api, nil
		}
	}
	return nil, nil, fmt.Errorf("%w: no API %s", ErrNotFound, id)
}

func (workspace *Workspace) find(id ULID) (location, bool) {
	for _, api := range workspace.APIs {
		if place, ok := findIn(api, api.ID, &api.Items, id); ok {
			return place, true
		}
	}
	return location{}, false
}

// ancestors returns the groups enclosing the item id from outer to inner.
func (workspace *Workspace) ancestors(api *API, id ULID) []*Group {
	var path []*Group
	var search func(items []Item) bool
	search = func(items []Item) bool {
		for _, item := range items {
			if item.ItemID() == id {
				return true
			}
			if group, ok := item.(*Group); ok {
				path = append(path, group)
				if search(group.Items) {
					return true
				}
				path = path[:len(path)-1]
			}
		}
		return false
	}
	search(api.Items)
	return path
}

func findIn(api *API, parent ULID, items *[]Item, id ULID) (location, bool) {
	for idx, item := range *items {
		if item.ItemID() == id {
			return location{api: api, parent: parent, items: items, index: idx}, true
		}
		if group, ok := item.(*Group); ok {
			if place, found := findIn(api, group.ID, &group.Items, id); found {
				return place, true
			}
		}
	}
	return location{}, false
}

func checkRequestName(api *API, name string, except ULID) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyName
	}
	var err error
	walkItems(api.Items, func(item Item) {
		if request, ok := item.(*Request); ok && request.ID != except && request.Name == name {
			err = fmt.Errorf("%w: request %q in API %q", ErrDuplicateName, name, api.Name)
		}
	})
	return err
}

// checkChainName reports whether name can be the name of a chain of api other
// than except: it must not be empty and unique among the chains of the API.
func checkChainName(api *API, name string, except ULID) error {
	if strings.TrimSpace(name) == "" {
		return ErrEmptyName
	}
	for _, item := range api.Items {
		if chain, ok := item.(*Chain); ok && chain.ID != except && chain.Name == name {
			return fmt.Errorf("%w: chain %q in API %q", ErrDuplicateName, name, api.Name)
		}
	}
	return nil
}

func walkItems(items []Item, visit func(Item)) {
	for _, item := range items {
		visit(item)
		if group, ok := item.(*Group); ok {
			walkItems(group.Items, visit)
		}
	}
}

func allEnvironments(api *API) []*Environment {
	environments := api.Environments
	if api.BaseEnvironment != nil {
		environments = append([]*Environment{api.BaseEnvironment}, environments...)
	}
	return environments
}

func containsID(item Item, id ULID) bool {
	found := false
	if group, ok := item.(*Group); ok {
		walkItems(group.Items, func(child Item) { found = found || child.ItemID() == id })
	}
	return found
}

func requestNames(item Item) []string {
	var names []string
	walkItems([]Item{item}, func(child Item) {
		if request, ok := child.(*Request); ok {
			names = append(names, request.Name)
		}
	})
	return names
}

func uniqueName(name string, copyName func(string, int) string, taken func(string) bool) string {
	for attempt := 1; ; attempt++ {
		if candidate := copyName(name, attempt); !taken(candidate) {
			return candidate
		}
	}
}

// renameCopies gives the copied item and every copied request a unique name.
// Requests are renamed only if their name is taken.
func renameCopies(item Item, copyName func(string, int) string, taken func(string) bool) {
	assigned := map[string]bool{}
	isTaken := func(name string) bool { return taken(name) || assigned[name] }
	walkItems([]Item{item}, func(child Item) {
		switch typed := child.(type) {
		case *Request:
			if child == item || isTaken(typed.Name) {
				typed.Name = uniqueName(typed.Name, copyName, isTaken)
			}
			assigned[typed.Name] = true
		case *Group:
			if child == item {
				typed.Name = copyName(typed.Name, 1)
			}
		}
	})
}

// EffectiveAuth returns the authentication applied to an element that
// defines own, whose identifier is id, and the identifier of the element
// defining it (AUTH-003, AUTH-004). It returns nil for no authentication.
func EffectiveAuth(inheritance Inheritance, own *Auth, id ULID) (*Auth, ULID) {
	if own == nil {
		return inheritance.Auth, inheritance.AuthFrom
	}
	if own.Type == AuthNone {
		return nil, id
	}
	return own, id
}

// EffectiveHeaders returns the headers sent with a request that defines own
// and suppresses the inherited headers named in suppressed (HTTP-022,
// HTTP-023).
func EffectiveHeaders(inherited []InheritedHeader, own []Header, suppressed []string) []Header {
	merged := mergeHeaders(inherited, own, suppressed, "")
	headers := make([]Header, 0, len(merged))
	for _, header := range merged {
		headers = append(headers, header.Header)
	}
	return headers
}

// mergeHeaders applies the headers of one level to the headers inherited from
// the levels above: suppressed headers are removed, and enabled headers
// defined on the level replace inherited headers of the same name. Names are
// compared case-insensitively.
func mergeHeaders(inherited []InheritedHeader, defined []Header, suppressed []string, from ULID) []InheritedHeader {
	replaced := map[string]bool{}
	for _, name := range suppressed {
		replaced[strings.ToLower(name)] = true
	}
	for _, header := range defined {
		if header.Enabled && header.Name != "" {
			replaced[strings.ToLower(header.Name)] = true
		}
	}
	var merged []InheritedHeader
	for _, header := range inherited {
		if !replaced[strings.ToLower(header.Name)] {
			merged = append(merged, header)
		}
	}
	for _, header := range defined {
		if header.Enabled && header.Name != "" {
			merged = append(merged, InheritedHeader{Header: header, From: from})
		}
	}
	return merged
}

func insertAt[T any](list []T, position int, value T) []T {
	list = append(list, value)
	copy(list[position+1:], list[position:])
	list[position] = value
	return list
}

func clamp(position, length int) int {
	return min(max(position, 0), length)
}

func newIDs(count int) ([]ULID, error) {
	ids := make([]ULID, count)
	for idx := range ids {
		id, err := NewULID()
		if err != nil {
			return nil, err
		}
		ids[idx] = id
	}
	return ids, nil
}

func collectAPIIDs(api *API, ids map[ULID]bool) {
	ids[api.ID] = true
	for _, declaration := range append(append([]*Declaration{}, api.Variables...), api.Secrets...) {
		ids[declaration.ID] = true
	}
	for _, environment := range allEnvironments(api) {
		ids[environment.ID] = true
	}
	for _, item := range api.Items {
		collectItemIDs(item, ids)
	}
}

func collectItemIDs(item Item, ids map[ULID]bool) {
	walkItems([]Item{item}, func(child Item) {
		ids[child.ItemID()] = true
		switch typed := child.(type) {
		case *Request:
			for _, values := range []RequestValues{typed.Values.saved, typed.Values.working} {
				for _, extraction := range values.Extractions {
					ids[extraction.ID] = true
				}
			}
		case *Chain:
			for _, values := range []ChainValues{typed.Values.saved, typed.Values.working} {
				for _, action := range values.Actions {
					ids[action.ID] = true
				}
			}
		}
	})
}

// environmentTexts returns all strings of the environment's values that can
// hold references. The variables its values belong to are left out, because
// these values are removed together with their variable.
func environmentTexts(environment *Environment) []string {
	var texts []string
	for _, values := range []EnvironmentValues{environment.Values.Saved(), environment.Values.Working()} {
		for idx := range values.Values {
			values.Values[idx].Variable = Reference{}
		}
		texts = append(texts, valueTexts(values)...)
	}
	return texts
}

func itemTexts(item Item) []string {
	switch typed := item.(type) {
	case *Group:
		return valueTexts(typed.Values.saved, typed.Values.working)
	case *Request:
		return valueTexts(typed.Values.saved, typed.Values.working)
	}
	return nil
}

// valueTexts returns the canonical encodings of values. References appear in
// them in storage form or as Reference objects, whose identifiers are
// rewritten to storage form for matching.
func valueTexts(values ...any) []string {
	texts := make([]string, 0, len(values))
	for _, value := range values {
		text := string(canonical(value))
		text = referenceObject.ReplaceAllString(text, "@$1")
		texts = append(texts, text)
	}
	return texts
}
