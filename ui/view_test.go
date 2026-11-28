package ui

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"nightwulf.org/alviss/bridge"
	"nightwulf.org/alviss/transport"
)

func TestBuildView(test *testing.T) {
	test.Run("a cancelled request is shown as cancelled", func(test *testing.T) {
		view := buildView(nil, fmt.Errorf("get: %w", context.Canceled), failingDecoder, defaultDisplayLimit)
		if view.State != stateCancelled {
			test.Errorf("state = %q, want %q", view.State, stateCancelled)
		}
	})

	test.Run("a timed out request is shown as error", func(test *testing.T) {
		view := buildView(nil, fmt.Errorf("get: %w", context.DeadlineExceeded), failingDecoder, defaultDisplayLimit)
		if view.State != stateError || view.Error == "" {
			test.Errorf("state = %q, error = %q, want an error", view.State, view.Error)
		}
	})

	test.Run("a failed request shows the cause", func(test *testing.T) {
		view := buildView(nil, errors.New("connection refused"), failingDecoder, defaultDisplayLimit)
		if view.State != stateError || view.Error != "The request failed: connection refused" {
			test.Errorf("state = %q, error = %q", view.State, view.Error)
		}
	})

	test.Run("RSP-007/status, headers and metrics are shown", func(test *testing.T) {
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
			test.Errorf("state = %q, status = %d %q", view.State, view.Status, view.Reason)
		}
		wantHeaders := []viewHeader{{"Content-Type", "application/json"}, {"X-A", "1"}, {"X-A", "3"}, {"X-B", "2"}}
		if !reflect.DeepEqual(view.Headers, wantHeaders) {
			test.Errorf("headers = %v, want %v", view.Headers, wantHeaders)
		}
		if view.Metrics.TotalMicros != 1500 || !view.Metrics.Reused || view.Metrics.RequestBodyBytes != 7 {
			test.Errorf("metrics = %+v", view.Metrics)
		}
		if view.Language != languageJSON || view.text.text != "{\n  \"a\": 1\n}" || !view.Paths {
			test.Errorf("language = %q, displayed text = %q", view.Language, view.text.text)
		}
	})

	test.Run("an undecodable content encoding is noted", func(test *testing.T) {
		response := &transport.Response{
			StatusCode: 200,
			Headers:    http.Header{"Content-Encoding": {"br"}},
			Body:       []byte("opaque"),
		}
		view := buildView(response, nil, failingDecoder, defaultDisplayLimit)
		if view.Notice == "" || view.Body != "opaque" {
			test.Errorf("notice = %q, body = %q", view.Notice, view.Body)
		}
	})
}

func TestDecodeBody(test *testing.T) {
	test.Run("RSP-008/the declared charset is used", func(test *testing.T) {
		var usedCharset string
		decoder := func(charset string, data []byte) (string, bool) {
			usedCharset = charset
			return "decoded", true
		}
		text, _, notice := decodeBody([]byte("raw"), "text/plain; charset=ISO-8859-1", decoder)
		if usedCharset != "iso-8859-1" || text != "decoded" || notice != "" {
			test.Errorf("charset = %q, text = %q, notice = %q", usedCharset, text, notice)
		}
	})

	test.Run("RSP-008/a declared charset other than UTF-8 is decoded correctly", func(test *testing.T) {
		text, _, _ := decodeBody([]byte("Gr\xf6\xdfe"), "text/plain; charset=iso-8859-1", bridge.DecodeText)
		if text != "Größe" {
			test.Errorf("text = %q, want %q", text, "Größe")
		}
	})

	test.Run("RSP-008/a JSON body without charset is decoded as UTF-8", func(test *testing.T) {
		text, language, _ := decodeBody([]byte(`{"name":"Größe"}`), "application/json", failingDecoder)
		if text != `{"name":"Größe"}` || language != languageJSON {
			test.Errorf("text = %q, language = %q", text, language)
		}
	})

	test.Run("RSP-008/an unsupported charset is reported", func(test *testing.T) {
		text, _, notice := decodeBody([]byte("raw"), "text/plain; charset=x-unknown", failingDecoder)
		if text != "raw" || notice == "" {
			test.Errorf("text = %q, notice = %q", text, notice)
		}
	})

	test.Run("the language follows the media type", func(test *testing.T) {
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
				test.Errorf("language for %q = %q, want %q", contentType, language, want)
			}
		}
	})
}

func failingDecoder(string, []byte) (string, bool) {
	return "", false
}
