package transport

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientFailures(t *testing.T) {
	client := NewClient(testVersion)

	t.Run("HTTP-001/an invalid request is refused before sending", func(t *testing.T) {
		if _, err := client.Do(context.Background(), Request{Method: "BAD METHOD", URL: "http://example.org/"}); err == nil {
			t.Error("Do() succeeded")
		}
	})

	t.Run("an unreachable server is reported, with and without TLS", func(t *testing.T) {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		address := listener.Addr().String()
		listener.Close()
		for _, scheme := range []string{"http", "https"} {
			if _, err := client.Do(context.Background(), Request{Method: "GET", URL: scheme + "://" + address + "/"}); err == nil {
				t.Errorf("%s: Do() succeeded", scheme)
			}
		}
	})

	t.Run("HTTP-012/an untrusted certificate fails the handshake", func(t *testing.T) {
		server := httptest.NewTLSServer(http.NotFoundHandler())
		defer server.Close()
		if _, err := client.Do(context.Background(), Request{Method: "GET", URL: server.URL}); err == nil {
			t.Error("Do() succeeded")
		}
	})

	t.Run("a body cut off by the server is reported", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Length", "100")
			writer.Write([]byte("short"))
		}))
		defer server.Close()
		if _, err := client.Do(context.Background(), Request{Method: "GET", URL: server.URL, Timeout: 5 * time.Second}); err == nil {
			t.Error("Do() succeeded")
		}
	})

	t.Run("an address without port cannot be dialed with TLS", func(t *testing.T) {
		if _, err := dialTLS(context.Background(), &net.Dialer{}, nil, "tcp", "no-port"); err == nil {
			t.Error("dialTLS() succeeded")
		}
	})
}

func TestClientBehavior(t *testing.T) {
	client := NewClient(testVersion)

	t.Run("HTTP-011/redirects are not followed unless enabled", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			http.Redirect(writer, request, "/elsewhere", http.StatusFound)
		}))
		defer server.Close()
		response := mustDo(t, client, Request{Method: "GET", URL: server.URL + "/start"})
		if response.StatusCode != http.StatusFound {
			t.Errorf("status = %d", response.StatusCode)
		}
	})

	t.Run("HTTP-001/a Host header replaces the host sent", func(t *testing.T) {
		var received string
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			received = request.Host
		}))
		defer server.Close()
		mustDo(t, client, Request{Method: "GET", URL: server.URL, Headers: []Header{{Name: "Host", Value: "virtual.example"}}})
		if received != "virtual.example" {
			t.Errorf("host = %q", received)
		}
	})

	t.Run("HTTP-019/an invalid gzip body is shown as transferred", func(t *testing.T) {
		if body, ok := decodeBody([]byte("not gzip"), []string{"gzip"}); ok || string(body) != "not gzip" {
			t.Errorf("decodeBody() = %q, %v", body, ok)
		}
	})
}

func TestHelpers(t *testing.T) {
	t.Run("MET-004/a request without blank line is all header", func(t *testing.T) {
		if header, body := splitSizes([]byte("GET / HTTP/1.1\r\n")); header != 16 || body != 0 {
			t.Errorf("splitSizes() = %d, %d", header, body)
		}
	})

	t.Run("HTTP-006/header names are compared case-insensitively", func(t *testing.T) {
		headers := []Header{{Name: "Content-Type", Value: "text/plain"}}
		if !HasHeader(headers, "content-type") || HasHeader(headers, "Accept") {
			t.Error("HasHeader() is wrong")
		}
	})

	t.Run("HTTP-002/absolute URLs have a scheme and a host", func(t *testing.T) {
		for address, want := range map[string]bool{"https://example.org/x": true, "/x": false, "example.org": false, "http://": false, "::": false} {
			if got := IsAbsolute(address); got != want {
				t.Errorf("IsAbsolute(%q) = %v", address, got)
			}
		}
	})
}
