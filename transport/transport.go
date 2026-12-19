// Package transport executes HTTP requests and records their metrics.
package transport

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// DefaultTimeout is the timeout applied to a request that defines none.
	DefaultTimeout = 30 * time.Second

	acceptEncoding = "gzip, deflate"
)

// Header is a header field of a request.
type Header struct {
	Name  string
	Value string
}

// Request is a request to execute.
type Request struct {
	Method  string
	URL     string
	Headers []Header
	Body    []byte
	// Timeout limits each hop including the body; zero means DefaultTimeout.
	Timeout time.Duration
	Options Options
}

// Options configure how a request is executed (HTTP-011 to HTTP-017).
type Options struct {
	// RootCAs are additional trusted CA certificates in PEM (HTTP-012), Insecure
	// skips verification (HTTP-013) and Certificate is the client certificate
	// (HTTP-014).
	RootCAs     [][]byte
	Insecure    bool
	Certificate *tls.Certificate
	// Proxy is the proxy URL; empty uses the environment (HTTP-015).
	Proxy string
	// FollowRedirects follows up to MaxRedirects redirects (HTTP-011).
	FollowRedirects bool
	MaxRedirects    int
	// Jar stores and sends cookies, unless nil (HTTP-016, HTTP-017).
	Jar http.CookieJar
}

// Hop is a followed redirect (HTTP-011, MET-006).
type Hop struct {
	URL        string
	StatusCode int
	Reason     string
	Metrics    Metrics
}

// Response is the result of an executed request.
type Response struct {
	StatusCode int
	Reason     string
	Proto      string
	Headers    http.Header
	// Body is the response body, decoded according to its Content-Encoding.
	Body []byte
	// Decoded reports whether all content encodings were decoded; else Body is
	// as transferred.
	Decoded bool
	Metrics Metrics
	// Hops are the redirects followed before this response, in order.
	Hops []Hop
}

// Metrics describes the execution of a request.
type Metrics struct {
	Total time.Duration
	// DNS, Connect and TLS are zero if the connection was reused.
	DNS     time.Duration
	Connect time.Duration
	TLS     time.Duration
	// TimeToFirstByte lasts from obtaining the connection to the first byte.
	TimeToFirstByte time.Duration
	// Download lasts from the first byte to the end of the body.
	Download time.Duration
	Reused   bool

	RequestHeaderSize  int64
	RequestBodySize    int64
	ResponseHeaderSize int64
	// ResponseBodyTransferredSize and ResponseBodyDecodedSize are the sizes before
	// and after content decoding.
	ResponseBodyTransferredSize int64
	ResponseBodyDecodedSize     int64

	// EffectiveRequest holds the request bytes as written, before encryption.
	EffectiveRequest []byte
}

// Client executes requests over HTTP/1.1. It is safe for concurrent use.
type Client struct {
	userAgent string
	// roots replaces the system trust store; nil uses it.
	roots *x509.CertPool
	// getenv reads the environment variables of the proxy.
	getenv func(string) string
	mutex  sync.Mutex
	// clients holds an HTTP client per TLS options and proxy.
	clients map[string]*http.Client
}

type recorder struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

// recordingConn copies writes to the recorder of the current request.
type recordingConn struct {
	net.Conn
	recorder atomic.Pointer[recorder]
}

type timeline struct {
	mutex        sync.Mutex
	start        time.Time
	dnsStart     time.Time
	dnsDone      time.Time
	connectStart time.Time
	connectDone  time.Time
	tlsStart     time.Time
	tlsDone      time.Time
	gotConn      time.Time
	firstByte    time.Time
	reused       bool
}

// NewClient returns a client that identifies itself as Alviss/version.
func NewClient(version string) *Client {
	return newClient(version, nil)
}

// newClient returns a client trusting roots, or the system trust store if nil.
func newClient(version string, roots *x509.CertPool) *Client {
	return &Client{userAgent: "Alviss/" + version, roots: roots, getenv: os.Getenv, clients: map[string]*http.Client{}}
}

