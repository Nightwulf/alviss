package ui

import (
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
	Applied       string      `json:"applied,omitempty"`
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
	}
	return view
}

// applyAuthState converts an edited authentication into the stored one,
// keeping the stored form of unchanged templates. At API level, where
// inheriting is impossible, no authentication is stored as nil.
func applyAuthState(state authState, previous *model.Auth, apiLevel bool, refs *resolve.References) *model.Auth {
	switch state.Type {
	case model.AuthBasic, model.AuthBearer, model.AuthAPIKey, model.AuthOAuth2ClientCredentials:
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
	}
	return auth
}
