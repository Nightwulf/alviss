// Package auth applies the authentication types to requests: none, Basic,
// Bearer token, API key, OAuth 2.0 Client Credentials with its token cache,
// and the value of a chain with its expiry.
package auth

import (
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
	"nightwulf.org/alviss/transport"
)

// Evaluate evaluates a stored template of an authentication field. what
// names the field for error messages.
type Evaluate func(stored, what string) (string, error)

// Applied is what an authentication adds to a request.
type Applied struct {
	// Headers are added unless the request defines a header of the same
	// name.
	Headers []transport.Header
	// Query holds parameters appended to the request URL.
	Query []transport.Header
	// OAuth is set if the request needs an OAuth 2.0 access token.
	OAuth *ClientCredentials
	// Chain is set if the request takes its authentication from a chain
	// (AUTH-015).
	Chain *ChainAuth
	// Sensitive holds values to mask in the effective request, such as API
	// keys (SEC-012).
	Sensitive []string
	// Replacements map text as sent to the text shown instead in the
	// effective request: Basic credentials made of secrets are shown decoded,
	// with the secret parts masked (SEC-012).
	Replacements map[string]string
}

// ChainAuth is an evaluated chain authentication: the chain, the JSONPath of
// the value in the response of its last request, and how the value is
// applied, with the name of the header or query parameter (AUTH-015).
type ChainAuth struct {
	Chain  model.ULID
	Source string
	Apply  string
	Name   string
}

// ClientCredentials is an evaluated OAuth 2.0 Client Credentials
// configuration.
type ClientCredentials struct {
	tokenURL     string
	clientID     string
	clientSecret string
	scope        string
	extraParams  []transport.Header
	clientAuth   string
	margin       int
	retryOn401   bool
}

// Apply evaluates the authentication applied to a request through evaluate
// and returns what it adds to the request (AUTH-003 to AUTH-006). An OAuth
// 2.0 configuration is returned for the goroutine that obtains the token. A
// nil authentication adds nothing. mask is shown instead of secret values.
func Apply(authentication *model.Auth, evaluate Evaluate, mask string) (Applied, error) {
	applied := Applied{Replacements: map[string]string{}}
	if authentication == nil {
		return applied, nil
	}
	switch authentication.Type {
	case model.AuthBasic:
		username, err := evaluate(authentication.Username, "username")
		if err != nil {
			return Applied{}, err
		}
		password, err := evaluate(authentication.Password, "password")
		if err != nil {
			return Applied{}, err
		}
		encoded := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
		applied.mask(encoded, authentication.Username, username, authentication.Password, password, mask)
		applied.Headers = append(applied.Headers, transport.Header{Name: "Authorization", Value: "Basic " + encoded})
	case model.AuthBearer:
		token, err := evaluate(authentication.Token, "token")
		if err != nil {
			return Applied{}, err
		}
		applied.Headers = append(applied.Headers, transport.Header{Name: "Authorization", Value: "Bearer " + token})
	case model.AuthAPIKey:
		name, err := evaluate(authentication.Name, "name")
		if err != nil {
			return Applied{}, err
		}
		value, err := evaluate(authentication.Value, "value")
		if err != nil {
			return Applied{}, err
		}
		if name == "" {
			return Applied{}, errors.New(i18n.Tr("The API key authentication has no name."))
		}
		// API keys are always masked in the effective request (SEC-012).
		applied.Sensitive = append(applied.Sensitive, value)
		if authentication.In == "query" {
			applied.Query = append(applied.Query, transport.Header{Name: name, Value: value})
		} else {
			applied.Headers = append(applied.Headers, transport.Header{Name: name, Value: value})
		}
	case model.AuthOAuth2ClientCredentials:
		credentials := &ClientCredentials{clientAuth: authentication.ClientAuth, margin: authentication.ExpiryMarginS, retryOn401: authentication.RetryOn401}
		var err error
		for _, entry := range []struct {
			target *string
			stored string
			what   string
		}{
			{&credentials.tokenURL, authentication.TokenURL, "token URL"},
			{&credentials.clientID, authentication.ClientID, "client ID"},
			{&credentials.clientSecret, authentication.ClientSecret, "client secret"},
			{&credentials.scope, authentication.Scope, "scope"},
		} {
			if *entry.target, err = evaluate(entry.stored, entry.what); err != nil {
				return Applied{}, err
			}
		}
		for _, parameter := range authentication.ExtraParams {
			if !parameter.Enabled || parameter.Name == "" {
				continue
			}
			value, err := evaluate(parameter.Value, parameter.Name)
			if err != nil {
				return Applied{}, err
			}
			credentials.extraParams = append(credentials.extraParams, transport.Header{Name: parameter.Name, Value: value})
		}
		if !transport.IsAbsolute(credentials.tokenURL) {
			return Applied{}, errors.New(i18n.Tr("The token URL %1 is not absolute.", credentials.tokenURL))
		}
		if credentials.clientAuth != "post" {
			// The token request carries the client credentials as Basic
			// credentials (AUTH-008).
			encoded := base64.StdEncoding.EncodeToString([]byte(url.QueryEscape(credentials.clientID) + ":" + url.QueryEscape(credentials.clientSecret)))
			applied.mask(encoded, authentication.ClientID, credentials.clientID, authentication.ClientSecret, credentials.clientSecret, mask)
		}
		applied.OAuth = credentials
	case model.AuthChain:
		chain := &ChainAuth{Chain: authentication.Chain, Source: authentication.Source, Apply: authentication.Apply}
		if chain.Apply != model.ApplyBearer {
			name, err := evaluate(authentication.Name, "name")
			if err != nil {
				return Applied{}, err
			}
			if strings.TrimSpace(name) == "" {
				return Applied{}, errors.New(i18n.Tr("The chain authentication has no name of the header or query parameter."))
			}
			chain.Name = name
		}
		applied.Chain = chain
	}
	return applied, nil
}

// mask records that the Basic credentials encoded are shown decoded with the
// parts taken from secrets masked, if any part is taken from a secret.
// username and password are the stored templates, user and secret their
// values.
func (applied Applied) mask(encoded, username, user, password, secret, mask string) {
	if !usesSecret(username) && !usesSecret(password) {
		return
	}
	if usesSecret(username) {
		user = mask
	}
	if usesSecret(password) {
		secret = mask
	}
	applied.Replacements[encoded] = user + ":" + secret
}

// Describe describes the authentication that applies to an element and the
// level it comes from (AUTH-014). from is the element defining it, or empty;
// self is the element described.
func Describe(workspace *model.Workspace, authentication *model.Auth, from, self model.ULID) string {
	kind := i18n.Tr("No authentication")
	if authentication != nil {
		switch authentication.Type {
		case model.AuthBasic:
			kind = i18n.Tr("Basic authentication")
		case model.AuthBearer:
			kind = i18n.Tr("Bearer token")
		case model.AuthAPIKey:
			kind = i18n.Tr("API key")
		case model.AuthOAuth2ClientCredentials:
			kind = i18n.Tr("OAuth 2.0 Client Credentials")
		case model.AuthChain:
			kind = i18n.Tr("Value from the chain %1", workspace.ElementName(authentication.Chain))
		}
	}
	// Requests inherit from their API only (AUTH-026).
	switch from {
	case "":
		return i18n.Tr("Applied: %1", kind)
	case self:
		return i18n.Tr("Applied: %1, defined here", kind)
	}
	return i18n.Tr("Applied: %1, inherited from the API %2", kind, workspace.ElementName(from))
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
