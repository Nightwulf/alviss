package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"sort"
	"strings"
	"unicode/utf8"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

const (
	stateOK        = "ok"
	stateError     = "error"
	stateCancelled = "cancelled"
	// stateNone shows no response, for a request without retained response.
	stateNone = "none"

	languageJSON = "json"
	languageXML  = "xml"
	languageText = "text"
)

// responseView is the response as shown by the bridge, see
// bridge_show_response in bridge.h. The displayed text is passed to the
// bridge separately from the JSON description.
type responseView struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// ReceivedAt is the time the response was received, in RFC 3339 format
	// (MET-012).
	ReceivedAt       string       `json:"received_at,omitempty"`
	Status           int          `json:"status,omitempty"`
	Reason           string       `json:"reason,omitempty"`
	Headers          []viewHeader `json:"headers,omitempty"`
	Metrics          *viewMetrics `json:"metrics,omitempty"`
	EffectiveRequest string       `json:"effective_request,omitempty"`
	Language         string       `json:"language,omitempty"`
	Notice           string       `json:"notice,omitempty"`
	// Truncated reports whether the response view displays only the
	// beginning of the text unless view all is enabled (RSP-023).
	Truncated bool `json:"truncated,omitempty"`
	// Paths reports whether the JSONPath at the cursor is available
	// (RSP-027).
	Paths bool `json:"paths,omitempty"`
	// HasBody reports whether there is a body to save (RSP-014). Binary
	// reports a body that is not text, which is described by its media type
	// and size instead of being displayed (RSP-009).
	HasBody   bool   `json:"has_body,omitempty"`
	Binary    bool   `json:"binary,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	BodySize  int    `json:"body_size,omitempty"`

	// Body is the decoded body as text, text the body as displayed and
	// received the body as received, after content decoding.
	Body     string        `json:"-"`
	text     *responseText `json:"-"`
	received []byte        `json:"-"`
	// display identifies the response and keeps how the user left it, or is
	// nil for views that are no response (RSP-032).
	display *responseDisplay
}

// responseDisplay is how the user left a response in the response view, kept
// in memory only while its workspace is open (RSP-032, RSP-033). Every send
// operation creates a new one; showing the same response again shares it.
type responseDisplay struct {
	// state is the state returned by the bridge, see
	// bridge_response_state in bridge.h, or empty.
	state string
	// request is the request the response belongs to.
	request model.ULID
	// key identifies the response for the bridge once it was shown, see
	// bridge_show_response in bridge.h. view and encoded are its prepared
	// view while the bridge keeps its document, else nil (RSP-035).
	key     int64
	view    *responseView
	encoded string
}

type viewHeader struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type viewMetrics struct {
	TotalMicros                  int64 `json:"total_us"`
	DNSMicros                    int64 `json:"dns_us"`
	ConnectMicros                int64 `json:"connect_us"`
	TLSMicros                    int64 `json:"tls_us"`
	TimeToFirstByteMicros        int64 `json:"ttfb_us"`
	DownloadMicros               int64 `json:"download_us"`
	Reused                       bool  `json:"reused"`
	RequestHeaderBytes           int64 `json:"request_header_bytes"`
	RequestBodyBytes             int64 `json:"request_body_bytes"`
	ResponseHeaderBytes          int64 `json:"response_header_bytes"`
	ResponseBodyTransferredBytes int64 `json:"response_body_transferred_bytes"`
	ResponseBodyDecodedBytes     int64 `json:"response_body_decoded_bytes"`
	// Hops are the redirects followed before the response, each with its
	// metrics (MET-006).
	Hops []viewHop `json:"hops,omitempty"`
}

// viewHop is a redirect followed before the response.
type viewHop struct {
	URL     string       `json:"url"`
	Status  int          `json:"status"`
	Reason  string       `json:"reason"`
	Metrics *viewMetrics `json:"metrics"`
}

// textDecoder converts data from the named character set to UTF-8 and
// reports false if the character set is unknown.
type textDecoder func(charset string, data []byte) (string, bool)

// buildView prepares the result of a request for the response view. Text
// bodies above limit bytes are displayed shortened (RSP-023).
func buildView(response *transport.Response, err error, decode textDecoder, limit int) responseView {
	switch {
	case errors.Is(err, context.Canceled):
		return responseView{State: stateCancelled}
	case errors.Is(err, context.DeadlineExceeded):
		return responseView{State: stateError, Error: i18n.Tr("The request timed out.")}
	case err != nil:
		return responseView{State: stateError, Error: i18n.Tr("The request failed: %1", err)}
	}

	view := responseView{
		State:            stateOK,
		Status:           response.StatusCode,
		Reason:           response.Reason,
		Headers:          sortedHeaders(response),
		Metrics:          convertResponseMetrics(response),
		EffectiveRequest: strings.ToValidUTF8(string(response.Metrics.EffectiveRequest), "�"),
	}
	if !response.Decoded {
		view.Notice = i18n.Tr("The content encoding %1 could not be decoded. The body is shown as transferred.",
			strings.Join(response.Headers.Values("Content-Encoding"), ", "))
	}
	view.received, view.HasBody, view.BodySize = response.Body, len(response.Body) > 0, len(response.Body)
	mediaType, parameters, _ := mime.ParseMediaType(response.Headers.Get("Content-Type"))
	if view.HasBody && !isText(mediaType, parameters, response.Body) {
		view.Binary = true
		view.MediaType = mediaType
		if view.MediaType == "" {
			view.MediaType = "application/octet-stream"
		}
		return view
	}
	var notice string
	view.Body, view.Language, notice = decodeBody(response.Body, response.Headers.Get("Content-Type"), decode)
	if notice != "" {
		view.Notice = strings.TrimSpace(view.Notice + " " + notice)
	}
	view.text = newResponseText(view.Body, view.Language, limit)
	if view.text != nil {
		view.Truncated, view.Paths = view.text.Truncated(), view.text.json
	}
	return view
}

// decodeBody decodes body according to the charset declared by contentType,
// and as UTF-8 where none is declared. It also determines the language of the
// body for pretty-printing and highlighting.
func decodeBody(body []byte, contentType string, decode textDecoder) (text, language, notice string) {
	mediaType, parameters, err := mime.ParseMediaType(contentType)
	if err != nil {
		mediaType, parameters = "", nil
	}
	language = languageOf(mediaType)
	charset := strings.ToLower(parameters["charset"])
	switch charset {
	case "", "utf-8", "utf8", "us-ascii":
		return strings.ToValidUTF8(string(body), "�"), language, ""
	}
	if decoded, ok := decode(charset, body); ok {
		return decoded, language, ""
	}
	return strings.ToValidUTF8(string(body), "�"), language,
		i18n.Tr("The charset %1 is not supported. The body is shown as UTF-8.", parameters["charset"])
}

// isText reports whether a body of mediaType is text and can be displayed
// (RSP-009). Text media types, JSON and XML and bodies declaring a charset are
// text; a body without media type is text if it is valid UTF-8 without NUL
// bytes.
func isText(mediaType string, parameters map[string]string, body []byte) bool {
	switch mediaType {
	case "application/javascript", "application/ecmascript", "application/x-www-form-urlencoded",
		"application/yaml", "application/x-yaml", "application/x-ndjson", "application/graphql":
		return true
	case "":
		return utf8.Valid(body) && !bytes.Contains(body, []byte{0})
	}
	return strings.HasPrefix(mediaType, "text/") || languageOf(mediaType) != languageText || parameters["charset"] != ""
}

func languageOf(mediaType string) string {
	switch {
	case mediaType == "application/json" || strings.HasSuffix(mediaType, "+json"):
		return languageJSON
	case mediaType == "application/xml" || mediaType == "text/xml" || strings.HasSuffix(mediaType, "+xml"):
		return languageXML
	default:
		return languageText
	}
}

func sortedHeaders(response *transport.Response) []viewHeader {
	names := make([]string, 0, len(response.Headers))
	for name := range response.Headers {
		names = append(names, name)
	}
	sort.Strings(names)
	var headers []viewHeader
	for _, name := range names {
		for _, value := range response.Headers[name] {
			headers = append(headers, viewHeader{Name: name, Value: value})
		}
	}
	return headers
}

// convertResponseMetrics returns the metrics of response with those of the
// redirects followed before it (MET-006).
func convertResponseMetrics(response *transport.Response) *viewMetrics {
	metrics := convertMetrics(response.Metrics)
	for _, hop := range response.Hops {
		metrics.Hops = append(metrics.Hops, viewHop{URL: hop.URL, Status: hop.StatusCode, Reason: hop.Reason, Metrics: convertMetrics(hop.Metrics)})
	}
	return metrics
}

func convertMetrics(metrics transport.Metrics) *viewMetrics {
	return &viewMetrics{
		TotalMicros:                  metrics.Total.Microseconds(),
		DNSMicros:                    metrics.DNS.Microseconds(),
		ConnectMicros:                metrics.Connect.Microseconds(),
		TLSMicros:                    metrics.TLS.Microseconds(),
		TimeToFirstByteMicros:        metrics.TimeToFirstByte.Microseconds(),
		DownloadMicros:               metrics.Download.Microseconds(),
		Reused:                       metrics.Reused,
		RequestHeaderBytes:           metrics.RequestHeaderSize,
		RequestBodyBytes:             metrics.RequestBodySize,
		ResponseHeaderBytes:          metrics.ResponseHeaderSize,
		ResponseBodyTransferredBytes: metrics.ResponseBodyTransferredSize,
		ResponseBodyDecodedBytes:     metrics.ResponseBodyDecodedSize,
	}
}

func encodeView(view responseView) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(view); err != nil {
		// not testable: responseView holds only types that always encode.
		return `{"state":"error","error":` + quoteJSON(err.Error()) + `}`
	}
	return buffer.String()
}

func quoteJSON(text string) string {
	quoted, _ := json.Marshal(text)
	return string(quoted)
}
