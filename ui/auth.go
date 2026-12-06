package ui

import (
	"strings"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
)

// authInherit is the type of the authentication editor for an element that
// inherits its authentication.
const authInherit = "inherit"

// authState is an authentication configuration in an editor, with
// templates in display form (SPECS Appendix A.8). Applied describes the
// configuration that applies and where it comes from (AUTH-014); it is only
// shown.
type authState struct {
	Type          string      `json:"type"`
	Username      string      `json:"username,omitempty"`
	Password      string      `json:"password,omitempty"`
	Token         string      `json:"token,omitempty"`
	Name          string      `json:"name,omitempty"`
	Value         string      `json:"value,omitempty"`
	In            string      `json:"in,omitempty"`
	TokenURL      string      `json:"token_url,omitempty"`
	ClientID      string      `json:"client_id,omitempty"`
	ClientSecret  string      `json:"client_secret,omitempty"`
	Scope         string      `json:"scope,omitempty"`
	ExtraParams   []editorRow `json:"extra_params,omitempty"`
	ClientAuth    string      `json:"client_auth,omitempty"`
	ExpiryMarginS int         `json:"expiry_margin_s,omitempty"`
	RetryOn401    bool        `json:"retry_on_401,omitempty"`
	// Chain, Source and Apply configure the type chain (AUTH-015).
	Chain  string `json:"chain,omitempty"`
	Source string `json:"source,omitempty"`
	Apply  string `json:"apply,omitempty"`
	// Chains are the chains of the API to choose from.
	Chains  []declarationView `json:"chains,omitempty"`
	Applied string            `json:"applied,omitempty"`
}

// chainChoices returns the chains of api for the type chain of the
// authentication editor (AUTH-015).
func chainChoices(api *model.API) []declarationView {
	choices := []declarationView{}
	for _, item := range api.Items {
		if chain, ok := item.(*model.Chain); ok {
			choices = append(choices, declarationView{ID: string(chain.ID), Name: chain.Name})
		}
	}
	return choices
}

// authView returns auth for an editor. inherited tells whether nil means
// inheriting rather than no authentication.
func authView(auth *model.Auth, inherited bool, refs *resolve.References) authState {
	if auth == nil {
		if inherited {
			return authState{Type: authInherit}
		}
		return authState{Type: model.AuthNone}
	}
	view := authState{
		Type:          auth.Type,
		Username:      refs.Display(auth.Username),
		Password:      refs.Display(auth.Password),
		Token:         refs.Display(auth.Token),
		Name:          refs.Display(auth.Name),
		Value:         refs.Display(auth.Value),
		In:            auth.In,
		TokenURL:      refs.Display(auth.TokenURL),
		ClientID:      refs.Display(auth.ClientID),
		ClientSecret:  refs.Display(auth.ClientSecret),
		Scope:         refs.Display(auth.Scope),
		ExtraParams:   toRows(auth.ExtraParams, refs),
		ClientAuth:    auth.ClientAuth,
		ExpiryMarginS: auth.ExpiryMarginS,
		RetryOn401:    auth.RetryOn401,
		Chain:         string(auth.Chain),
		Source:        auth.Source,
		Apply:         auth.Apply,
	}
	return view
}

// applyAuthState converts an edited authentication into the stored one,
// keeping the stored form of unchanged templates. At API level, where
// inheriting is impossible, no authentication is stored as nil.
func applyAuthState(state authState, previous *model.Auth, apiLevel bool, refs *resolve.References) *model.Auth {
	switch state.Type {
	case model.AuthBasic, model.AuthBearer, model.AuthAPIKey, model.AuthOAuth2ClientCredentials, model.AuthChain:
	case model.AuthNone:
		if apiLevel {
			return nil
		}
		return &model.Auth{Type: model.AuthNone}
	default:
		return nil
	}
	if previous == nil {
		previous = &model.Auth{}
	}
	auth := &model.Auth{Type: state.Type}
	switch state.Type {
	case model.AuthBasic:
		auth.Username = refs.Store(state.Username, previous.Username)
		auth.Password = refs.Store(state.Password, previous.Password)
	case model.AuthBearer:
		auth.Token = refs.Store(state.Token, previous.Token)
	case model.AuthAPIKey:
		auth.Name = refs.Store(state.Name, previous.Name)
		auth.Value = refs.Store(state.Value, previous.Value)
		auth.In = "header"
		if state.In == "query" {
			auth.In = "query"
		}
	case model.AuthOAuth2ClientCredentials:
		auth.TokenURL = refs.Store(state.TokenURL, previous.TokenURL)
		auth.ClientID = refs.Store(state.ClientID, previous.ClientID)
		auth.ClientSecret = refs.Store(state.ClientSecret, previous.ClientSecret)
		auth.Scope = refs.Store(state.Scope, previous.Scope)
		auth.ExtraParams = fromRows(state.ExtraParams, previous.ExtraParams, refs)
		auth.ClientAuth = "basic"
		if state.ClientAuth == "post" {
			auth.ClientAuth = "post"
		}
		auth.ExpiryMarginS = state.ExpiryMarginS
		if auth.ExpiryMarginS <= 0 {
			auth.ExpiryMarginS = model.DefaultExpiryMarginS
		}
		auth.RetryOn401 = state.RetryOn401
	case model.AuthChain:
		auth.Chain = model.ULID(state.Chain)
		auth.Source = strings.TrimSpace(state.Source)
		if auth.Source == "" {
			auth.Source = model.DefaultChainSource
		}
		auth.Apply = model.ApplyBearer
		if state.Apply == model.ApplyHeader || state.Apply == model.ApplyQuery {
			auth.Apply = state.Apply
			auth.Name = refs.Store(state.Name, previous.Name)
		}
	}
	return auth
}
