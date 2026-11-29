package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/transport"
)

func TestBuildView(t *testing.T) {
	t.Run("a cancelled request is shown as cancelled", func(t *testing.T) {
		view := buildView(nil, fmt.Errorf("get: %w", context.Canceled), failingDecoder, defaultDisplayLimit)
		if view.State != stateCancelled {
			t.Errorf("state = %q, want %q", view.State, stateCancelled)
		}
	})

	t.Run("a timed out request is shown as error", func(t *testing.T) {
		view := buildView(nil, fmt.Errorf("get: %w", context.DeadlineExceeded), failingDecoder, defaultDisplayLimit)
		if view.State != stateError || view.Error == "" {
			t.Errorf("state = %q, error = %q, want an error", view.State, view.Error)
		}
	})

	t.Run("a failed request shows the cause", func(t *testing.T) {
		view := buildView(nil, errors.New("connection refused"), failingDecoder, defaultDisplayLimit)
		if view.State != stateError || view.Error != "The request failed: connection refused" {
			t.Errorf("state = %q, error = %q", view.State, view.Error)
		}
	})

	t.Run("RSP-007/status, headers and metrics are shown", func(t *testing.T) {
		response := &transport.Response{
			StatusCode: 201,
			Reason:     "Created",
			Headers:    http.Header{"X-B": {"2"}, "Content-Type": {"application/json"}, "X-A": {"1", "3"}},
			Body:       []byte(`{"a":1}`),
			Decoded:    true,
			Metrics:    transport.Metrics{Total: 1500 * time.Microsecond, Reused: true, RequestBodySize: 7},
		}
		view := buildView(response, nil, failingDecoder, defaultDisplayLimit)
		if view.State != stateOK || view.Status != 201 || view.Reason != "Created" {
			t.Errorf("state = %q, status = %d %q", view.State, view.Status, view.Reason)
		}
		wantHeaders := []viewHeader{{"Content-Type", "application/json"}, {"X-A", "1"}, {"X-A", "3"}, {"X-B", "2"}}
		if !reflect.DeepEqual(view.Headers, wantHeaders) {
			t.Errorf("headers = %v, want %v", view.Headers, wantHeaders)
		}
		if view.Metrics.TotalMicros != 1500 || !view.Metrics.Reused || view.Metrics.RequestBodyBytes != 7 {
			t.Errorf("metrics = %+v", view.Metrics)
		}
		if view.Language != languageJSON || view.text.text != "{\n  \"a\": 1\n}" || !view.Paths {
			t.Errorf("language = %q, displayed text = %q", view.Language, view.text.text)
		}
	})

	t.Run("an undecodable content encoding is noted", func(t *testing.T) {
		response := &transport.Response{
			StatusCode: 200,
			Headers:    http.Header{"Content-Encoding": {"br"}},
			Body:       []byte("opaque"),
		}
		view := buildView(response, nil, failingDecoder, defaultDisplayLimit)
		if view.Notice == "" || view.Body != "opaque" {
			t.Errorf("notice = %q, body = %q", view.Notice, view.Body)
		}
	})
}

func TestDecodeBody(t *testing.T) {
	t.Run("RSP-008/the declared charset is used", func(t *testing.T) {
		var usedCharset string
		decoder := func(charset string, data []byte) (string, bool) {
			usedCharset = charset
			return "decoded", true
		}
		text, _, notice := decodeBody([]byte("raw"), "text/plain; charset=ISO-8859-1", decoder)
		if usedCharset != "iso-8859-1" || text != "decoded" || notice != "" {
			t.Errorf("charset = %q, text = %q, notice = %q", usedCharset, text, notice)
		}
	})

	t.Run("RSP-008/a declared charset other than UTF-8 is decoded correctly", func(t *testing.T) {
		text, _, _ := decodeBody([]byte("Gr\xf6\xdfe"), "text/plain; charset=iso-8859-1", bridge.DecodeText)
		if text != "Größe" {
			t.Errorf("text = %q, want %q", text, "Größe")
		}
	})

	t.Run("RSP-008/a JSON body without charset is decoded as UTF-8", func(t *testing.T) {
		text, language, _ := decodeBody([]byte(`{"name":"Größe"}`), "application/json", failingDecoder)
		if text != `{"name":"Größe"}` || language != languageJSON {
			t.Errorf("text = %q, language = %q", text, language)
		}
	})

	t.Run("RSP-008/an unsupported charset is reported", func(t *testing.T) {
		text, _, notice := decodeBody([]byte("raw"), "text/plain; charset=x-unknown", failingDecoder)
		if text != "raw" || notice == "" {
			t.Errorf("text = %q, notice = %q", text, notice)
		}
	})

	t.Run("the language follows the media type", func(t *testing.T) {
		cases := map[string]string{
			"application/json":               languageJSON,
			"application/problem+json":       languageJSON,
			"application/xml; charset=utf-8": languageXML,
			"text/xml":                       languageXML,
			"application/atom+xml":           languageXML,
			"text/plain":                     languageText,
			"":                               languageText,
			"application/octet-stream":       languageText,
		}
		for contentType, want := range cases {
			if _, language, _ := decodeBody(nil, contentType, failingDecoder); language != want {
				t.Errorf("language for %q = %q, want %q", contentType, language, want)
			}
		}
	})
}

func failingDecoder(string, []byte) (string, bool) {
	return "", false
}

func TestBuildViewNotices(t *testing.T) {
	t.Run("HTTP-019/RSP-008/several notices are shown together", func(t *testing.T) {
		response := &transport.Response{StatusCode: 200, Headers: http.Header{}, Body: []byte("text"), Decoded: false}
		response.Headers.Set("Content-Encoding", "br")
		response.Headers.Set("Content-Type", "text/plain; charset=x-unknown")
		view := buildView(response, nil, failingDecoder, defaultDisplayLimit)
		if !strings.Contains(view.Notice, "br") || !strings.Contains(view.Notice, "x-unknown") {
			t.Errorf("notice = %q", view.Notice)
		}
	})
}

func TestQuoteJSON(t *testing.T) {
	t.Run("texts are quoted as JSON strings", func(t *testing.T) {
		if got := quoteJSON("a \"b\"\n"); got != `"a \"b\"\n"` {
			t.Errorf("quoteJSON() = %s", got)
		}
	})
}
