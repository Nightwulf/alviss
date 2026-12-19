package ui

import (
	"context"
	"errors"

	"nightwulf.org/alviss/auth"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/transport"
)

// discardToken discards the access token of the API of id (AUTH-013).
func (presenter *Presenter) discardToken(id model.ULID) {
	if presenter.workspace == nil {
		return
	}
	api := presenter.workspace.API(id)
	if api == nil {
		_, api = presenter.workspace.Item(id)
	}
	if api == nil {
		return
	}
	presenter.tokens.Discard(auth.TokenKey{API: api.ID, Environment: presenter.activeEnvironment(api).ID})
	presenter.screen.ShowMessage(i18n.Tr("The access token of the API %1 in %2 was discarded. The next request obtains a new one.",
		api.Name, resolve.EnvironmentLabel(api, presenter.activeEnvironment(api))))
}

// execute sends prepared with an access token if needed (AUTH-007 to
// AUTH-012) and returns the tokens used.
func (presenter *Presenter) execute(ctx context.Context, prepared resolve.Outgoing, key auth.TokenKey) (*transport.Response, []string, error) {
	body, err := prepared.Body()
	if err != nil {
		return nil, nil, errors.New(i18n.Tr("The body cannot be read: %1", err))
	}
	request := prepared.Request
	request.Body = body
	if prepared.OAuth == nil {
		response, err := presenter.client.Do(ctx, request)
		return response, nil, err
	}
	return auth.Send(ctx, presenter.client, presenter.tokens, key, request, prepared.OAuth)
}
