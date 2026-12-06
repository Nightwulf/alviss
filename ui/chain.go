package ui

import (
	"encoding/json"
	"errors"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
)

// chainRequestView is a request of a chain as shown in the chain editor.
type chainRequestView struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Method string `json:"method"`
	// Warn marks a request that requires confirmation before every sending
	// (HTTP-026).
	Warn bool `json:"warn,omitempty"`
}

// actionView is an action of a chain as shown in the chain editor, see
// bridge_show_chain in bridge.h.
type actionView struct {
	actionState
	ID string `json:"id"`
	// Label describes the action in one line.
	Label string `json:"label"`
	// Invalid marks an action whose source request no longer precedes its
	// target request (CHN-018).
	Invalid bool `json:"invalid,omitempty"`
}

// actionState is an action as edited in the action dialog.
type actionState struct {
	From             string `json:"from"`
	To               string `json:"to"`
	Source           string `json:"source"`
	SourceExpression string `json:"source_expression"`
	Target           string `json:"target"`
	TargetExpression string `json:"target_expression"`
	Template         string `json:"template"`
}

// chainRequests returns the requests chain refers to for the chain editor.
func chainRequests(workspace *model.Workspace, chain *model.Chain) []chainRequestView {
	requests := []chainRequestView{}
	for _, id := range chain.Requests {
		request := workspace.Request(id)
		values := request.Values.Working()
		requests = append(requests, chainRequestView{ID: string(request.ID), Name: request.Name, Method: values.Method, Warn: values.WarnBeforeExecute})
	}
	return requests
}

// chainActions returns the working actions of chain for the chain editor,
// each marked if invalid (CHN-013).
func chainActions(chain *model.Chain) []actionView {
	invalid := map[model.ULID]bool{}
	for _, id := range chain.InvalidActions() {
		invalid[id] = true
	}
	actions := []actionView{}
	for _, action := range chain.Values.Working().Actions {
		actions = append(actions, actionView{
			actionState: actionState{From: string(action.From), To: string(action.To), Source: action.Source, SourceExpression: action.SourceExpression,
				Target: action.Target, TargetExpression: action.TargetExpression, Template: action.Template},
			ID:      string(action.ID),
			Label:   actionLabel(action),
			Invalid: invalid[action.ID],
		})
	}
	return actions
}

// actionLabel describes action in one line, such as
// "$.regions[0].id → body $.regionId".
func actionLabel(action model.Action) string {
	var source string
	switch action.Source {
	case model.SourceHeader:
		source = i18n.Tr("header %1", action.SourceExpression)
	case model.SourceStatus:
		source = i18n.Tr("status")
	default:
		source = action.SourceExpression
	}
	var target string
	switch action.Target {
	case model.TargetQuery:
		target = i18n.Tr("query %1", action.TargetExpression)
	case model.TargetHeader:
		target = i18n.Tr("header %1", action.TargetExpression)
	default:
		target = i18n.Tr("body %1", action.TargetExpression)
	}
	if action.Template != "" {
		return i18n.Tr("%1 → %2 as %3", source, target, action.Template)
	}
	return i18n.Tr("%1 → %2", source, target)
}

// setAction stores the action edited in the action dialog in the chain id
// and closes the dialog, or keeps it open with the reason why the action
// cannot be saved (CHN-003, CHN-004).
func (presenter *Presenter) setAction(id, actionID model.ULID, encoded json.RawMessage) {
	if presenter.workspace == nil || !presenter.writable() {
		return
	}
	var state actionState
	if json.Unmarshal(encoded, &state) != nil {
		return
	}
	chain, _ := presenter.workspace.Chain(id)
	if chain == nil {
		return
	}
	wasModified := chain.Modified()
	action := model.Action{ID: actionID, From: model.ULID(state.From), To: model.ULID(state.To), Source: state.Source,
		SourceExpression: state.SourceExpression, Target: state.Target, TargetExpression: state.TargetExpression, Template: state.Template}
	if action.Source == model.SourceStatus {
		action.SourceExpression = ""
	}
	if _, err := presenter.workspace.SetAction(id, action); err != nil {
		presenter.screen.SetActionProblem(describeActionError(err))
		return
	}
	presenter.screen.SetActionProblem("")
	presenter.chainChanged(chain, wasModified)
}

// deleteAction removes the action actionID from the chain id.
func (presenter *Presenter) deleteAction(id, actionID model.ULID) {
	if presenter.workspace == nil || !presenter.writable() {
		return
	}
	chain, _ := presenter.workspace.Chain(id)
	if chain == nil {
		return
	}
	wasModified := chain.Modified()
	if presenter.workspace.DeleteAction(id, actionID) == nil {
		presenter.chainChanged(chain, wasModified)
	}
}

// chainChanged shows the changed actions of chain and a change of its
// modified state.
func (presenter *Presenter) chainChanged(chain *model.Chain, wasModified bool) {
	if chain.Modified() != wasModified {
		presenter.showTitle()
		presenter.showWorkspace()
	}
	if presenter.selected == chain.ID {
		presenter.showSelected()
	}
}

// describeActionError states why an action cannot be saved.
func describeActionError(err error) string {
	switch {
	case errors.Is(err, model.ErrPathNotSingular):
		return i18n.Tr("The path must select exactly one value, for example with an index such as [0].")
	case errors.Is(err, model.ErrInvalidPath):
		return i18n.Tr("The path is no valid JSONPath: %1", err)
	case errors.Is(err, model.ErrMissingName):
		return i18n.Tr("Enter the name of the header or query parameter.")
	case errors.Is(err, model.ErrNotBefore):
		return i18n.Tr("The target request must come after the source request in the chain.")
	}
	return i18n.Tr("Choose a source and a target.")
}
