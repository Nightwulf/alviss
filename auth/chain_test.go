package auth

import (
	"encoding/base64"
	"testing"
	"time"
)

func TestReadChainToken(t *testing.T) {
	received := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	jwt := func(payload string) string {
		return "eyJhbGciOiJub25lIn0." + base64.RawURLEncoding.EncodeToString([]byte(payload)) + ".c2ln"
	}

	t.Run("AUTH-021/the expiry comes from expires_in, absolute fields as ISO 8601 or Unix time, and the claim exp of a JWT", func(t *testing.T) {
		cases := map[string]time.Time{
			`{"access_token": "t", "expires_in": 3600}`:                                        received.Add(time.Hour),
			`{"access_token": "t", "expires_in": "90.5"}`:                                      received.Add(90500 * time.Millisecond),
			`{"access_token": "t", "expires_at": "2026-12-06T12:00:00Z"}`:                      time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC),
			`{"access_token": "t", "expiry_date": "2026-12-06T13:00:00.5+01:00"}`:              time.Date(2026, 12, 6, 12, 0, 0, 500e6, time.UTC),
			`{"access_token": "t", "expires_on": "2026-12-07"}`:                                time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
			`{"access_token": "t", "expiresAt": 1796551200}`:                                   time.Unix(1796551200, 0),
			`{"access_token": "t", "expiryDate": 1796551200123}`:                               time.UnixMilli(1796551200123),
			`{"access_token": "t", "expiresOn": "1796551200"}`:                                 time.Unix(1796551200, 0),
			`{"access_token": "t", "expires_in": "soon", "expires_at": "2026-12-06 11:00:00"}`: time.Date(2026, 12, 6, 11, 0, 0, 0, time.UTC),
			`{"access_token": "` + jwt(`{"exp": 1796551200}`) + `"}`:                           time.Unix(1796551200, 0),
			`{"access_token": "` + jwt(`{"exp": 1796551200}`) + `", "expires_in": 60}`:         received.Add(time.Minute),
		}
		for body, want := range cases {
			token, err := ReadChainToken([]byte(body), "$.access_token", received)
			if err != nil || !token.Expires || !token.Expiry.Equal(want) {
				t.Errorf("%s: token = %+v, %v, want expiry %v", body, token, err, want)
			}
		}
	})

	t.Run("AUTH-021/without recognizable expiry the expiry is unknown", func(t *testing.T) {
		for _, body := range []string{
			`{"access_token": "t"}`,
			`{"access_token": "t", "expires_in": null, "expires_at": "tomorrow", "expiresOn": true}`,
			`{"access_token": "a.b.c"}`,
			`{"access_token": "` + jwt(`not json`) + `"}`,
			`{"access_token": "` + jwt(`{"sub": "x"}`) + `"}`,
			`{"access_token": "x.!!!.y"}`,
			`["not an object"]`,
		} {
			path := "$.access_token"
			if body[0] == '[' {
				path = "$[0]"
			}
			token, err := ReadChainToken([]byte(body), path, received)
			if err != nil || token.Expires || token.Valid(received) {
				t.Errorf("%s: token = %+v, %v", body, token, err)
			}
		}
	})

	t.Run("AUTH-015/the value is the string content or the compact JSON at the path", func(t *testing.T) {
		cases := map[string]string{
			`{"data": {"token": "abc"}}`:                       "abc",
			`{"data": {"token": 42}}`:                          "42",
			`{"data": {"token": {"b": [1, true], "a": null}}}`: `{"b":[1,true],"a":null}`,
		}
		for body, want := range cases {
			if token, err := ReadChainToken([]byte(body), "$.data.token", received); err != nil || token.Value != want {
				t.Errorf("%s: value = %q, %v", body, token.Value, err)
			}
		}
	})

	t.Run("AUTH-019/a token is valid until its expiry", func(t *testing.T) {
		token, _ := ReadChainToken([]byte(`{"access_token": "t", "expires_in": 60}`), "$.access_token", received)
		if !token.Valid(received.Add(59*time.Second)) || token.Valid(received.Add(time.Minute)) {
			t.Error("the validity is wrong")
		}
	})

	t.Run("AUTH-020/a response without value at the path has no token", func(t *testing.T) {
		cases := map[string][2]string{
			"The path $.access_token selects no value in the response.": {`{"token": "t"}`, "$.access_token"},
			"The response is no JSON document.":                         {`plain`, "$.access_token"},
			"The path token is no valid JSONPath.":                      {`{}`, "token"},
		}
		for want, input := range cases {
			if _, err := ReadChainToken([]byte(input[0]), input[1], received); err == nil || err.Error() != want {
				t.Errorf("error = %v, want %q", err, want)
			}
		}
	})
}
