package ui

import (
	"encoding/json"
	"net/http"
	"time"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

// retainedFormat is the version of the description of retained responses.
const retainedFormat = 1

// retainedResponse describes a retained response (MET-007). The effective
// request is masked (SEC-012). The body is kept separately.
type retainedResponse struct {
	Format           int          `json:"format"`
	ReceivedAt       time.Time    `json:"received_at"`
	Status           int          `json:"status"`
	Reason           string       `json:"reason"`
	Headers          []viewHeader `json:"headers"`
	Decoded          bool         `json:"decoded"`
	Metrics          *viewMetrics `json:"metrics"`
	EffectiveRequest string       `json:"effective_request"`
}

// newRetainedResponse describes response, shown as view and received at
// received, for retaining it.
func newRetainedResponse(view responseView, response *transport.Response, received time.Time) *retainedResponse {
	return &retainedResponse{
		Format:           retainedFormat,
		ReceivedAt:       received,
		Status:           response.StatusCode,
		Reason:           response.Reason,
		Headers:          view.Headers,
		Decoded:          response.Decoded,
		Metrics:          view.Metrics,
		EffectiveRequest: view.EffectiveRequest,
	}
}

// view returns the retained response with body for the response view. Text
// bodies above limit bytes are displayed shortened (RSP-023).
func (retained *retainedResponse) view(body []byte, limit int) responseView {
	headers := http.Header{}
	for _, header := range retained.Headers {
		headers.Add(header.Name, header.Value)
	}
	response := &transport.Response{StatusCode: retained.Status, Reason: retained.Reason, Headers: headers, Body: body, Decoded: retained.Decoded}
	view := buildView(response, nil, bridge.DecodeText, limit)
	view.Headers = retained.Headers
	view.Metrics = retained.Metrics
	view.EffectiveRequest = retained.EffectiveRequest
	view.ReceivedAt = retained.ReceivedAt.Format(time.RFC3339)
	return view
}

// retain keeps the response of request in workspace in the order of all
// saves (MET-007, MET-008).
func (presenter *Presenter) retain(workspace, request model.ULID, retained *retainedResponse, body []byte) {
	responses := presenter.responses
	if responses == nil {
		return
	}
	description := encodeJSON(retained)
	presenter.saves.run(func() {
		if err := responses.Save(workspace, request, []byte(description), body); err != nil {
			presenter.screen.Dispatch(func() {
				presenter.screen.ShowMessage(i18n.Tr("The response cannot be retained: %1", err))
			})
		}
	})
}

// showRetained shows the retained response of the selected request, or no
// response if it has none, when another request was selected (MET-011). It is
// read after all pending saves, so that a response just received is found.
func (presenter *Presenter) showRetained() {
	request := presenter.workspace.Request(presenter.selected)
	key := retainedKey(presenter.workspace, request.ID)
	if key == presenter.retainedFor {
		return
	}
	// The retained response is the last response of the request; it keeps
	// its key, so that the bridge shows a document it retains (RSP-038).
	display := presenter.displays[request.ID]
	if display != nil && display.view != nil {
		// Its view is still kept, so it is shown at once, without waiting
		// for pending saves (RSP-035).
		presenter.show(*display.view, display.encoded)
		presenter.retainedFor = key
		return
	}
	presenter.retainedFor = key
	presenter.retainedRequest++
	if display == nil {
		display = &responseDisplay{request: request.ID}
		presenter.displays[request.ID] = display
	}
	generation, workspace, responses := presenter.retainedRequest, presenter.workspace.ID, presenter.responses
	limit := presenter.settings.DisplayLimitMiB << 20
	presenter.saves.run(func() {
		view := responseView{State: stateNone}
		var problem error
		if responses != nil {
			description, body, found, err := responses.Load(workspace, request.ID)
			var retained retainedResponse
			switch {
			case err != nil:
				problem = err
			case found && json.Unmarshal(description, &retained) == nil && retained.Format == retainedFormat:
				view = retained.view(body, limit)
				view.display = display
			}
		}
		encoded := encodeView(view)
		presenter.screen.Dispatch(func() {
			if generation != presenter.retainedRequest || presenter.selected != request.ID {
				return
			}
			presenter.show(view, encoded)
			presenter.retainedFor = key
			if problem != nil {
				presenter.screen.ShowMessage(i18n.Tr("The retained response cannot be read: %1", problem))
			}
		})
	})
}

// retainedKey identifies the retained response of request in workspace.
func retainedKey(workspace *model.Workspace, request model.ULID) string {
	return string(workspace.ID) + "/" + string(request)
}

// deleteRetained deletes the retained responses of requests in the order of
// all saves (MET-010).
func (presenter *Presenter) deleteRetained(requests []model.ULID) {
	presenter.forgetViews(requests, nil)
	responses, workspace := presenter.responses, presenter.workspace.ID
	if responses == nil || len(requests) == 0 {
		return
	}
	presenter.saves.run(func() {
		if err := responses.Delete(workspace, requests); err != nil {
			presenter.screen.Dispatch(func() {
				presenter.screen.ShowMessage(i18n.Tr("The retained responses cannot be deleted: %1", err))
			})
		}
	})
}

// requestsIn returns the identifiers of the request id or of all requests
// within the API or group id.
func (presenter *Presenter) requestsIn(id model.ULID) []model.ULID {
	var requests []model.ULID
	collect := func(item model.Item) {
		if request, ok := item.(*model.Request); ok {
			requests = append(requests, request.ID)
		}
	}
	if api := presenter.workspace.API(id); api != nil {
		walkItems(api.Items, collect)
		return requests
	}
	item, _ := presenter.workspace.Item(id)
	if item == nil {
		return nil
	}
	walkItems([]model.Item{item}, collect)
	return requests
}