// httpClient returns the HTTP client for the TLS options and proxy.
func (client *Client) httpClient(options Options) (*http.Client, error) {
	key := sha256.New()
	for _, pem := range options.RootCAs {
		key.Write(pem)
		key.Write([]byte{0})
	}
	fmt.Fprintf(key, "|%v|%s|", options.Insecure, options.Proxy)
	if options.Certificate != nil {
		for _, certificate := range options.Certificate.Certificate {
			key.Write(certificate)
		}
	}
	name := string(key.Sum(nil))
	client.mutex.Lock()
	defer client.mutex.Unlock()
	if cached := client.clients[name]; cached != nil {
		return cached, nil
	}
	config, err := client.tlsConfig(options)
	if err != nil {
		return nil, err
	}
	proxy := environmentProxy(client.getenv)
	if options.Proxy != "" {
		address := options.Proxy
		if !strings.Contains(address, "://") {
			address = "http://" + address
		}
		parsed, err := url.Parse(address)
		if err != nil || parsed.Host == "" {
			return nil, fmt.Errorf("invalid proxy URL %q", options.Proxy)
		}
		proxy = http.ProxyURL(parsed)
	}
	dialer := &net.Dialer{Timeout: DefaultTimeout, KeepAlive: 30 * time.Second}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	httpTransport := &http.Transport{
		Proxy: proxy,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return &recordingConn{Conn: conn}, nil
		},
		DialTLSContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialTLS(ctx, dialer, config, network, address)
		},
		TLSClientConfig:    config,
		Protocols:          protocols,
		DisableCompression: true,
		IdleConnTimeout:    90 * time.Second,
	}
	created := &http.Client{
		Transport: httpTransport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	client.clients[name] = created
	return created, nil
}

// tlsConfig returns the TLS configuration for options (HTTP-012 to HTTP-014).
func (client *Client) tlsConfig(options Options) (*tls.Config, error) {
	roots := client.roots
	if len(options.RootCAs) > 0 {
		if roots != nil {
			roots = roots.Clone()
		} else if system, err := x509.SystemCertPool(); err == nil {
			roots = system
		} else {
			// not testable: the system trust store is readable wherever the
			// tests run.
			roots = x509.NewCertPool()
		}
		for _, pem := range options.RootCAs {
			if !roots.AppendCertsFromPEM(pem) {
				return nil, errors.New("a CA file holds no certificate in PEM format")
			}
		}
	}
	config := &tls.Config{
		RootCAs:            roots,
		NextProtos:         []string{"http/1.1"},
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: options.Insecure,
	}
	if options.Certificate != nil {
		config.Certificates = []tls.Certificate{*options.Certificate}
	}
	return config, nil
}

// Do executes request, following redirects if enabled and recording every hop
// (HTTP-011, MET-006).
func (client *Client) Do(ctx context.Context, request Request) (*Response, error) {
	var hops []Hop
	current := request
	for {
		response, err := client.do(ctx, current)
		if err != nil {
			return nil, err
		}
		location := response.Headers.Get("Location")
		next, follow := redirect(current, response.StatusCode, location)
		if !request.Options.FollowRedirects || !follow || len(hops) >= request.Options.MaxRedirects {
			response.Hops = hops
			return response, nil
		}
		hops = append(hops, Hop{URL: current.URL, StatusCode: response.StatusCode, Reason: response.Reason, Metrics: response.Metrics})
		current = next
	}
}

// redirect returns the request following a redirect, and whether to follow it
// (RFC 9110, section 15.4).
func redirect(request Request, status int, location string) (Request, bool) {
	switch status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return Request{}, false
	}
	base, err := url.Parse(request.URL)
	if err != nil || location == "" {
		return Request{}, false
	}
	target, err := base.Parse(location)
	if err != nil {
		return Request{}, false
	}
	next := request
	next.URL = target.String()
	dropBody := status == http.StatusSeeOther && request.Method != http.MethodHead ||
		(status == http.StatusMovedPermanently || status == http.StatusFound) && request.Method == http.MethodPost
	if dropBody {
		next.Method, next.Body = http.MethodGet, nil
	}
	sameHost := strings.EqualFold(target.Host, base.Host)
	next.Headers = nil
	for _, header := range request.Headers {
		name := strings.ToLower(header.Name)
		switch {
		case name == "host":
		case dropBody && (name == "content-type" || name == "content-length"):
		case !sameHost && (name == "authorization" || name == "proxy-authorization" || name == "cookie"):
		default:
			next.Headers = append(next.Headers, header)
		}
	}
	return next, true
}

