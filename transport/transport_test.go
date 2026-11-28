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

func TestClientDo(test *testing.T) {
	test.Run("HTTP-001/standard and custom methods are sent", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, request.Method)
		}))
		defer server.Close()
		client := NewClient(testVersion)
		for _, method := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "PURGE"} {
			response := mustDo(test, client, Request{Method: method, URL: server.URL})
			if string(response.Body) != method {
				test.Errorf("server received method %q, want %q", response.Body, method)
			}
		}
		response := mustDo(test, client, Request{Method: "HEAD", URL: server.URL})
		if response.StatusCode != http.StatusOK {
			test.Errorf("HEAD status = %d, want %d", response.StatusCode, http.StatusOK)
		}
	})

	test.Run("HTTP-007/HTTP/2 is never negotiated", func(test *testing.T) {
		server := httptest.NewUnstartedServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, request.Proto)
		}))
		server.EnableHTTP2 = true
		server.StartTLS()
		defer server.Close()
		client := newClient(testVersion, server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		response := mustDo(test, client, Request{Method: "GET", URL: server.URL})
		if response.Proto != "HTTP/1.1" || string(response.Body) != "HTTP/1.1" {
			test.Errorf("protocol = %q, server saw %q, want HTTP/1.1", response.Proto, response.Body)
		}
	})

	test.Run("HTTP-009/a cancelled context aborts a running request", func(test *testing.T) {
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
			test.Fatalf("Do() error = %v, want %v", err, context.Canceled)
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			test.Errorf("Do() returned after %v, want an immediate abort", elapsed)
		}
	})

	test.Run("HTTP-010/the request timeout is applied", func(test *testing.T) {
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
			test.Fatalf("Do() error = %v, want %v", err, context.DeadlineExceeded)
		}
	})

	test.Run("HTTP-019/gzip and deflate bodies are decompressed", func(test *testing.T) {
		const content = "decompressed content, decompressed content, decompressed content"
		encodings := map[string][]byte{
			"gzip":         compress(test, "gzip", content),
			"deflate":      compress(test, "zlib", content),
			"deflate, raw": compress(test, "flate", content),
		}
		for name, encoded := range encodings {
			server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
				writer.Header().Set("Content-Encoding", strings.Split(name, ",")[0])
				writer.Write(encoded)
			}))
			response := mustDo(test, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
			server.Close()
			if !response.Decoded || string(response.Body) != content {
				test.Errorf("%s: body = %q, decoded = %v, want %q", name, response.Body, response.Decoded, content)
			}
			if response.Metrics.ResponseBodyTransferredSize != int64(len(encoded)) {
				test.Errorf("%s: transferred size = %d, want %d", name, response.Metrics.ResponseBodyTransferredSize, len(encoded))
			}
			if response.Metrics.ResponseBodyDecodedSize != int64(len(content)) {
				test.Errorf("%s: decoded size = %d, want %d", name, response.Metrics.ResponseBodyDecodedSize, len(content))
			}
		}
	})

	test.Run("HTTP-019/a body with an unknown encoding is returned as transferred", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.Header().Set("Content-Encoding", "br")
			io.WriteString(writer, "opaque")
		}))
		defer server.Close()
		response := mustDo(test, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if response.Decoded || string(response.Body) != "opaque" {
			test.Errorf("body = %q, decoded = %v, want %q, false", response.Body, response.Decoded, "opaque")
		}
	})

	test.Run("HTTP-020/the default Accept-Encoding lists only supported encodings", func(test *testing.T) {
		server := echoHeaderServer("Accept-Encoding")
		defer server.Close()
		response := mustDo(test, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if string(response.Body) != "gzip, deflate" {
			test.Errorf("Accept-Encoding = %q, want %q", response.Body, "gzip, deflate")
		}
	})

	test.Run("HTTP-020/an Accept-Encoding defined by the request is kept", func(test *testing.T) {
		server := echoHeaderServer("Accept-Encoding")
		defer server.Close()
		request := Request{Method: "GET", URL: server.URL, Headers: []Header{{"accept-encoding", "identity"}}}
		response := mustDo(test, NewClient(testVersion), request)
		if string(response.Body) != "identity" {
			test.Errorf("Accept-Encoding = %q, want %q", response.Body, "identity")
		}
	})

	test.Run("HTTP-021/the default User-Agent names the version", func(test *testing.T) {
		server := echoHeaderServer("User-Agent")
		defer server.Close()
		response := mustDo(test, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if string(response.Body) != "Alviss/"+testVersion {
			test.Errorf("User-Agent = %q, want %q", response.Body, "Alviss/"+testVersion)
		}
	})

	test.Run("HTTP-021/a User-Agent defined by the request is kept", func(test *testing.T) {
		server := echoHeaderServer("User-Agent")
		defer server.Close()
		request := Request{Method: "GET", URL: server.URL, Headers: []Header{{"User-Agent", "custom"}}}
		response := mustDo(test, NewClient(testVersion), request)
		if string(response.Body) != "custom" {
			test.Errorf("User-Agent = %q, want %q", response.Body, "custom")
		}
	})

	test.Run("MET-001/status code and reason phrase are recorded", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			writer.WriteHeader(http.StatusTeapot)
		}))
		defer server.Close()
		response := mustDo(test, NewClient(testVersion), Request{Method: "GET", URL: server.URL})
		if response.StatusCode != http.StatusTeapot || response.Reason != "I'm a teapot" {
			test.Errorf("status = %d %q, want %d %q", response.StatusCode, response.Reason, http.StatusTeapot, "I'm a teapot")
		}
	})

	test.Run("MET-002/the durations of all phases are recorded", func(test *testing.T) {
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
		metrics := mustDo(test, client, Request{Method: "GET", URL: server.URL}).Metrics
		if metrics.Connect <= 0 || metrics.TLS <= 0 {
			test.Errorf("connect = %v, TLS = %v, want both positive", metrics.Connect, metrics.TLS)
		}
		if metrics.TimeToFirstByte < delay || metrics.Download < delay {
			test.Errorf("time to first byte = %v, download = %v, want both at least %v", metrics.TimeToFirstByte, metrics.Download, delay)
		}
		if sum := metrics.DNS + metrics.Connect + metrics.TLS + metrics.TimeToFirstByte + metrics.Download; sum > metrics.Total {
			test.Errorf("sum of phases %v exceeds total %v", sum, metrics.Total)
		}
	})

	test.Run("MET-002/the DNS lookup is recorded", func(test *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		defer server.Close()
		url := strings.Replace(server.URL, "127.0.0.1", "localhost", 1)
		metrics := mustDo(test, NewClient(testVersion), Request{Method: "GET", URL: url}).Metrics
		if metrics.DNS <= 0 {
			test.Errorf("DNS = %v, want positive", metrics.DNS)
		}
	})

	test.Run("MET-003/a reused connection is indicated instead of connection phases", func(test *testing.T) {
		server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, "body")
		}))
		defer server.Close()
		client := newClient(testVersion, server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		first := mustDo(test, client, Request{Method: "GET", URL: server.URL}).Metrics
		second := mustDo(test, client, Request{Method: "GET", URL: server.URL}).Metrics
		if first.Reused || !second.Reused {
			test.Fatalf("reused = %v, %v, want false, true", first.Reused, second.Reused)
		}
		if second.DNS != 0 || second.Connect != 0 || second.TLS != 0 {
			test.Errorf("connection phases of reused connection = %v, %v, %v, want zero", second.DNS, second.Connect, second.TLS)
		}
	})

	test.Run("MET-004/request and response sizes are recorded", func(test *testing.T) {
		const responseBody = "response body"
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			io.WriteString(writer, responseBody)
		}))
		defer server.Close()
		requestBody := []byte("request body")
		metrics := mustDo(test, NewClient(testVersion), Request{Method: "POST", URL: server.URL, Body: requestBody}).Metrics
		if metrics.RequestBodySize != int64(len(requestBody)) {
			test.Errorf("request body size = %d, want %d", metrics.RequestBodySize, len(requestBody))
		}
		if metrics.RequestHeaderSize+metrics.RequestBodySize != int64(len(metrics.EffectiveRequest)) {
			test.Errorf("request sizes %d + %d do not add up to %d", metrics.RequestHeaderSize, metrics.RequestBodySize, len(metrics.EffectiveRequest))
		}
		if metrics.ResponseHeaderSize <= 0 {
			test.Errorf("response header size = %d, want positive", metrics.ResponseHeaderSize)
		}
		if metrics.ResponseBodyTransferredSize != int64(len(responseBody)) || metrics.ResponseBodyDecodedSize != int64(len(responseBody)) {
			test.Errorf("response body sizes = %d, %d, want %d", metrics.ResponseBodyTransferredSize, metrics.ResponseBodyDecodedSize, len(responseBody))
		}
	})

	test.Run("MET-005/the effective request contains every header that was sent", func(test *testing.T) {
		received := make(chan http.Header, 1)
		server := httptest.NewTLSServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			received <- request.Header.Clone()
		}))
		defer server.Close()
		client := newClient(testVersion, server.Client().Transport.(*http.Transport).TLSClientConfig.RootCAs)
		request := Request{Method: "POST", URL: server.URL, Headers: []Header{{"X-Custom", "value"}}, Body: []byte("payload")}
		effective := string(mustDo(test, client, request).Metrics.EffectiveRequest)
		if !strings.HasPrefix(effective, "POST / HTTP/1.1\r\n") {
			test.Errorf("effective request does not start with the request line: %q", effective)
		}
		for name := range <-received {
			if !strings.Contains(strings.ToLower(effective), strings.ToLower(name)+": ") {
				test.Errorf("effective request lacks header %q: %q", name, effective)
			}
		}
		for _, expected := range []string{"Host: ", "Content-Length: 7\r\n", "\r\n\r\npayload"} {
			if !strings.Contains(effective, expected) {
				test.Errorf("effective request lacks %q: %q", expected, effective)
			}
		}
	})
}

func mustDo(test *testing.T, client *Client, request Request) *Response {
	test.Helper()
	response, err := client.Do(context.Background(), request)
	if err != nil {
		test.Fatalf("Do(%s %s) error = %v", request.Method, request.URL, err)
	}
	return response
}

func echoHeaderServer(name string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		io.WriteString(writer, request.Header.Get(name))
	}))
}

func compress(test *testing.T, format, content string) []byte {
	test.Helper()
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
			test.Fatal(err)
		}
		writer = flateWriter
	}
	if _, err := io.WriteString(writer, content); err != nil {
		test.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		test.Fatal(err)
	}
	return buffer.Bytes()
}
