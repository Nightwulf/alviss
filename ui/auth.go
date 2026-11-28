package ui

import (
	"encoding/base64"
	"errors"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
	"nightwulf.org/alviss/transport"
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

// oauthRequest is an evaluated OAuth 2.0 Client Credentials configuration.
type oauthRequest struct {
	tokenURL     string
	clientID     string
	clientSecret string
	scope        string
	extraParams  []transport.Header
	clientAuth   string
	margin       int
	retryOn401   bool
}

// applyAuth evaluates the authentication applied to a request and adds it
// to the request (AUTH-003 to AUTH-006). An OAuth 2.0 configuration is
// returned for the goroutine that obtains the token.
func (work preparation) applyAuth(auth *model.Auth, prepared *outgoing) error {
	if auth == nil {
		return nil
	}
	field := func(stored, what string) (string, error) {
		return work.text(stored, i18n.Tr("the authentication field %1", what), template.Verbatim)
	}
	switch auth.Type {
	case model.AuthBasic:
		username, err := field(auth.Username, "username")
		if err != nil {
			return err
		}
		password, err := field(auth.Password, "password")
		if err != nil {
			return err
		}
		credentials := username + ":" + password
		if usesSecret(auth.Username) || usesSecret(auth.Password) {
			prepared.sensitive = append(prepared.sensitive, credentials)
		}
		addHeader(prepared, "Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(credentials)))
	case model.AuthBearer:
		token, err := field(auth.Token, "token")
		if err != nil {
			return err
		}
		addHeader(prepared, "Authorization", "Bearer "+token)
	case model.AuthAPIKey:
		name, err := field(auth.Name, "name")
		if err != nil {
			return err
		}
		value, err := field(auth.Value, "value")
		if err != nil {
			return err
		}
		if name == "" {
			return errors.New(i18n.Tr("The API key authentication has no name."))
		}
		if auth.In == "query" {
			prepared.request.URL = appendQuery(prepared.request.URL, []transport.Header{{Name: name, Value: value}})
		} else {
			addHeader(prepared, name, value)
		}
	case model.AuthOAuth2ClientCredentials:
		oauth := &oauthRequest{clientAuth: auth.ClientAuth, margin: auth.ExpiryMarginS, retryOn401: auth.RetryOn401}
		var err error
		for _, entry := range []struct {
			target *string
			stored string
			what   string
		}{
			{&oauth.tokenURL, auth.TokenURL, "token URL"},
			{&oauth.clientID, auth.ClientID, "client ID"},
			{&oauth.clientSecret, auth.ClientSecret, "client secret"},
			{&oauth.scope, auth.Scope, "scope"},
		} {
			if *entry.target, err = field(entry.stored, entry.what); err != nil {
				return err
			}
		}
		for _, parameter := range auth.ExtraParams {
			if !parameter.Enabled || parameter.Name == "" {
				continue
			}
			value, err := field(parameter.Value, parameter.Name)
			if err != nil {
				return err
			}
			oauth.extraParams = append(oauth.extraParams, transport.Header{Name: parameter.Name, Value: value})
		}
		if !isAbsolute(oauth.tokenURL) {
			return errors.New(i18n.Tr("The token URL %1 is not absolute.", oauth.tokenURL))
		}
		prepared.oauth = oauth
	}
	return nil
}

// authView returns auth for an editor. inherited tells whether nil means
// inheriting rather than no authentication.
func authView(auth *model.Auth, inherited bool, refs *references) authState {
	if auth == nil {
		if inherited {
			return authState{Type: authInherit}
		}
		return authState{Type: model.AuthNone}
	}
	view := authState{
		Type:          auth.Type,
		Username:      refs.display(auth.Username),
		Password:      refs.display(auth.Password),
		Token:         refs.display(auth.Token),
		Name:          refs.display(auth.Name),
		Value:         refs.display(auth.Value),
		In:            auth.In,
		TokenURL:      refs.display(auth.TokenURL),
		ClientID:      refs.display(auth.ClientID),
		ClientSecret:  refs.display(auth.ClientSecret),
		Scope:         refs.display(auth.Scope),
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
func applyAuthState(state authState, previous *model.Auth, apiLevel bool, refs *references) *model.Auth {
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
		auth.Username = refs.store(state.Username, previous.Username)
		auth.Password = refs.store(state.Password, previous.Password)
	case model.AuthBearer:
		auth.Token = refs.store(state.Token, previous.Token)
	case model.AuthAPIKey:
		auth.Name = refs.store(state.Name, previous.Name)
		auth.Value = refs.store(state.Value, previous.Value)
		auth.In = "header"
		if state.In == "query" {
			auth.In = "query"
		}
	case model.AuthOAuth2ClientCredentials:
		auth.TokenURL = refs.store(state.TokenURL, previous.TokenURL)
		auth.ClientID = refs.store(state.ClientID, previous.ClientID)
		auth.ClientSecret = refs.store(state.ClientSecret, previous.ClientSecret)
		auth.Scope = refs.store(state.Scope, previous.Scope)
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

// appliedAuth describes the authentication that applies to an element and
// the level it comes from (AUTH-014).
func appliedAuth(workspace *model.Workspace, auth *model.Auth, from, self model.ULID) string {
	kind := i18n.Tr("No authentication")
	if auth != nil {
		switch auth.Type {
		case model.AuthBasic:
			kind = i18n.Tr("Basic authentication")
		case model.AuthBearer:
			kind = i18n.Tr("Bearer token")
		case model.AuthAPIKey:
			kind = i18n.Tr("API key")
		case model.AuthOAuth2ClientCredentials:
			kind = i18n.Tr("OAuth 2.0 Client Credentials")
		}
	}
	switch {
	case from == "":
		return i18n.Tr("Applied: %1", kind)
	case from == self:
		return i18n.Tr("Applied: %1, defined here", kind)
	case workspace.Kind(from) == model.KindAPI:
		return i18n.Tr("Applied: %1, inherited from the API %2", kind, workspace.ElementName(from))
	}
	return i18n.Tr("Applied: %1, inherited from the group %2", kind, workspace.ElementName(from))
}

// addHeader adds a header unless the request defines one of the same name.
func addHeader(prepared *outgoing, name, value string) {
	if !hasHeader(prepared.request.Headers, name) {
		prepared.request.Headers = append(prepared.request.Headers, transport.Header{Name: name, Value: value})
	}
}

// usesSecret reports whether a stored template references a secret.
func usesSecret(stored string) bool {
	parsed, _ := template.Scan(stored)
	for _, expression := range parsed.Expressions() {
		if expression.Namespace == template.Secret {
			return true
		}
	}
	return false
}
