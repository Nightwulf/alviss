package model

import (
	"slices"
	"strings"
)

// DissolveGroups replaces every group of api, including nested groups, by its
// requests in tree order, so that api contains requests only. Each request
// receives the authentication, headers and suppressed headers it inherited
// from its former groups, so that it is sent unchanged (ORG-016, SPECS
// Appendix A.10). Saved and working values are converted separately.
func (api *API) DissolveGroups() {
	var items []Item
	for _, item := range api.Items {
		items = append(items, dissolve(item, nil)...)
	}
	api.Items = items
}

// dissolve returns the requests of item, with the groups enclosing item, from
// outer to inner, transferred into them.
func dissolve(item Item, enclosing []*Group) []Item {
	group, ok := item.(*Group)
	if !ok {
		request := item.(*Request)
		if len(enclosing) > 0 {
			saved, working := request.Values.Saved(), request.Values.Working()
			transfer(&saved, enclosing, (*Tracked[GroupValues]).Saved)
			transfer(&working, enclosing, (*Tracked[GroupValues]).Working)
			request.Values = NewTracked(saved)
			request.Values.SetWorking(working)
		}
		return []Item{request}
	}
	var requests []Item
	inner := append(slices.Clone(enclosing), group)
	for _, child := range group.Items {
		requests = append(requests, dissolve(child, inner)...)
	}
	return requests
}

// transfer moves what values inherited from the groups into values, taking
// the group values with state.
func transfer(values *RequestValues, groups []*Group, state func(*Tracked[GroupValues]) GroupValues) {
	var inherited []InheritedHeader
	var suppressed []string
	for _, group := range groups {
		groupValues := state(&group.Values)
		inherited = mergeHeaders(inherited, groupValues.Headers, groupValues.SuppressHeaders, group.ID)
		suppressed = append(suppressed, groupValues.SuppressHeaders...)
	}
	if values.Auth == nil {
		values.Auth = nearestAuth(groups, state)
	}
	own := map[string]bool{}
	for _, header := range values.Headers {
		if header.Enabled && header.Name != "" {
			own[strings.ToLower(header.Name)] = true
		}
	}
	for _, name := range values.SuppressHeaders {
		own[strings.ToLower(name)] = true
	}
	var headers []Header
	defined := map[string]bool{}
	for _, header := range inherited {
		defined[strings.ToLower(header.Name)] = true
		if !own[strings.ToLower(header.Name)] {
			headers = append(headers, header.Header)
		}
	}
	values.Headers = append(headers, values.Headers...)
	for _, name := range suppressed {
		key := strings.ToLower(name)
		if !defined[key] && !own[key] {
			values.SuppressHeaders = append(values.SuppressHeaders, name)
			own[key] = true
		}
	}
}

// nearestAuth returns a copy of the authentication of the innermost group
// that defines one, or nil if none does.
func nearestAuth(groups []*Group, state func(*Tracked[GroupValues]) GroupValues) *Auth {
	for idx := len(groups) - 1; idx >= 0; idx-- {
		if auth := state(&groups[idx].Values).Auth; auth != nil {
			copied := *auth
			copied.ExtraParams = slices.Clone(auth.ExtraParams)
			return &copied
		}
	}
	return nil
}
