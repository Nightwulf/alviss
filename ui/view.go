package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime"
	"sort"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/transport"
)

const (
	stateOK        = "ok"
	stateError     = "error"
	stateCancelled = "cancelled"

	languageJSON = "json"
	languageXML  = "xml"
	languageText = "text"
)

// responseView is the response as shown by the bridge, see
// bridge_show_response in bridge.h. The displayed text is passed to the
// bridge separately from the JSON description.
type responseView struct {
	State            string       `json:"state"`
	Error            string       `json:"error,omitempty"`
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

	// Body is the decoded body, text the body as displayed.
	Body string        `json:"-"`
	text *responseText `json:"-"`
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
}

// textDecoder converts data from the named character set to UTF-8 and
// reports false if the character set is unknown.
type textDecoder func(charset string, data []byte) (string, bool)

// buildView prepares the result of a request for the response view.
func buildView(response *transport.Response, err error, decode textDecoder) responseView {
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
		Metrics:          convertMetrics(response.Metrics),
		EffectiveRequest: strings.ToValidUTF8(string(response.Metrics.EffectiveRequest), "�"),
	}
	if !response.Decoded {
		view.Notice = i18n.Tr("The content encoding %1 could not be decoded. The body is shown as transferred.",
			strings.Join(response.Headers.Values("Content-Encoding"), ", "))
	}
	var notice string
	view.Body, view.Language, notice = decodeBody(response.Body, response.Headers.Get("Content-Type"), decode)
	if notice != "" {
		view.Notice = strings.TrimSpace(view.Notice + " " + notice)
	}
	view.text = newResponseText(view.Body, view.Language)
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
		return `{"state":"error","error":` + quoteJSON(err.Error()) + `}`
	}
	return buffer.String()
}

func quoteJSON(text string) string {
	quoted, _ := json.Marshal(text)
	return string(quoted)
}
