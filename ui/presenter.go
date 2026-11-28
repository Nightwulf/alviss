// Package ui contains the presenters that drive the views through the bridge.
package ui

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/transport"
)

// editorState is the state of the request editor as sent by the bridge.
type editorState struct {
	Method  string      `json:"method"`
	URL     string      `json:"url"`
	Query   []editorRow `json:"query"`
	Headers []editorRow `json:"headers"`
	Body    string      `json:"body"`
}

type editorRow struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// RequestPresenter sends the request of the request editor and shows the
// response. Its methods must be called on the UI thread.
type RequestPresenter struct {
	client *transport.Client
	// cancel is set while a request is running. It is accessed only on the UI
	// thread.
	cancel context.CancelFunc
}

// NewRequestPresenter returns a presenter that executes requests with client.
func NewRequestPresenter(client *transport.Client) *RequestPresenter {
	return &RequestPresenter{client: client}
}

// Send starts sending the request described by the editor state, given as
// JSON. It returns immediately and shows the response when it arrives.
func (presenter *RequestPresenter) Send(editorJSON string) {
	if presenter.cancel != nil {
		return
	}
	var state editorState
	if err := json.Unmarshal([]byte(editorJSON), &state); err != nil {
		bridge.ShowResponse(encodeView(responseView{State: stateError, Error: err.Error()}))
		return
	}
	request, err := buildRequest(state)
	if err != nil {
		bridge.ShowResponse(encodeView(responseView{State: stateError, Error: err.Error()}))
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	presenter.cancel = cancel
	bridge.SetSending(true)
	go func() {
		response, err := presenter.client.Do(ctx, request)
		encoded := encodeView(buildView(response, err, bridge.DecodeText))
		bridge.Dispatch(func() { presenter.finish(encoded) })
	}()
}

// Cancel aborts the running request, if any.
func (presenter *RequestPresenter) Cancel() {
	if presenter.cancel != nil {
		presenter.cancel()
	}
}

func (presenter *RequestPresenter) finish(encodedView string) {
	presenter.cancel()
	presenter.cancel = nil
	bridge.SetSending(false)
	bridge.ShowResponse(encodedView)
}

// buildRequest converts the editor state into a request. Disabled query
// parameters and headers and rows without a name are left out.
func buildRequest(state editorState) (transport.Request, error) {
	if state.Method == "" {
		return transport.Request{}, errors.New(i18n.Tr("Enter a method."))
	}
	if state.URL == "" {
		return transport.Request{}, errors.New(i18n.Tr("Enter a URL."))
	}
	request := transport.Request{
		Method: state.Method,
		URL:    appendQuery(state.URL, state.Query),
	}
	for _, row := range state.Headers {
		if row.Enabled && row.Name != "" {
			request.Headers = append(request.Headers, transport.Header{Name: row.Name, Value: row.Value})
		}
	}
	if state.Body != "" {
		request.Body = []byte(state.Body)
	}
	return request, nil
}

// appendQuery appends the enabled query parameters to rawURL in their order.
// A fragment of rawURL is dropped, because it is never sent.
func appendQuery(rawURL string, rows []editorRow) string {
	base, _, _ := strings.Cut(rawURL, "#")
	var parameters []string
	for _, row := range rows {
		if row.Enabled && row.Name != "" {
			parameters = append(parameters, url.QueryEscape(row.Name)+"="+url.QueryEscape(row.Value))
		}
	}
	if len(parameters) == 0 {
		return base
	}
	separator := "?"
	if strings.Contains(base, "?") {
		separator = "&"
		if strings.HasSuffix(base, "?") || strings.HasSuffix(base, "&") {
			separator = ""
		}
	}
	return base + separator + strings.Join(parameters, "&")
}
