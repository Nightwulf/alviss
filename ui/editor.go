package ui

import (
	"strings"

	"nightwulf.org/alviss/model"
)

// workspaceSnapshot is the workspace tree as shown by the bridge, see
// bridge_set_workspace in bridge.h.
type workspaceSnapshot struct {
	Open           bool        `json:"open"`
	Title          string      `json:"title,omitempty"`
	ReadOnly       bool        `json:"read_only,omitempty"`
	Modified       bool        `json:"modified,omitempty"`
	Nodes          []treeEntry `json:"nodes,omitempty"`
	Expanded       []string    `json:"expanded,omitempty"`
	ResetExpansion bool        `json:"reset_expansion,omitempty"`
	Selected       string      `json:"selected,omitempty"`
}

type treeEntry struct {
	ID       string      `json:"id"`
	Kind     string      `json:"kind"`
	Name     string      `json:"name"`
	Modified bool        `json:"modified,omitempty"`
	Children []treeEntry `json:"children,omitempty"`
}

// requestEditorView is a request as loaded into the request editor, see
// bridge_show_request in bridge.h.
type requestEditorView struct {
	ID           string      `json:"id"`
	Name         string      `json:"name,omitempty"`
	Modified     bool        `json:"modified,omitempty"`
	Method       string      `json:"method,omitempty"`
	URL          string      `json:"url,omitempty"`
	Query        []editorRow `json:"query,omitempty"`
	Headers      []editorRow `json:"headers,omitempty"`
	Body         string      `json:"body,omitempty"`
	BodyEditable bool        `json:"body_editable,omitempty"`
}

// treeEntries returns the workspace tree with the modification marks of its
// elements (WS-006).
func treeEntries(workspace *model.Workspace) []treeEntry {
	entries := make([]treeEntry, 0, len(workspace.APIs))
	for _, api := range workspace.APIs {
		modified := api.Values.Modified()
		for _, environment := range append([]*model.Environment{api.BaseEnvironment}, api.Environments...) {
			modified = modified || (environment != nil && environment.Values.Modified())
		}
		entries = append(entries, treeEntry{
			ID: string(api.ID), Kind: model.KindAPI, Name: api.Name, Modified: modified,
			Children: itemEntries(api.Items),
		})
	}
	return entries
}

func itemEntries(items []model.Item) []treeEntry {
	entries := make([]treeEntry, 0, len(items))
	for _, item := range items {
		entry := treeEntry{ID: string(item.ItemID()), Name: item.ItemName(), Modified: item.Modified(), Kind: model.KindRequest}
		if group, ok := item.(*model.Group); ok {
			entry.Kind = model.KindGroup
			entry.Children = itemEntries(group.Items)
		}
		entries = append(entries, entry)
	}
	return entries
}

// editorView returns the working values of request for the editor. Bodies
// of the types none, JSON, XML and text are edited as text.
func editorView(request *model.Request) requestEditorView {
	values := request.Values.Working()
	view := requestEditorView{
		ID:       string(request.ID),
		Name:     request.Name,
		Modified: request.Modified(),
		Method:   values.Method,
		URL:      values.URL,
		Query:    toRows(values.Query),
		Headers:  toRows(values.Headers),
	}
	switch values.Body.Type {
	case "", model.BodyNone:
		view.BodyEditable = true
	case model.BodyJSON, model.BodyXML, model.BodyText:
		view.BodyEditable = true
		view.Body = strings.Join(values.Body.Lines, "\n")
	}
	return view
}

// applyEditor stores the editor state in values. Values the editor does not
// show stay unchanged. A text body typed into a request without body becomes
// a text body; an emptied body becomes no body.
func applyEditor(values *model.RequestValues, state editorState) {
	values.Method = state.Method
	values.URL = state.URL
	values.Query = fromRows(state.Query)
	values.Headers = fromRows(state.Headers)
	switch values.Body.Type {
	case "", model.BodyNone, model.BodyJSON, model.BodyXML, model.BodyText:
		if state.Body == "" {
			values.Body = model.Body{Type: model.BodyNone}
			return
		}
		if values.Body.Type == "" || values.Body.Type == model.BodyNone {
			values.Body.Type = model.BodyText
		}
		values.Body.Lines = strings.Split(state.Body, "\n")
	}
}

func toRows(headers []model.Header) []editorRow {
	rows := make([]editorRow, 0, len(headers))
	for _, header := range headers {
		rows = append(rows, editorRow{Name: header.Name, Value: header.Value, Enabled: header.Enabled})
	}
	return rows
}

func fromRows(rows []editorRow) []model.Header {
	headers := make([]model.Header, 0, len(rows))
	for _, row := range rows {
		headers = append(headers, model.Header{Name: row.Name, Value: row.Value, Enabled: row.Enabled})
	}
	return headers
}
