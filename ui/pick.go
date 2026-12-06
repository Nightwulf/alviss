package ui

import (
	"encoding/json"
	"regexp"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/jsonpath"
	"nightwulf.org/alviss/model"
)

// templateExpression matches a template expression in a request body.
var templateExpression = regexp.MustCompile(`\{\{.*?\}\}`)

// pickedSource is the value chosen with use as action source: the chain and
// the request whose response holds it, and its JSONPath (CHN-017).
type pickedSource struct {
	chain   model.ULID
	request model.ULID
	path    string
}

// shownRequest returns the request whose response is shown and the chain it
// belongs to: the request selected below a chain, or the request selected in
// the run of the selected chain. The chain is nil for a request selected in
// its API.
func (presenter *Presenter) shownRequest() (*model.Request, *model.Chain) {
	if request := presenter.workspace.Request(presenter.selected); request != nil {
		chain, _ := presenter.workspace.Chain(presenter.selectedChain)
		return request, chain
	}
	if run := presenter.runs[presenter.selected]; run != nil && run.views[run.selected] != nil {
		return run.requests[run.selected], run.chain
	}
	return nil, nil
}

// useAsActionSource takes the value at a position of the shown JSON response
// as source of an action into a later request of the chain (CHN-017). The
// path is computed at once: the scan ends at the position clicked.
func (presenter *Presenter) useAsActionSource(line, column int) {
	if presenter.workspace == nil {
		return
	}
	text := presenter.shown
	request, chain := presenter.shownRequest()
	if text == nil || chain == nil || !hasLater(chain, request.ID) {
		presenter.screen.ShowMessage(i18n.Tr("Use as action source takes a value of the response of a request of a chain that later requests follow; select the request below the chain or in the run of the chain."))
		return
	}
	path, ok := text.pathAt(line, column)
	if !ok {
		return
	}
	presenter.picked = &pickedSource{chain: chain.ID, request: request.ID, path: path}
	presenter.screen.SetActionPending(i18n.Tr("Action source %1 of %2 in %3. Now use as action target on a value of the JSON body of a later request of the chain.", path, request.Name, chain.Name))
}

// useAsActionTarget creates an action from the source chosen before to the
// value at the position, in UTF-16 code units, of the JSON body text of the
// request selected below the same chain (CHN-017).
func (presenter *Presenter) useAsActionTarget(body string, position int) {
	if presenter.workspace == nil {
		return
	}
	if presenter.picked == nil {
		presenter.screen.ShowMessage(i18n.Tr("Choose a value with use as action source in the response of an earlier request of the chain first."))
		return
	}
	chain, _ := presenter.workspace.Chain(presenter.picked.chain)
	request := presenter.workspace.Request(presenter.selected)
	if chain == nil || request == nil || presenter.selectedChain != chain.ID || !chain.Precedes(presenter.picked.request, request.ID) {
		presenter.screen.ShowMessage(i18n.Tr("The target must be a value of the JSON body of a later request of the chain of the action source, selected below that chain."))
		return
	}
	masked := maskTemplates(body)
	if !json.Valid([]byte(masked)) {
		presenter.screen.ShowMessage(i18n.Tr("The body of %1 is no valid JSON.", request.Name))
		return
	}
	path := jsonpath.DisplayPath(pathAtOffset(masked, byteOffset(masked, position)))
	wasModified := chain.Modified()
	action, err := presenter.workspace.SetAction(chain.ID, model.Action{From: presenter.picked.request, To: request.ID, Source: model.SourceBody,
		SourceExpression: presenter.picked.path, Target: model.TargetBody, TargetExpression: path})
	if err != nil {
		// not testable: both paths come from scanning JSON and select one
		// value each, and the source precedes the target, so the action is
		// valid.
		presenter.screen.ShowMessage(describeActionError(err))
		return
	}
	presenter.picked = nil
	presenter.screen.SetActionPending(i18n.Tr("Action created in %1: %2", chain.Name, actionLabel(action)))
	presenter.chainChanged(chain, wasModified)
}

// hasLater reports whether a request follows the request id in chain.
func hasLater(chain *model.Chain, id model.ULID) bool {
	for idx, request := range chain.Requests {
		if request == id {
			return idx+1 < len(chain.Requests)
		}
	}
	return false
}

// maskTemplates replaces every template expression of a JSON body by a
// number of the same length, such as 1000000, so that the body can be scanned
// as JSON with unchanged offsets and a click into an expression belongs to
// its value. Expressions inside strings stay inside them.
func maskTemplates(body string) string {
	return templateExpression.ReplaceAllStringFunc(body, func(expression string) string {
		return "1" + strings.Repeat("0", len(expression)-1)
	})
}
