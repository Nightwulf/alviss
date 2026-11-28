package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"nightwulf.org/alviss/transport"
)

const (
	testAPI         = "01JDX3K7Q4N9V8R2T6W5Y1Z0AC"
	testBase        = "01JDX3K7Q4N9V8R2T6W5Y1Z0AF"
	testEnvironment = "01JDX3K7Q4N9V8R2T6W5Y1Z0AG"
)

// tokenServer is a token endpoint and an API. The API accepts the tokens it
// lists as valid.
type tokenServer struct {
	*httptest.Server
	mutex      sync.Mutex
	issued     int
	forms      []url.Values
	basic      []string
	valid      map[string]bool
	apiCalls   int
	tokenError bool
	expiresIn  string
	// reject makes the API refuse every token.
	reject bool
}

func TestOAuth(test *testing.T) {
	client := transport.NewClient("test")
	key := TokenKey{API: testAPI, Environment: testBase}
	newCredentials := func(server *tokenServer, clientAuth string, retry bool) *ClientCredentials {
		return &ClientCredentials{tokenURL: server.URL + "/token", clientID: "client id", clientSecret: "s3cret", scope: "read write",
			extraParams: []transport.Header{{Name: "audience", Value: "shop"}}, clientAuth: clientAuth, margin: 30, retryOn401: retry}
	}
	send := func(test *testing.T, cache *TokenCache, server *tokenServer, credentials *ClientCredentials, key TokenKey) (*transport.Response, []string, error) {
		test.Helper()
		return Send(context.Background(), client, cache, key, transport.Request{Method: http.MethodGet, URL: server.URL + "/api"}, credentials)
	}

	test.Run("AUTH-007/AUTH-008/a token is obtained with client_secret_basic and client_secret_post", func(test *testing.T) {
		for _, clientAuth := range []string{"basic", "post"} {
			server := newTokenServer(test)
			response, masked, err := send(test, NewTokenCache(), server, newCredentials(server, clientAuth, false), key)
			form := server.forms[0]
			if err != nil || response.StatusCode != http.StatusOK || form.Get("grant_type") != "client_credentials" || form.Get("scope") != "read write" || form.Get("audience") != "shop" {
				test.Errorf("%s: response %+v, form %v, error %v", clientAuth, response, form, err)
			}
			wantBasic := "Basic " + base64.StdEncoding.EncodeToString([]byte("client+id:s3cret"))
			if clientAuth == "basic" && (server.basic[0] != wantBasic || form.Has("client_secret")) {
				test.Errorf("basic: authorization %q, form %v", server.basic[0], form)
			}
			if clientAuth == "post" && (server.basic[0] != "" || form.Get("client_id") != "client id" || form.Get("client_secret") != "s3cret") {
				test.Errorf("post: authorization %q, form %v", server.basic[0], form)
			}
			// The token is returned for masking; ui masks it in the
			// effective request.
			if !slices.Contains(masked, "token-1") || !strings.Contains(string(response.Metrics.EffectiveRequest), "Bearer token-1") {
				test.Errorf("masked = %v, effective request:\n%s", masked, response.Metrics.EffectiveRequest)
			}
		}
	})

	test.Run("AUTH-009/tokens are cached per API and environment", func(test *testing.T) {
		server := newTokenServer(test)
		cache := NewTokenCache()
		credentials := newCredentials(server, "basic", false)
		send(test, cache, server, credentials, key)
		send(test, cache, server, credentials, key)
		if server.issued != 1 {
			test.Errorf("issued %d tokens, want 1", server.issued)
		}
		send(test, cache, server, credentials, TokenKey{API: testAPI, Environment: testEnvironment})
		if server.issued != 2 {
			test.Errorf("issued %d tokens after switching the environment, want 2", server.issued)
		}
	})

	test.Run("AUTH-010/a token is renewed before it expires according to the safety margin", func(test *testing.T) {
		server := newTokenServer(test)
		server.expiresIn = "60"
		cache := NewTokenCache()
		credentials := newCredentials(server, "basic", false)
		now := time.Now()
		cache.now = func() time.Time { return now }
		send(test, cache, server, credentials, key)
		now = now.Add(29 * time.Second)
		send(test, cache, server, credentials, key)
		if server.issued != 1 {
			test.Fatalf("issued %d tokens within the lifetime minus margin", server.issued)
		}
		now = now.Add(2 * time.Second)
		send(test, cache, server, credentials, key)
		if server.issued != 2 {
			test.Errorf("issued %d tokens after lifetime minus margin, want 2", server.issued)
		}
	})

	test.Run("AUTH-011/an error of the token endpoint aborts the request and is displayed", func(test *testing.T) {
		server := newTokenServer(test)
		server.tokenError = true
		_, _, err := send(test, NewTokenCache(), server, newCredentials(server, "basic", false), key)
		var failed *TokenError
		if !errors.As(err, &failed) || failed.Response.StatusCode != http.StatusBadRequest || !strings.Contains(string(failed.Response.Body), "invalid_client") || server.apiCalls != 0 {
			test.Errorf("error = %v, API calls %d", err, server.apiCalls)
		}
	})

	test.Run("AUTH-012/after 401 a new token is obtained and the request repeated once", func(test *testing.T) {
		server := newTokenServer(test)
		cache := NewTokenCache()
		credentials := newCredentials(server, "basic", true)
		send(test, cache, server, credentials, key)
		server.valid = map[string]bool{}
		response, _, err := send(test, cache, server, credentials, key)
		if err != nil || server.issued != 2 || server.apiCalls != 3 || response.StatusCode != http.StatusOK {
			test.Errorf("issued %d, API calls %d, response %+v, error %v", server.issued, server.apiCalls, response, err)
		}
		server.reject = true
		response, _, err = send(test, cache, server, credentials, key)
		if err != nil || server.apiCalls != 5 || response.StatusCode == http.StatusOK {
			test.Errorf("API calls %d, response %+v, error %v: the request was repeated more than once", server.apiCalls, response, err)
		}
	})

	test.Run("AUTH-013/a discarded token is obtained anew", func(test *testing.T) {
		server := newTokenServer(test)
		cache := NewTokenCache()
		credentials := newCredentials(server, "basic", false)
		send(test, cache, server, credentials, key)
		cache.Discard(key)
		send(test, cache, server, credentials, key)
		if server.issued != 2 {
			test.Errorf("issued %d tokens, want 2", server.issued)
		}
	})
}

