package model

import (
	"encoding/json"
	"strings"
)

// copyAPI returns a copy of api in which every identifier is new and every
// reference to an element of api refers to its copy.
func copyAPI(api *API) (*API, error) {
	ids := map[ULID]bool{}
	collectAPIIDs(api, ids)
	mapping, err := newMapping(ids)
	if err != nil {
		return nil, err
	}
	copied := &API{
		ID:     mapping[api.ID],
		Name:   api.Name,
		Values: remapTracked(api.Values, mapping),
		Items:  make([]Item, 0, len(api.Items)),
	}
	for _, declaration := range api.Variables {
		copied.Variables = append(copied.Variables, &Declaration{ID: mapping[declaration.ID], Name: declaration.Name})
	}
	for _, declaration := range api.Secrets {
		copied.Secrets = append(copied.Secrets, &Declaration{ID: mapping[declaration.ID], Name: declaration.Name})
	}
	if api.BaseEnvironment != nil {
		copied.BaseEnvironment = copyEnvironment(api.BaseEnvironment, mapping)
	}
	for _, environment := range api.Environments {
		copied.Environments = append(copied.Environments, copyEnvironment(environment, mapping))
	}
	for _, item := range api.Items {
		copied.Items = append(copied.Items, remapItem(item, mapping))
	}
	return copied, nil
}

// copyItem returns a copy of item in which every identifier is new and every
// reference to an element of item refers to its copy.
func copyItem(item Item) (Item, error) {
	ids := map[ULID]bool{}
	collectItemIDs(item, ids)
	mapping, err := newMapping(ids)
	if err != nil {
		return nil, err
	}
	return remapItem(item, mapping), nil
}

func newMapping(ids map[ULID]bool) (map[ULID]ULID, error) {
	mapping := make(map[ULID]ULID, len(ids))
	for id := range ids {
		replacement, err := NewULID()
		if err != nil {
			return nil, err
		}
		mapping[id] = replacement
	}
	return mapping, nil
}

func copyEnvironment(environment *Environment, mapping map[ULID]ULID) *Environment {
	return &Environment{
		ID:     mapping[environment.ID],
		Name:   environment.Name,
		Values: remapTracked(environment.Values, mapping),
	}
}

func remapItem(item Item, mapping map[ULID]ULID) Item {
	switch typed := item.(type) {
	case *Group:
		copied := &Group{ID: mapping[typed.ID], Name: typed.Name, Values: remapTracked(typed.Values, mapping)}
		for _, child := range typed.Items {
			copied.Items = append(copied.Items, remapItem(child, mapping))
		}
		return copied
	case *Chain:
		// The requests a chain refers to are copied only together with
		// their API; otherwise the copy refers to the same requests.
		copied := &Chain{ID: mapping[typed.ID], Name: typed.Name, Values: remapTracked(typed.Values, mapping)}
		for _, id := range typed.Requests {
			if replacement, ok := mapping[id]; ok {
				id = replacement
			}
			copied.Requests = append(copied.Requests, id)
		}
		return copied
	case *Request:
		return &Request{ID: mapping[typed.ID], Name: typed.Name, Values: remapTracked(typed.Values, mapping)}
	}
	return item
}

func remapTracked[T any](tracked Tracked[T], mapping map[ULID]ULID) Tracked[T] {
	return Tracked[T]{saved: remap(tracked.saved, mapping), working: remap(tracked.working, mapping)}
}

// remap returns a copy of values in which every identifier of mapping, as
// own identifier or in a reference, is replaced by its new identifier.
func remap[T any](values T, mapping map[ULID]ULID) T {
	replacements := make([]string, 0, 2*len(mapping))
	for from, to := range mapping {
		replacements = append(replacements, string(from), string(to))
	}
	text := strings.NewReplacer(replacements...).Replace(string(canonical(values)))
	var copied T
	if err := json.Unmarshal([]byte(text), &copied); err != nil {
		panic("model: values are not plain data: " + err.Error())
	}
	return copied
}