// do executes request without following redirects.
func (client *Client) do(ctx context.Context, request Request) (*Response, error) {
	timeout := request.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	events := &timeline{}
	record := &recorder{}
	ctx = httptrace.WithClientTrace(ctx, events.trace(record))

	var body io.Reader
	if len(request.Body) > 0 {
		body = bytes.NewReader(request.Body)
	}
	httpRequest, err := http.NewRequestWithContext(ctx, request.Method, request.URL, body)
	if err != nil {
		return nil, err
	}
	for _, header := range request.Headers {
		httpRequest.Header.Add(header.Name, header.Value)
	}
	if host := httpRequest.Header.Get("Host"); host != "" {
		httpRequest.Host = host
	}
	if len(httpRequest.Header.Values("User-Agent")) == 0 {
		httpRequest.Header.Set("User-Agent", client.userAgent)
	}
	if len(httpRequest.Header.Values("Accept-Encoding")) == 0 {
		httpRequest.Header.Set("Accept-Encoding", acceptEncoding)
	}

	if jar := request.Options.Jar; jar != nil {
		for _, cookie := range jar.Cookies(httpRequest.URL) {
			httpRequest.AddCookie(cookie)
		}
	}
	httpClient, err := client.httpClient(request.Options)
	if err != nil {
		return nil, err
	}

	events.begin()
	httpResponse, err := httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
	}
	if jar := request.Options.Jar; jar != nil {
		jar.SetCookies(httpRequest.URL, httpResponse.Cookies())
	}
	defer httpResponse.Body.Close()
	transferred, err := io.ReadAll(httpResponse.Body)
	end := time.Now()
	if err != nil {
		return nil, err
	}

	decoded, ok := decodeBody(transferred, httpResponse.Header.Values("Content-Encoding"))
	metrics := events.metrics(end)
	metrics.EffectiveRequest = record.bytes()
	if len(metrics.EffectiveRequest) == 0 {
		// Through a proxy, HTTPS requests are encrypted before recording.
		metrics.EffectiveRequest = reconstruct(httpRequest, request.Body)
	}
	metrics.RequestHeaderSize, metrics.RequestBodySize = splitSizes(metrics.EffectiveRequest)
	metrics.ResponseHeaderSize = responseHeaderSize(httpResponse)
	metrics.ResponseBodyTransferredSize = int64(len(transferred))
	metrics.ResponseBodyDecodedSize = int64(len(decoded))

	return &Response{
		StatusCode: httpResponse.StatusCode,
		Reason:     strings.TrimSpace(strings.TrimPrefix(httpResponse.Status, strconv.Itoa(httpResponse.StatusCode))),
		Proto:      httpResponse.Proto,
		Headers:    httpResponse.Header,
		Body:       decoded,
		Decoded:    ok,
		Metrics:    metrics,
	}, nil
}

func (record *recorder) write(data []byte) {
	record.mutex.Lock()
	defer record.mutex.Unlock()
	record.buffer.Write(data)
}

func (record *recorder) bytes() []byte {
	record.mutex.Lock()
	defer record.mutex.Unlock()
	return bytes.Clone(record.buffer.Bytes())
}

func (conn *recordingConn) Write(data []byte) (int, error) {
	written, err := conn.Conn.Write(data)
	if record := conn.recorder.Load(); record != nil {
		record.write(data[:written])
	}
	return written, err
}

func (events *timeline) trace(record *recorder) *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		DNSStart: func(httptrace.DNSStartInfo) { events.markFirst(&events.dnsStart) },
		DNSDone:  func(httptrace.DNSDoneInfo) { events.markFirst(&events.dnsDone) },
		ConnectStart: func(string, string) {
			events.markFirst(&events.connectStart)
		},
		ConnectDone: func(_, _ string, err error) {
			if err == nil {
				events.markFirst(&events.connectDone)
			}
		},
		TLSHandshakeStart: func() { events.markFirst(&events.tlsStart) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			if err == nil {
				events.markFirst(&events.tlsDone)
			}
		},
		GotConn: func(info httptrace.GotConnInfo) {
			if conn, ok := info.Conn.(*recordingConn); ok {
				conn.recorder.Store(record)
			}
			events.mutex.Lock()
			defer events.mutex.Unlock()
			events.gotConn = time.Now()
			events.reused = info.Reused
		},
		GotFirstResponseByte: func() { events.markFirst(&events.firstByte) },
	}
}

func (events *timeline) begin() {
	events.mutex.Lock()
	defer events.mutex.Unlock()
	events.start = time.Now()
}

func (events *timeline) markFirst(moment *time.Time) {
	now := time.Now()
	events.mutex.Lock()
	defer events.mutex.Unlock()
	if moment.IsZero() {
		*moment = now
	}
}

