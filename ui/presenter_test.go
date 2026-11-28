package ui

import (
	"reflect"
	"testing"

	"nightwulf.org/alviss/transport"
)

func TestBuildRequest(test *testing.T) {
	test.Run("HTTP-001/a custom method is kept", func(test *testing.T) {
		request := mustBuild(test, editorState{Method: "PURGE", URL: "http://example.org/"})
		if request.Method != "PURGE" {
			test.Errorf("method = %q, want %q", request.Method, "PURGE")
		}
	})

	test.Run("HTTP-003/enabled query parameters are appended in their order and encoded", func(test *testing.T) {
		request := mustBuild(test, editorState{
			Method: "GET",
			URL:    "http://example.org/search",
			Query: []editorRow{
				{Name: "q", Value: "a b&c", Enabled: true},
				{Name: "page", Value: "2", Enabled: true},
			},
		})
		if want := "http://example.org/search?q=a+b%26c&page=2"; request.URL != want {
			test.Errorf("URL = %q, want %q", request.URL, want)
		}
	})

	test.Run("HTTP-003/disabled query parameters are not sent", func(test *testing.T) {
		request := mustBuild(test, editorState{
			Method: "GET",
			URL:    "http://example.org/",
			Query: []editorRow{
				{Name: "on", Value: "1", Enabled: true},
				{Name: "off", Value: "2", Enabled: false},
				{Name: "", Value: "3", Enabled: true},
			},
		})
		if want := "http://example.org/?on=1"; request.URL != want {
			test.Errorf("URL = %q, want %q", request.URL, want)
		}
	})

	test.Run("HTTP-003/query parameters are added to an existing query", func(test *testing.T) {
		cases := map[string]string{
			"http://example.org/?a=1":  "http://example.org/?a=1&b=2",
			"http://example.org/?":     "http://example.org/?b=2",
			"http://example.org/?a=1&": "http://example.org/?a=1&b=2",
			"http://example.org/#part": "http://example.org/?b=2",
		}
		for rawURL, want := range cases {
			request := mustBuild(test, editorState{
				Method: "GET",
				URL:    rawURL,
				Query:  []editorRow{{Name: "b", Value: "2", Enabled: true}},
			})
			if request.URL != want {
				test.Errorf("URL for %q = %q, want %q", rawURL, request.URL, want)
			}
		}
	})

	test.Run("HTTP-003/disabled headers are not sent and the order is kept", func(test *testing.T) {
		request := mustBuild(test, editorState{
			Method: "GET",
			URL:    "http://example.org/",
			Headers: []editorRow{
				{Name: "B", Value: "2", Enabled: true},
				{Name: "Off", Value: "x", Enabled: false},
				{Name: "A", Value: "1", Enabled: true},
			},
		})
		want := []transport.Header{{Name: "B", Value: "2"}, {Name: "A", Value: "1"}}
		if !reflect.DeepEqual(request.Headers, want) {
			test.Errorf("headers = %v, want %v", request.Headers, want)
		}
	})

	test.Run("the raw text body is sent", func(test *testing.T) {
		request := mustBuild(test, editorState{Method: "POST", URL: "http://example.org/", Body: "{\"a\":1}"})
		if string(request.Body) != "{\"a\":1}" {
			test.Errorf("body = %q, want %q", request.Body, "{\"a\":1}")
		}
	})

	test.Run("a missing method or URL is rejected", func(test *testing.T) {
		for _, state := range []editorState{{URL: "http://example.org/"}, {Method: "GET"}} {
			if _, err := buildRequest(state); err == nil {
				test.Errorf("buildRequest(%+v) error = nil, want an error", state)
			}
		}
	})
}

func mustBuild(test *testing.T, state editorState) transport.Request {
	test.Helper()
	request, err := buildRequest(state)
	if err != nil {
		test.Fatalf("buildRequest(%+v) error = %v", state, err)
	}
	return request
}