// newTokenServer issues tokens "token-<n>" and accepts the last issued token
// unless told otherwise. The API rejects invalid tokens with 401.
func newTokenServer(test *testing.T) *tokenServer {
	test.Helper()
	server := &tokenServer{valid: map[string]bool{}}
	server.Server = httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		server.mutex.Lock()
		defer server.mutex.Unlock()
		switch request.URL.Path {
		case "/token":
			body, _ := io.ReadAll(request.Body)
			form, _ := url.ParseQuery(string(body))
			server.forms = append(server.forms, form)
			server.basic = append(server.basic, request.Header.Get("Authorization"))
			if server.tokenError {
				writer.WriteHeader(http.StatusBadRequest)
				io.WriteString(writer, `{"error":"invalid_client"}`)
				return
			}
			server.issued++
			token := "token-" + strconv.Itoa(server.issued)
			server.valid[token] = true
			writer.Header().Set("Content-Type", "application/json")
			expires := ""
			if server.expiresIn != "" {
				expires = `,"expires_in":` + server.expiresIn
			}
			io.WriteString(writer, `{"access_token":"`+token+`","token_type":"Bearer"`+expires+`}`)
		case "/api":
			server.apiCalls++
			if server.reject || !server.valid[strings.TrimPrefix(request.Header.Get("Authorization"), "Bearer ")] {
				writer.WriteHeader(http.StatusUnauthorized)
				return
			}
			io.WriteString(writer, "ok")
		}
	}))
	test.Cleanup(server.Close)
	return server
}