func (events *timeline) metrics(end time.Time) Metrics {
	events.mutex.Lock()
	defer events.mutex.Unlock()
	metrics := Metrics{
		Total:           end.Sub(events.start),
		Reused:          events.reused,
		TimeToFirstByte: between(events.gotConn, events.firstByte),
		Download:        between(events.firstByte, end),
	}
	if !events.reused {
		metrics.DNS = between(events.dnsStart, events.dnsDone)
		metrics.Connect = between(events.connectStart, events.connectDone)
		metrics.TLS = between(events.tlsStart, events.tlsDone)
	}
	return metrics
}

// reconstruct returns request as written, with body.
func reconstruct(request *http.Request, body []byte) []byte {
	clone := request.Clone(context.Background())
	clone.Body, clone.ContentLength = io.NopCloser(bytes.NewReader(body)), int64(len(body))
	var buffer bytes.Buffer
	clone.Write(&buffer)
	return buffer.Bytes()
}

// dialTLS establishes an HTTP/1.1 TLS connection and reports the handshake.
func dialTLS(ctx context.Context, dialer *net.Dialer, config *tls.Config, network, address string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	rawConn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	hostConfig := config.Clone()
	hostConfig.ServerName = host
	tlsConn := tls.Client(rawConn, hostConfig)
	trace := httptrace.ContextClientTrace(ctx)
	if trace != nil && trace.TLSHandshakeStart != nil {
		trace.TLSHandshakeStart()
	}
	err = tlsConn.HandshakeContext(ctx)
	if trace != nil && trace.TLSHandshakeDone != nil {
		trace.TLSHandshakeDone(tlsConn.ConnectionState(), err)
	}
	if err != nil {
		rawConn.Close()
		return nil, err
	}
	return &recordingConn{Conn: tlsConn}, nil
}

func between(from, to time.Time) time.Duration {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return 0
	}
	return to.Sub(from)
}

// decodeBody reverses the content encodings, or returns body and false.
func decodeBody(body []byte, encodingHeaders []string) ([]byte, bool) {
	var encodings []string
	for _, header := range encodingHeaders {
		for _, part := range strings.Split(header, ",") {
			encoding := strings.ToLower(strings.TrimSpace(part))
			if encoding != "" && encoding != "identity" {
				encodings = append(encodings, encoding)
			}
		}
	}
	decoded := body
	for idx := len(encodings) - 1; idx >= 0; idx-- {
		var err error
		switch encodings[idx] {
		case "gzip", "x-gzip":
			decoded, err = gunzip(decoded)
		case "deflate":
			decoded, err = inflate(decoded)
		default:
			return body, false
		}
		if err != nil {
			return body, false
		}
	}
	return decoded, true
}

func gunzip(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

// inflate accepts zlib as well as raw deflate.
func inflate(data []byte) ([]byte, error) {
	if reader, err := zlib.NewReader(bytes.NewReader(data)); err == nil {
		defer reader.Close()
		if decoded, err := io.ReadAll(reader); err == nil {
			return decoded, nil
		}
	}
	reader := flate.NewReader(bytes.NewReader(data))
	defer reader.Close()
	return io.ReadAll(reader)
}

func splitSizes(request []byte) (headerSize, bodySize int64) {
	end := bytes.Index(request, []byte("\r\n\r\n"))
	if end < 0 {
		return int64(len(request)), 0
	}
	headerSize = int64(end + 4)
	return headerSize, int64(len(request)) - headerSize
}

// responseHeaderSize computes the size of the status line and headers as
// transferred.
func responseHeaderSize(response *http.Response) int64 {
	size := len(response.Proto) + 1 + len(response.Status) + 2
	for name, values := range response.Header {
		for _, value := range values {
			size += len(name) + 2 + len(value) + 2
		}
	}
	if len(response.TransferEncoding) > 0 {
		size += len("Transfer-Encoding: ") + len(strings.Join(response.TransferEncoding, ", ")) + 2
	}
	return int64(size + 2)
}

// HasHeader reports whether headers hold name, case-insensitively.
func HasHeader(headers []Header, name string) bool {
	for _, header := range headers {
		if strings.EqualFold(header.Name, name) {
			return true
		}
	}
	return false
}

// IsAbsolute reports whether address has scheme and host.
func IsAbsolute(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Scheme != "" && parsed.Host != ""
}
