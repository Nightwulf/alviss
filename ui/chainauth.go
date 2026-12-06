package ui

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"nightwulf.org/alviss/auth"
	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/transport"
)

// errNotConfirmed reports a send operation the user aborted.
var errNotConfirmed = errors.New("not confirmed")

// chainToken obtains the value of the chain authentication of request and
// passes it to done on the UI thread, or an empty value if the request has
// no chain authentication (AUTH-015). The retained response of the last
// request of the chain is used while it is valid (AUTH-019); without one or
// after its expiry the user is asked to run the chain first (AUTH-020);
// without determinable expiry the chain runs without asking (AUTH-022). The
// value of a response just obtained is used without checking it (AUTH-023).
func (presenter *Presenter) chainToken(ctx context.Context, request *model.Request, api *model.API, done func(value string, err error)) {
	authentication := presenter.effectiveAuth(request, api)
	if authentication == nil || authentication.Type != model.AuthChain {
		done("", nil)
		return
	}
	chain, owner := presenter.workspace.Chain(authentication.Chain)
	if chain == nil || owner != api {
		done("", errors.New(i18n.Tr("The chain of the authentication does not exist in the API %1.", api.Name)))
		return
	}
	if len(chain.Requests) == 0 {
		done("", errors.New(i18n.Tr("The chain %1 contains no requests.", chain.Name)))
		return
	}
	for _, id := range chain.Requests {
		member := presenter.workspace.Request(id)
		if used := presenter.effectiveAuth(member, api); used != nil && used.Type == model.AuthChain {
			done("", errors.New(i18n.Tr("The chain %1 cannot be used for authentication, because its request %2 takes its authentication from a chain itself.", chain.Name, member.Name)))
			return
		}
	}
	run := func() {
		presenter.runAuthChain(ctx, chain, api, func(body []byte, err error) {
			if err != nil {
				done("", err)
				return
			}
			token, err := auth.ReadChainToken(body, authentication.Source, presenter.now())
			done(token.Value, err)
		})
	}
	presenter.loadRetained(chain.Requests[len(chain.Requests)-1], func(received time.Time, body []byte, found bool) {
		if found {
			token, err := auth.ReadChainToken(body, authentication.Source, received)
			switch {
			case err == nil && token.Valid(presenter.now()):
				done(token.Value, nil)
				return
			case err == nil && !token.Expires:
				run()
				return
			}
		}
		presenter.screen.Confirm(i18n.Tr("Perform chain %1 to sync data first?", chain.Name), func(accepted bool) {
			if !accepted || ctx.Err() != nil {
				done("", errNotConfirmed)
				return
			}
			run()
		})
	})
}

// effectiveAuth returns the authentication applied to request of api in the
// active environment.
func (presenter *Presenter) effectiveAuth(request *model.Request, api *model.API) *model.Auth {
	inheritance, _ := presenter.workspace.InheritedIn(request.ID, presenter.activeEnvironment(api).ID)
	authentication, _ := model.EffectiveAuth(inheritance, request.Values.Working().Auth, request.ID)
	return authentication
}

// loadRetained reads the retained response of the request id after all
// pending saves and passes its time of receipt and body to then on the UI
// thread.
func (presenter *Presenter) loadRetained(id model.ULID, then func(received time.Time, body []byte, found bool)) {
	responses := presenter.responses
	if responses == nil {
		then(time.Time{}, nil, false)
		return
	}
	workspace := presenter.workspace.ID
	presenter.saves.run(func() {
		description, body, found, err := responses.Load(workspace, id)
		var retained retainedResponse
		found = found && err == nil && json.Unmarshal(description, &retained) == nil
		presenter.screen.Dispatch(func() { then(retained.ReceivedAt, body, found) })
	})
}

// runAuthChain sends the requests of chain in order with its actions, as a
// part of the send operation of ctx, and passes the body of the response of
// its last request to finished (AUTH-020, AUTH-022). Requests marked warn
// before execute are confirmed (HTTP-026).
func (presenter *Presenter) runAuthChain(ctx context.Context, chain *model.Chain, api *model.API, finished func(body []byte, err error)) {
	if len(chain.InvalidActions()) > 0 {
		finished(nil, errors.New(i18n.Tr("The chain %1 has invalid actions.", chain.Name)))
		return
	}
	sources := map[model.ULID]resolve.ActionSource{}
	actions := chain.Values.Working().Actions
	var step func(index int, body []byte)
	step = func(index int, body []byte) {
		if index == len(chain.Requests) {
			finished(body, nil)
			return
		}
		request := presenter.workspace.Request(chain.Requests[index])
		values := request.Values.Working()
		send := func() {
			presenter.startJob(sendJob{request: request, api: api, ctx: ctx, chain: chain.Name,
				adjust: func(prepared *resolve.Outgoing) error {
					return resolve.ApplyActions(prepared, actions, request.ID, values.Body.Type, sources)
				},
				done: func(view responseView, encoded string, response *transport.Response) {
					switch {
					case response == nil:
						finished(nil, errors.New(i18n.Tr("The chain %1 failed at %2: %3", chain.Name, request.Name, view.Error)))
					case response.StatusCode >= 400:
						finished(nil, errors.New(i18n.Tr("The chain %1 failed at %2 with the status %3.", chain.Name, request.Name, response.StatusCode)))
					default:
						sources[request.ID] = resolve.ActionSource{Status: response.StatusCode, Headers: response.Headers, Body: response.Body}
						step(index+1, response.Body)
					}
				}})
		}
		question := presenter.confirmation(request, api)
		if question == "" {
			send()
			return
		}
		presenter.screen.Confirm(question, func(accepted bool) {
			if !accepted {
				finished(nil, errNotConfirmed)
				return
			}
			send()
		})
	}
	step(0, nil)
}

// tokenAdjust returns the adjustment applying the value of a chain
// authentication, followed by the actions of a chain run, if any (CHN-019).
func tokenAdjust(value string, actions func(prepared *resolve.Outgoing) error) func(prepared *resolve.Outgoing) error {
	return func(prepared *resolve.Outgoing) error {
		resolve.ApplyChainToken(prepared, value)
		if actions == nil {
			return nil
		}
		return actions(prepared)
	}
}
