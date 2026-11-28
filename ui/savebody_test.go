package ui

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nightwulf.org/alviss/transport"
)

func TestBodyKinds(test *testing.T) {
	test.Run("RSP-009/a body that is not text is described by media type and size", func(test *testing.T) {
		png := []byte{0x89, 'P', 'N', 'G', 0, 1, 2, 3}
		cases := map[string][]byte{"image/png": png, "application/octet-stream": png, "": png}
		for contentType, body := range cases {
			response := &transport.Response{StatusCode: 200, Headers: http.Header{}, Body: body, Decoded: true}
			if contentType != "" {
				response.Headers.Set("Content-Type", contentType)
			}
			view := buildView(response, nil, failingDecoder, defaultDisplayLimit)
			wantType := contentType
			if wantType == "" {
				wantType = "application/octet-stream"
			}
			if !view.Binary || view.MediaType != wantType || view.BodySize != len(body) || view.text != nil || !view.HasBody {
				test.Errorf("%q: view = %+v", contentType, view)
			}
		}
	})

	test.Run("RSP-009/text bodies are displayed", func(test *testing.T) {
		cases := map[string]string{"text/plain": "hello", "application/json": `{"a":1}`, "application/problem+json": `{}`,
			"application/javascript": "x()", "": "plain UTF-8 ä", "application/vnd.custom; charset=utf-8": "text"}
		for contentType, body := range cases {
			response := &transport.Response{StatusCode: 200, Headers: http.Header{}, Body: []byte(body), Decoded: true}
			if contentType != "" {
				response.Headers.Set("Content-Type", contentType)
			}
			if view := buildView(response, nil, failingDecoder, defaultDisplayLimit); view.Binary || view.text == nil {
				test.Errorf("%q: view = %+v", contentType, view)
			}
		}
	})

	test.Run("RSP-023/the display limit comes from the caller", func(test *testing.T) {
		body := strings.Repeat("line\n", 1000)
		if text := newResponseText(body, languageText, 100); !text.Truncated() || text.Size(false) > 100 {
			test.Errorf("size = %d, truncated = %v", text.Size(false), text.Truncated())
		}
	})
}

func TestSaveBody(test *testing.T) {
	test.Run("RSP-014/a saved body is byte-identical to the received decoded body", func(test *testing.T) {
		original := append([]byte{0x89, 'P', 'N', 'G', 0}, bytes.Repeat([]byte{1, 2, 3, 0xFF}, 1000)...)
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "image/png")
			writer.Header().Set("Content-Encoding", "gzip")
			compressor := gzip.NewWriter(writer)
			compressor.Write(original)
			compressor.Close()
		}))
		defer server.Close()
		presenter, screen, path := newOpenPresenter(test)
		addRequest(test, presenter, "image")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(test, screen, func() bool { return len(screen.responses) > 0 })
		if view := screen.responses[0]; !view.Binary || !view.HasBody || view.MediaType != "image/png" {
			test.Fatalf("view = %+v", view)
		}
		target := filepath.Join(filepath.Dir(path), "saved.png")
		presenter.Command(`{"command":"save_body","path":"` + target + `"}`)
		waitFor(test, func() bool {
			saved, err := os.ReadFile(target)
			return err == nil && bytes.Equal(saved, original)
		})
	})

	test.Run("RSP-014/a text body is saved as received, not pretty-printed", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.Write([]byte(`{"a":[1,2]}`))
		}))
		defer server.Close()
		presenter, screen, path := newOpenPresenter(test)
		addRequest(test, presenter, "json")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(test, screen, func() bool { return len(screen.responses) > 0 })
		target := filepath.Join(filepath.Dir(path), "saved.json")
		presenter.Command(`{"command":"save_body","path":"` + target + `"}`)
		waitFor(test, func() bool {
			saved, err := os.ReadFile(target)
			return err == nil && string(saved) == `{"a":[1,2]}`
		})
	})

	test.Run("RSP-023/the display limit follows the preferences", func(test *testing.T) {
		test.Setenv("XDG_CONFIG_HOME", test.TempDir())
		body := "[" + strings.Repeat(`{"id":1,"name":"element"},`, 60000) + `{"id":2}]`
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Type", "application/json")
			writer.Write([]byte(body))
		}))
		defer server.Close()
		presenter, screen, _ := newOpenPresenter(test)
		addRequest(test, presenter, "list")
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(test, screen, func() bool { return len(screen.responses) > 0 })
		presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"system","vault_lock_minutes":15,"display_limit_mib":1}}`)
		presenter.Send(editorJSON("GET", server.URL+"/", ""))
		pump(test, screen, func() bool { return len(screen.responses) > 1 })
		if screen.responses[0].Truncated || !screen.responses[1].Truncated {
			test.Errorf("truncated with 10 MiB = %v, with 1 MiB = %v", screen.responses[0].Truncated, screen.responses[1].Truncated)
		}
		flush(test, presenter)
	})
}
