package ui

import (
	"strings"

	"nightwulf.org/alviss/auth"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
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

// editorState is the state of the request editor as sent by the bridge, see
// bridge_show_main_window in bridge.h. Templates are in display form.
type editorState struct {
	Method          string      `json:"method"`
	URL             string      `json:"url"`
	Query           []editorRow `json:"query"`
	Headers         []editorRow `json:"headers"`
	SuppressHeaders []string    `json:"suppress_headers"`
	Body            bodyState   `json:"body"`
	// Auth is nil if the editor sent no authentication.
	Auth *authState `json:"auth"`
	// WarnBeforeExecute requires confirmation before every sending
	// (HTTP-026).
	WarnBeforeExecute bool `json:"warn_before_execute"`
}

type editorRow struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// bodyState is the body of a request in the request editor. Text holds the
// body of the types json, xml and text.
type bodyState struct {
	Type   string      `json:"type"`
	Text   string      `json:"text,omitempty"`
	Fields []editorRow `json:"fields"`
	Parts  []partRow   `json:"parts"`
	Path   string      `json:"path,omitempty"`
}

// partRow is a part of a multipart body. Value holds the path of a file part.
type partRow struct {
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Value       string `json:"value"`
	ContentType string `json:"content_type"`
	Enabled     bool   `json:"enabled"`
}

// inheritedRow is an inherited header and whether it is sent. Suppressed
// names that are not inherited have no source.
type inheritedRow struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	From  string `json:"from"`
	Sent  bool   `json:"sent"`
}

// requestEditorView is a request as loaded into the request editor, see
// bridge_show_request in bridge.h.
type requestEditorView struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	Modified bool   `json:"modified,omitempty"`
	Method   string `json:"method,omitempty"`
	URL      string `json:"url,omitempty"`
	// ComposedURL is the URL the request is sent to, shown read-only.
	ComposedURL string `json:"composed_url,omitempty"`
	// ComposedIncomplete marks ComposedURL as not an absolute http or https
	// URL (HTTP-025).
	ComposedIncomplete bool           `json:"composed_incomplete,omitempty"`
	Query              []editorRow    `json:"query,omitempty"`
	Headers            []editorRow    `json:"headers,omitempty"`
	Inherited          []inheritedRow `json:"inherited,omitempty"`
	Body               bodyState      `json:"body"`
	Auth               authState      `json:"auth"`
	WarnBeforeExecute  bool           `json:"warn_before_execute,omitempty"`
	// Chain names the chain the request is shown below; the request is then
	// read-only (CHN-015).
	Chain string `json:"chain,omitempty"`
}

// chainEditorView is a chain as loaded into the chain editor, see
// bridge_show_chain in bridge.h.
type chainEditorView struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Modified bool   `json:"modified,omitempty"`
	// Requests are the requests of the chain in execution order (CHN-002),
	// Actions the actions between them (CHN-003).
	Requests []chainRequestView `json:"requests"`
	Actions  []actionView       `json:"actions"`
}

// treeEntries returns the workspace tree with the modification marks of its
// elements (WS-006).
func treeEntries(workspace *model.Workspace) []treeEntry {
	entries := make([]treeEntry, 0, len(workspace.APIs))
	for _, api := range workspace.APIs {
		entries = append(entries, treeEntry{
			ID: string(api.ID), Kind: model.KindAPI, Name: api.Name, Modified: apiModified(api),
			Children: itemEntries(workspace, api.Items),
		})
	}
	return entries
}

// kindReference is the kind of a request below a chain in the workspace
// tree (CHN-014).
const kindReference = "reference"

