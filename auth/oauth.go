package auth

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

// contentTypeForm is the content type of token requests.
const contentTypeForm = "application/x-www-form-urlencoded"

// TokenKey identifies the access tokens of an API in an environment
// (AUTH-009).
type TokenKey struct {
	API         model.ULID
	Environment model.ULID
}

// cachedToken is an access token and the time from which it is renewed.
type cachedToken struct {
	value string
	// renew is zero for a token without expiry.
	renew time.Time
}

// TokenCache holds access tokens in memory only (SEC-013). It is safe for
// concurrent use, because tokens are obtained in the goroutines of send
// operations.
type TokenCache struct {
	mutex  sync.Mutex
	tokens map[TokenKey]cachedToken
	now    func() time.Time
}

// TokenError reports a token request that failed, together with the
// response of the token endpoint (AUTH-011).
type TokenError struct {
	Response *transport.Response
	cause    error
}

// NewTokenCache returns an empty token cache.
func NewTokenCache() *TokenCache {
	return &TokenCache{tokens: map[TokenKey]cachedToken{}, now: time.Now}
}

// Error implements error.
func (err *TokenError) Error() string {
	return err.cause.Error()
}

// token returns a valid access token for key, obtaining a new one with
// client if none is cached or the cached one is due for renewal (AUTH-007,
// AUTH-010).
func (cache *TokenCache) token(ctx context.Context, client *transport.Client, key TokenKey, oauth *ClientCredentials) (string, error) {
	cache.mutex.Lock()
	cached, ok := cache.tokens[key]
	cache.mutex.Unlock()
	if ok && (cached.renew.IsZero() || cache.now().Before(cached.renew)) {
		return cached.value, nil
	}
	value, expiresIn, err := obtainToken(ctx, client, oauth)
	if err != nil {
		return "", err
	}
	cached = cachedToken{value: value}
	if expiresIn > 0 {
		cached.renew = cache.now().Add(time.Duration(expiresIn-oauth.margin) * time.Second)
	}
	cache.mutex.Lock()
	cache.tokens[key] = cached
	cache.mutex.Unlock()
	return value, nil
}

// Discard discards the token for key, so that the next request obtains a
// new one (AUTH-013).
func (cache *TokenCache) Discard(key TokenKey) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	delete(cache.tokens, key)
}

// Send sends request with an access token for credentials, obtaining the
// token first with client unless cache holds a valid one, and repeats the
// request once with a new token after status 401 if configured (AUTH-012).
// It returns the tokens used, to be masked (SEC-012).
func Send(ctx context.Context, client *transport.Client, cache *TokenCache, key TokenKey, request transport.Request, credentials *ClientCredentials) (*transport.Response, []string, error) {
	var masked []string
	send := func() (*transport.Response, error) {
		token, err := cache.token(ctx, client, key, credentials)
		if err != nil {
			return nil, err
		}
		masked = append(masked, token)
		withToken := request
		withToken.Headers = append([]transport.Header{}, request.Headers...)
		if !transport.HasHeader(withToken.Headers, "Authorization") {
			withToken.Headers = append(withToken.Headers, transport.Header{Name: "Authorization", Value: "Bearer " + token})
		}
		return client.Do(ctx, withToken)
	}
	response, err := send()
	if err == nil && response.StatusCode == http.StatusUnauthorized && credentials.retryOn401 {
		cache.Discard(key)
		response, err = send()
	}
	return response, masked, err
}

// obtainToken requests an access token from the token endpoint with the
// client credentials grant, authenticating the client with HTTP Basic or in
// the body (AUTH-007, AUTH-008).
func obtainToken(ctx context.Context, client *transport.Client, oauth *ClientCredentials) (string, int, error) {
	form := url.Values{}
	form.Set("grant_type", "client_credentials")
	if oauth.scope != "" {
		form.Set("scope", oauth.scope)
	}
	for _, parameter := range oauth.extraParams {
		form.Add(parameter.Name, parameter.Value)
	}
	headers := []transport.Header{
		{Name: "Content-Type", Value: contentTypeForm},
		{Name: "Accept", Value: "application/json"},
	}
	if oauth.clientAuth == "post" {
		form.Set("client_id", oauth.clientID)
		form.Set("client_secret", oauth.clientSecret)
	} else {
		credentials := url.QueryEscape(oauth.clientID) + ":" + url.QueryEscape(oauth.clientSecret)
		headers = append(headers, transport.Header{Name: "Authorization", Value: "Basic " + base64.StdEncoding.EncodeToString([]byte(credentials))})
	}
	response, err := client.Do(ctx, transport.Request{Method: http.MethodPost, URL: oauth.tokenURL, Headers: headers, Body: []byte(form.Encode())})
	if err != nil {
		return "", 0, errors.New(i18n.Tr("The access token cannot be obtained: %1", err))
	}
	if response.StatusCode < 200 || response.StatusCode > 299 {
		return "", 0, &TokenError{Response: response, cause: errors.New(i18n.Tr("The token endpoint answered %1 %2.", response.StatusCode, response.Reason))}
	}
	var answer struct {
		AccessToken string          `json:"access_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
	}
	if err := json.Unmarshal(response.Body, &answer); err != nil || answer.AccessToken == "" {
		return "", 0, &TokenError{Response: response, cause: errors.New(i18n.Tr("The token endpoint returned no access token."))}
	}
	expiresIn, _ := strconv.Atoi(strings.Trim(string(answer.ExpiresIn), `"`))
	return answer.AccessToken, expiresIn, nil
}
