package ui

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

// tokenKey identifies the access tokens of an API in an environment
// (AUTH-009).
type tokenKey struct {
	api         model.ULID
	environment model.ULID
}

// cachedToken is an access token and the time from which it is renewed.
type cachedToken struct {
	value string
	// renew is zero for a token without expiry.
	renew time.Time
}

// tokenCache holds access tokens in memory only (SEC-013). It is safe for
// concurrent use, because tokens are obtained in the goroutines of send
// operations.
type tokenCache struct {
	mutex  sync.Mutex
	tokens map[tokenKey]cachedToken
	now    func() time.Time
}

// tokenError reports a token request that failed, together with the
// response of the token endpoint (AUTH-011).
type tokenError struct {
	response *transport.Response
	cause    error
}

func newTokenCache() *tokenCache {
	return &tokenCache{tokens: map[tokenKey]cachedToken{}, now: time.Now}
}

// Error implements error.
func (err *tokenError) Error() string {
	return err.cause.Error()
}

// token returns a valid access token for key, obtaining a new one with
// client if none is cached or the cached one is due for renewal (AUTH-007,
// AUTH-010).
func (cache *tokenCache) token(ctx context.Context, client *transport.Client, key tokenKey, oauth *oauthRequest) (string, error) {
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

// discard discards the token for key, so that the next request obtains a
// new one (AUTH-013).
func (cache *tokenCache) discard(key tokenKey) {
	cache.mutex.Lock()
	defer cache.mutex.Unlock()
	delete(cache.tokens, key)
}

// discardToken discards the cached access token of the API owning the
// element id in its active environment (AUTH-013).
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
	presenter.tokens.discard(tokenKey{api: api.ID, environment: presenter.activeEnvironment(api).ID})
	presenter.screen.ShowMessage(i18n.Tr("The access token of the API %1 in %2 was discarded. The next request obtains a new one.",
		api.Name, environmentLabel(api, presenter.activeEnvironment(api))))
}

// execute sends prepared with an access token if it needs one, obtaining the
// token first, and repeats the request once with a new token after status
// 401 if configured (AUTH-012). It returns the values to mask.
func (presenter *Presenter) execute(ctx context.Context, prepared outgoing, key tokenKey) (*transport.Response, []string, error) {
	body, err := prepared.body()
	if err != nil {
		return nil, nil, errors.New(i18n.Tr("The body cannot be read: %1", err))
	}
	request := prepared.request
	request.Body = body
	if prepared.oauth == nil {
		response, err := presenter.client.Do(ctx, request)
		return response, nil, err
	}
	var masked []string
	send := func() (*transport.Response, error) {
		token, err := presenter.tokens.token(ctx, presenter.client, key, prepared.oauth)
		if err != nil {
			return nil, err
		}
		masked = append(masked, token)
		withToken := request
		withToken.Headers = append([]transport.Header{}, request.Headers...)
		if !hasHeader(withToken.Headers, "Authorization") {
			withToken.Headers = append(withToken.Headers, transport.Header{Name: "Authorization", Value: "Bearer " + token})
		}
		return presenter.client.Do(ctx, withToken)
	}
	response, err := send()
	if err == nil && response.StatusCode == http.StatusUnauthorized && prepared.oauth.retryOn401 {
		presenter.tokens.discard(key)
		response, err = send()
	}
	return response, masked, err
}

// obtainToken requests an access token from the token endpoint with the
// client credentials grant, authenticating the client with HTTP Basic or in
// the body (AUTH-007, AUTH-008).
func obtainToken(ctx context.Context, client *transport.Client, oauth *oauthRequest) (string, int, error) {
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
		return "", 0, &tokenError{response: response, cause: errors.New(i18n.Tr("The token endpoint answered %1 %2.", response.StatusCode, response.Reason))}
	}
	var answer struct {
		AccessToken string          `json:"access_token"`
		ExpiresIn   json.RawMessage `json:"expires_in"`
	}
	if err := json.Unmarshal(response.Body, &answer); err != nil || answer.AccessToken == "" {
		return "", 0, &tokenError{response: response, cause: errors.New(i18n.Tr("The token endpoint returned no access token."))}
	}
	expiresIn, _ := strconv.Atoi(strings.Trim(string(answer.ExpiresIn), `"`))
	return answer.AccessToken, expiresIn, nil
}