func itemEntries(workspace *model.Workspace, items []model.Item) []treeEntry {
	entries := make([]treeEntry, 0, len(items))
	for _, item := range items {
		entry := treeEntry{ID: string(item.ItemID()), Name: item.ItemName(), Modified: item.Modified(), Kind: model.KindRequest}
		if chain, ok := item.(*model.Chain); ok {
			entry.Kind = model.KindChain
			entry.Children = []treeEntry{}
			for _, id := range chain.Requests {
				request := workspace.Request(id)
				entry.Children = append(entry.Children, treeEntry{ID: referenceID(chain.ID, id), Kind: kindReference, Name: request.Name, Modified: request.Modified()})
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

// referenceID returns the identifier of the request below the chain in the
// workspace tree.
func referenceID(chain, request model.ULID) string {
	return string(chain) + "/" + string(request)
}

// splitReference returns the chain and the request of a reference identifier
// of the workspace tree, or false for the identifier of an element.
func splitReference(id string) (chain, request model.ULID, ok bool) {
	chainID, requestID, ok := strings.Cut(id, "/")
	return model.ULID(chainID), model.ULID(requestID), ok
}

// editorView returns the working values of request for the editor, with
// templates in display form.
func editorView(workspace *model.Workspace, request *model.Request, refs *resolve.References) requestEditorView {
	values := request.Values.Working()
	inheritance, _ := workspace.InheritedIn(request.ID, refs.Environment.ID)
	view := requestEditorView{
		ID:        string(request.ID),
		Name:      request.Name,
		Modified:  request.Modified(),
		Method:    values.Method,
		URL:       refs.Display(values.URL),
		Query:     toRows(values.Query, refs),
		Headers:   toRows(values.Headers, refs),
		Inherited: inheritedRows(workspace, inheritance.Headers, values.SuppressHeaders, refs),
		Body: bodyState{
			Type:   values.Body.Type,
			Text:   refs.Display(strings.Join(values.Body.Lines, "\n")),
			Fields: toRows(values.Body.Fields, refs),
			Parts:  []partRow{},
			Path:   values.Body.Path,
		},
		WarnBeforeExecute: values.WarnBeforeExecute,
	}
	if view.Body.Type == "" {
		view.Body.Type = model.BodyNone
	}
	view.Auth = authView(values.Auth, true, refs)
	view.Auth.Chains = chainChoices(refs.API)
	applied, from := model.EffectiveAuth(inheritance, values.Auth, request.ID)
	view.Auth.Applied = auth.Describe(workspace, applied, from, request.ID)
	for _, part := range values.Body.Parts {
		row := partRow{Name: part.Name, Kind: part.Kind, Value: refs.Display(part.Value), ContentType: part.ContentType, Enabled: part.Enabled}
		if part.Kind == model.PartFile {
			row.Value = part.Path
		}
		view.Body.Parts = append(view.Body.Parts, row)
	}
	return view
}

// chainView returns the working values of chain for the chain editor.
func chainView(workspace *model.Workspace, chain *model.Chain) chainEditorView {
	return chainEditorView{
		ID:       string(chain.ID),
		Name:     chain.Name,
		Modified: chain.Modified(),
		Requests: chainRequests(workspace, chain),
		Actions:  chainActions(chain),
	}
}

// applyEditor stores the editor state in values, converting templates to
// storage form. Values the editor does not show stay unchanged. Only the
// member of the body that belongs to its type is kept.
func applyEditor(values *model.RequestValues, state editorState, refs *resolve.References) {
	values.Method = state.Method
	values.WarnBeforeExecute = state.WarnBeforeExecute
	values.URL = refs.Store(state.URL, values.URL)
	values.Query = fromRows(state.Query, values.Query, refs)
	values.Headers = fromRows(state.Headers, values.Headers, refs)
	values.SuppressHeaders = applySuppressed(values.SuppressHeaders, state.SuppressHeaders)
	if state.Auth != nil {
		values.Auth = applyAuthState(*state.Auth, values.Auth, false, refs)
	}
	previous := values.Body
	body := model.Body{Type: state.Body.Type}
	switch state.Body.Type {
	case model.BodyJSON, model.BodyXML, model.BodyText:
		text := refs.Store(state.Body.Text, strings.Join(previous.Lines, "\n"))
		body.Lines = strings.Split(text, "\n")
	case model.BodyFormURLEncoded:
		body.Fields = fromRows(state.Body.Fields, previous.Fields, refs)
	case model.BodyMultipart:
		var previousValues []string
		for _, part := range previous.Parts {
			previousValues = append(previousValues, part.Value)
		}
		body.Parts = []model.Part{}
		for _, row := range state.Body.Parts {
			part := model.Part{Name: row.Name, Kind: row.Kind, ContentType: row.ContentType, Enabled: row.Enabled}
			if part.Kind == model.PartFile {
				part.Path = row.Value
			} else {
				part.Kind = model.PartText
				part.Value = refs.StoreAny(row.Value, previousValues)
			}
			body.Parts = append(body.Parts, part)
		}
	case model.BodyBinary:
		body.Path = state.Body.Path
	default:
		body.Type = model.BodyNone
	}
	values.Body = body
}

// inheritedRows returns the inherited headers with whether they are sent,
// followed by the suppressed names that are not inherited (HTTP-023).
func inheritedRows(workspace *model.Workspace, inherited []model.InheritedHeader, suppressed []string, refs *resolve.References) []inheritedRow {
	isSuppressed := map[string]bool{}
	for _, name := range suppressed {
		isSuppressed[strings.ToLower(name)] = true
	}
	rows := []inheritedRow{}
	shown := map[string]bool{}
	for _, header := range inherited {
		rows = append(rows, inheritedRow{
			Name:  header.Name,
			Value: refs.Display(header.Value),
			From:  sourceLabel(workspace, header.From),
			Sent:  !isSuppressed[strings.ToLower(header.Name)],
		})
		shown[strings.ToLower(header.Name)] = true
	}
	for _, name := range suppressed {
		if !shown[strings.ToLower(name)] {
			rows = append(rows, inheritedRow{Name: name})
			shown[strings.ToLower(name)] = true
		}
	}
	return rows
}

// sourceLabel names the API, chain or environment an inherited header comes
// from.
func sourceLabel(workspace *model.Workspace, id model.ULID) string {
	if environment, api := workspace.Environment(id); environment != nil {
		if environment == api.BaseEnvironment {
			return environmentName(api, environment)
		}
		return i18n.Tr("Environment %1", environment.Name)
	}
	return workspace.ElementName(id)
}

// applySuppressed returns the names to suppress as edited, keeping the order
// and spelling of names that were suppressed before.
func applySuppressed(previous, edited []string) []string {
	wanted := map[string]bool{}
	for _, name := range edited {
		wanted[strings.ToLower(name)] = true
	}
	result := []string{}
	taken := map[string]bool{}
	for _, name := range append(append([]string{}, previous...), edited...) {
		key := strings.ToLower(name)
		if wanted[key] && !taken[key] && strings.TrimSpace(name) != "" {
			result = append(result, name)
			taken[key] = true
		}
	}
	return result
}

func toRows(headers []model.Header, refs *resolve.References) []editorRow {
	rows := make([]editorRow, 0, len(headers))
	for _, header := range headers {
		rows = append(rows, editorRow{Name: header.Name, Value: refs.Display(header.Value), Enabled: header.Enabled})
	}
	return rows
}

// fromRows converts edited rows into headers. Values that are unchanged
// display forms of previous values keep their stored form.
func fromRows(rows []editorRow, previous []model.Header, refs *resolve.References) []model.Header {
	previousValues := make([]string, 0, len(previous))
	for _, header := range previous {
		previousValues = append(previousValues, header.Value)
	}
	headers := make([]model.Header, 0, len(rows))
	for _, row := range rows {
		headers = append(headers, model.Header{Name: row.Name, Value: refs.StoreAny(row.Value, previousValues), Enabled: row.Enabled})
	}
	return headers
}
