// Package transport executes HTTP requests and records their metrics.
package transport

import (
	"bytes"
	"compress/flate"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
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
	// Timeout limits the whole request including reading the body. Zero
	// means DefaultTimeout.
	Timeout time.Duration
}

// Response is the result of an executed request.
type Response struct {
	StatusCode int
	Reason     string
	Proto      string
	Headers    http.Header
	// Body is the response body, decoded according to its Content-Encoding.
	Body []byte
	// Decoded reports whether every Content-Encoding of the body could be
	// decoded. If not, Body holds the body as transferred.
	Decoded bool
	Metrics Metrics
}

// Metrics describes the execution of a request.
type Metrics struct {
	Total time.Duration
	// DNS, Connect and TLS are zero if the connection was reused.
	DNS     time.Duration
	Connect time.Duration
	TLS     time.Duration
	// TimeToFirstByte lasts from obtaining the connection, including writing
	// the request, to the first byte of the response.
	TimeToFirstByte time.Duration
	// Download lasts from the first byte of the response to the end of the
	// body.
	Download time.Duration
	Reused   bool

	RequestHeaderSize  int64
	RequestBodySize    int64
	ResponseHeaderSize int64
	// ResponseBodyTransferredSize is the size of the body before content
	// decoding, ResponseBodyDecodedSize the size after.
	ResponseBodyTransferredSize int64
	ResponseBodyDecodedSize     int64

	// EffectiveRequest holds the bytes of the request exactly as written to
	// the connection, before encryption.
	EffectiveRequest []byte
}

// Client executes requests over HTTP/1.1. It is safe for concurrent use.
type Client struct {
	httpClient *http.Client
	userAgent  string
}

type recorder struct {
	mutex  sync.Mutex
	buffer bytes.Buffer
}

// recordingConn copies everything written to the connection into the
// recorder of the request currently using it.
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

// newClient returns a client that verifies server certificates against roots,
// or against the system trust store if roots is nil.
func newClient(version string, roots *x509.CertPool) *Client {
	dialer := &net.Dialer{Timeout: DefaultTimeout, KeepAlive: 30 * time.Second}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	httpTransport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := dialer.DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			return &recordingConn{Conn: conn}, nil
		},
		DialTLSContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			return dialTLS(ctx, dialer, roots, network, address)
		},
		Protocols:          protocols,
		DisableCompression: true,
		IdleConnTimeout:    90 * time.Second,
	}
	return &Client{
		httpClient: &http.Client{
			Transport: httpTransport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		userAgent: "Alviss/" + version,
	}
}

// Do executes request and reads the whole response body. Cancelling ctx
// aborts the request.
func (client *Client) Do(ctx context.Context, request Request) (*Response, error) {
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

	events.begin()
	httpResponse, err := client.httpClient.Do(httpRequest)
	if err != nil {
		return nil, err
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

// dialTLS establishes a TLS connection that offers only HTTP/1.1 and reports
// the handshake to the client trace of ctx.
func dialTLS(ctx context.Context, dialer *net.Dialer, roots *x509.CertPool, network, address string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	rawConn, err := dialer.DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	tlsConn := tls.Client(rawConn, &tls.Config{
		ServerName: host,
		RootCAs:    roots,
		NextProtos: []string{"http/1.1"},
		MinVersion: tls.VersionTLS12,
	})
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

// decodeBody reverses the content encodings in the order they were applied.
// It returns body unchanged and false if an encoding is unknown or invalid.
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

// inflate accepts the zlib format required for "deflate" as well as the raw
// deflate format some servers send instead.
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

// responseHeaderSize computes the size of the status line and header fields
// as transferred, assuming the usual separators ": " and CRLF.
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

// HasHeader reports whether headers hold a header named name, compared
// case-insensitively.
func HasHeader(headers []Header, name string) bool {
	for _, header := range headers {
		if strings.EqualFold(header.Name, name) {
			return true
		}
	}
	return false
}

// IsAbsolute reports whether address is an absolute URL with scheme and
// host.
func IsAbsolute(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Scheme != "" && parsed.Host != ""
}
