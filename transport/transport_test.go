package transport

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const testVersion = "1.2.3"

func TestClientDo(t *testing.T) {
	t.Run("HTTP-001/standard and custom methods are sent", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, request.Method)
		}))
		defer server.Close()
		client := NewClient(testVersion)
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "PURGE"} {
			response := mustDo(t, client, Request{Method: method, URL: server.URL})
			if string(response.Body) != method {
				t.Errorf("server received method %q, want %q", response.Body, method)
			}
		}
		response := mustDo(t, client, Request{Method: "HEAD", URL: server.URL})
		if response.StatusCode != http.StatusOK {
			t.Errorf("HEAD status = %d, want %d", response.StatusCode, http.StatusOK)
		}
	})

	t.Run("HTTP-007/HTTP/2 is never negotiated", func(t *testing.T) {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, request.Proto)
		}))
		server.EnableHTTP2 = true
		server.StartTLS()
		defer server.Close()
		client := newClient(testVersion, server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		response := mustDo(t, client, Request{Method: "GET", URL: server.URL})
		if response.Proto != "HTTP/1.1" || string(response.Body) != "HTTP/1.1" {
			t.Errorf("protocol = %q, server saw %q, want HTTP/1.1", response.Proto, response.Body)
		}
	})

	t.Run("HTTP-009/a cancelled context aborts a running request", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			select {
			case <-request.Context().Done():
			case <-release:
			}
		}))
		defer server.Close()
		defer close(release)
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(50*time.Millisecond, cancel)
		started := time.Now()
		_, err := NewClient(testVersion).Do(ctx, Request{Method: "GET", URL: server.URL})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("Do() error = %v, want %v", err, context.Canceled)
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			t.Errorf("Do() returned after %v, want an immediate abort", elapsed)
		}
	})

	t.Run("HTTP-010/the request timeout is applied", func(t *testing.T) {
		release := make(chan struct{})
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			select {
			case <-request.Context().Done():
			case <-release:
			}
		}))
		defer server.Close()
		defer close(release)
		_, err := NewClient(testVersion).Do(context.Background(), Request{Method: "GET", URL: server.URL, Timeout: 50 * time.Millisecond})
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Do() error = %v, want %v", err, context.DeadlineExceeded)
		}
	})

	t.Run("HTTP-019/gzip and deflate bodies are decompressed", func(t *testing.T) {
		const content = "decompressed content, decompressed content, decompressed content"
		encodings := map[string][]byte{
			"gzip":         compress(t, "gzip", content),
			"deflate":      compress(t, "zlib", content),
			"deflate, raw": compress(t, "flate", content),
		}
		for name, encoded := range encodings {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Encoding", strings.Split(name, ",")[0])
				writer.Write(encoded)
			}))
			response := mustDo(t, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
			server.Close()
			if !response.Decoded || string(response.Body) != content {
				t.Errorf("%s: body = %q, decoded = %v, want %q", name, response.Body, response.Decoded, content)
			}
			if response.Metrics.ResponseBodyTransferredSize != int64(len(encoded)) {
				t.Errorf("%s: transferred size = %d, want %d", name, response.Metrics.ResponseBodyTransferredSize, len(encoded))
			}
			if response.Metrics.ResponseBodyDecodedSize != int64(len(content)) {
				t.Errorf("%s: decoded size = %d, want %d", name, response.Metrics.ResponseBodyDecodedSize, len(content))
			}
		}
	})

	t.Run("HTTP-019/a body with an unknown encoding is returned as transferred", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Encoding", "br")
			io.WriteString(writer, "opaque")
		}))
		defer server.Close()
		response := mustDo(t, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if response.Decoded || string(response.Body) != "opaque" {
			t.Errorf("body = %q, decoded = %v, want %q, false", response.Body, response.Decoded, "opaque")
		}
	})

	t.Run("HTTP-020/the default Accept-Encoding lists only supported encodings", func(t *testing.T) {
		server := echoHeaderServer("Accept-Encoding")
		defer server.Close()
		response := mustDo(t, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if string(response.Body) != "gzip, deflate" {
			t.Errorf("Accept-Encoding = %q, want %q", response.Body, "gzip, deflate")
		}
	})

	t.Run("HTTP-020/an Accept-Encoding defined by the request is kept", func(t *testing.T) {
		server := echoHeaderServer("Accept-Encoding")
		defer server.Close()
		request := Request{Method: "GET", URL: server.URL, Headers: []Header{{"accept-encoding", "identity"}}}
		response := mustDo(t, NewClient(testVersion), request)
		if string(response.Body) != "identity" {
			t.Errorf("Accept-Encoding = %q, want %q", response.Body, "identity")
		}
	})

	t.Run("HTTP-021/the default User-Agent names the version", func(t *testing.T) {
		server := echoHeaderServer("User-Agent")
		defer server.Close()
		response := mustDo(t, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if string(response.Body) != "Alviss/"+testVersion {
			t.Errorf("User-Agent = %q, want %q", response.Body, "Alviss/"+testVersion)
		}
	})

	t.Run("HTTP-021/a User-Agent defined by the request is kept", func(t *testing.T) {
		server := echoHeaderServer("User-Agent")
		defer server.Close()
		request := Request{Method: "GET", URL: server.URL, Headers: []Header{{"User-Agent", "custom"}}}
		response := mustDo(t, NewClient(testVersion), request)
		if string(response.Body) != "custom" {
			t.Errorf("User-Agent = %q, want %q", response.Body, "custom")
		}
	})

	t.Run("MET-001/status code and reason phrase are recorded", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.WriteHeader(http.StatusTeapot)
		}))
		defer server.Close()
		response := mustDo(t, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if response.StatusCode != http.StatusTeapot || response.Reason != "I'm a teapot" {
			t.Errorf("status = %d %q, want %d %q", response.StatusCode, response.Reason, http.StatusTeapot, "I'm a teapot")
		}
	})

	t.Run("MET-002/the durations of all phases are recorded", func(t *testing.T) {
		const delay = 30 * time.Millisecond
		server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			time.Sleep(delay)
			writer.Write([]byte("first"))
			writer.(http.Flusher).Flush()
			time.Sleep(delay)
			writer.Write([]byte("second"))
		}))
		defer server.Close()
		client := newClient(testVersion, server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		metrics := mustDo(t, client, Request{Method: "GET", URL: server.URL}).Metrics
		if metrics.Connect <= 0 || metrics.TLS <= 0 {
			t.Errorf("connect = %v, TLS = %v, want both positive", metrics.Connect, metrics.TLS)
		}
		if metrics.TimeToFirstByte < delay || metrics.Download < delay {
			t.Errorf("time to first byte = %v, download = %v, want both at least %v", metrics.TimeToFirstByte, metrics.Download, delay)
		}
		if sum := metrics.DNS + metrics.Connect + metrics.TLS + metrics.TimeToFirstByte + metrics.Download; sum > metrics.Total {
			t.Errorf("sum of phases %v exceeds total %v", sum, metrics.Total)
		}
	})

	t.Run("MET-002/the DNS lookup is recorded", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		defer server.Close()
		url := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
		metrics := mustDo(t, NewClient(testVersion), Request{Method: "GET", URL: url}).Metrics
		if metrics.DNS <= 0 {
			t.Errorf("DNS = %v, want positive", metrics.DNS)
		}
	})

	t.Run("MET-003/a reused connection is indicated instead of connection phases", func(t *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, "body")
		}))
		defer server.Close()
		client := newClient(testVersion, server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		first := mustDo(t, client, Request{Method: "GET", URL: server.URL}).Metrics
		second := mustDo(t, client, Request{Method: "GET", URL: server.URL}).Metrics
		if first.Reused || !second.Reused {
			t.Fatalf("reused = %v, %v, want false, true", first.Reused, second.Reused)
		}
		if second.DNS != 0 || second.Connect != 0 || second.TLS != 0 {
			t.Errorf("connection phases of reused connection = %v, %v, %v, want zero", second.DNS, second.Connect, second.TLS)
		}
	})

	t.Run("MET-004/request and response sizes are recorded", func(t *testing.T) {
		const responseBody = "response body"
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, responseBody)
		}))
		defer server.Close()
		requestBody := []byte("request body")
		metrics := mustDo(t, NewClient(testVersion), Request{Method: "POST", URL: server.URL, Body: requestBody}).Metrics
		if metrics.RequestBodySize != int64(len(requestBody)) {
			t.Errorf("request body size = %d, want %d", metrics.RequestBodySize, len(requestBody))
		}
		if metrics.RequestHeaderSize+metrics.RequestBodySize != int64(len(metrics.EffectiveRequest)) {
			t.Errorf("request sizes %d + %d do not add up to %d", metrics.RequestHeaderSize, metrics.RequestBodySize, len(metrics.EffectiveRequest))
		}
		if metrics.ResponseHeaderSize <= 0 {
			t.Errorf("response header size = %d, want positive", metrics.ResponseHeaderSize)
		}
		if metrics.ResponseBodyTransferredSize != int64(len(responseBody)) || metrics.ResponseBodyDecodedSize != int64(len(responseBody)) {
			t.Errorf("response body sizes = %d, %d, want %d", metrics.ResponseBodyTransferredSize, metrics.ResponseBodyDecodedSize, len(responseBody))
		}
	})

	t.Run("MET-005/the effective request contains every header that was sent", func(t *testing.T) {
		received := make(chan http.Header, 1)
		server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			received <- request.Header.Clone()
		}))
		defer server.Close()
		client := newClient(testVersion, server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		request := Request{Method: "POST", URL: server.URL, Headers: []Header{{"X-Custom", "value"}}, Body: []byte("payload")}
		effective := string(mustDo(t, client, request).Metrics.EffectiveRequest)
		if !strings.HasPrefix(effective, "POST / HTTP/1.1\r\n") {
			t.Errorf("effective request does not start with the request line: %q", effective)
		}
		for name := range <-received {
			if !strings.Contains(strings.ToLower(effective), strings.ToLower(name)+": ") {
				t.Errorf("effective request lacks header %q: %q", name, effective)
			}
		}
		for _, expected := range []string{"Host: ", "Content-Length: 7\r\n", "\r\n\r\npayload"} {
			if !strings.Contains(effective, expected) {
				t.Errorf("effective request lacks %q: %q", expected, effective)
			}
		}
	})
}

func mustDo(t *testing.T, client *Client, request Request) *Response {
	t.Helper()
	response, err := client.Do(context.Background(), request)
	if err != nil {
		t.Fatalf("Do(%s %s) error = %v", request.Method, request.URL, err)
	}
	return response
}

func echoHeaderServer(name string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		io.WriteString(writer, request.Header.Get(name))
	}))
}

func compress(t *testing.T, format, content string) []byte {
	t.Helper()
	var buffer bytes.Buffer
	var writer io.WriteCloser
	switch format {
	case "gzip":
		writer = gzip.NewWriter(&buffer)
	case "zlib":
		writer = zlib.NewWriter(&buffer)
	case "flate":
		flateWriter, err := flate.NewWriter(&buffer, flate.DefaultCompression)
		if err != nil {
			t.Fatal(err)
		}
		writer = flateWriter
	}
	if _, err := io.WriteString(writer, content); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}
