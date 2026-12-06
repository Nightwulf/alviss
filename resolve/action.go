package resolve

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/jsonpath"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

// ActionSource is the response of the source request of an action.
type ActionSource struct {
	Status  int
	Headers http.Header
	Body    []byte
}

// ApplyActions applies the actions of a chain run that target the request
// to to prepared, at send time and without changing the stored request
// (CHN-005, CHN-006). bodyType is the body type of the request, sources the
// responses of the run by request. An action that cannot be applied stops
// with an error naming the reason (CHN-007).
func ApplyActions(prepared *Outgoing, actions []model.Action, to model.ULID, bodyType string, sources map[model.ULID]ActionSource) error {
	for _, action := range actions {
		if action.To != to {
			continue
		}
		source, ok := sources[action.From]
		if !ok {
			return errors.New(i18n.Tr("The source request has no response in this run."))
		}
		text, value, err := actionValue(action, source)
		if err != nil {
			return err
		}
		if action.Template != "" {
			text = strings.ReplaceAll(action.Template, model.ValuePlaceholder, text)
			value, _ = json.Marshal(text)
		}
		switch action.Target {
		case model.TargetBody:
			err = setBodyValue(prepared, action.TargetExpression, bodyType, value)
		case model.TargetQuery:
			prepared.Request.URL = setQuery(prepared.Request.URL, action.TargetExpression, text)
		default:
			setActionHeader(prepared, action.TargetExpression, text)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// actionValue returns the value of the source of action in source as text
// and as JSON. A JSON string yields its content as text, any other node its
// compact serialization (EXT-006).
func actionValue(action model.Action, source ActionSource) (string, []byte, error) {
	switch action.Source {
	case model.SourceStatus:
		text := strconv.Itoa(source.Status)
		return text, []byte(text), nil
	case model.SourceHeader:
		// The first occurrence counts, names are compared case-insensitively
		// (EXT-003, EXT-004).
		values := source.Headers.Values(action.SourceExpression)
		if len(values) == 0 {
			return "", nil, errors.New(i18n.Tr("The response has no header %1.", action.SourceExpression))
		}
		value, _ := json.Marshal(values[0])
		return values[0], value, nil
	}
	start, end, err := locate(source.Body, action.SourceExpression, i18n.Tr("The response is no JSON document."),
		i18n.Tr("The path %1 selects no value in the response.", action.SourceExpression))
	if err != nil {
		return "", nil, err
	}
	raw := source.Body[start:end]
	if raw[0] == '"' {
		var text string
		json.Unmarshal(raw, &text)
		return text, raw, nil
	}
	var compact bytes.Buffer
	json.Compact(&compact, raw)
	return compact.String(), compact.Bytes(), nil
}

// locate returns the offsets of the value at the singular path in the JSON
// text, end exclusive, or an error with invalid if text is no JSON and
// missing if the path selects no value.
func locate(text []byte, path, invalid, missing string) (start, end int, err error) {
	query, err := jsonpath.Parse(path)
	if err != nil {
		return 0, 0, errors.New(i18n.Tr("The path %1 is no valid JSONPath.", path))
	}
	segments, ok := query.Segments()
	if !ok {
		return 0, 0, errors.New(i18n.Tr("The path %1 must select exactly one value.", path))
	}
	start, end, found, err := jsonpath.Locate(text, segments)
	switch {
	case err != nil:
		return 0, 0, errors.New(invalid)
	case !found:
		return 0, 0, errors.New(missing)
	}
	return start, end, nil
}

// setBodyValue replaces the value at path in the JSON body of prepared by
// value, keeping the rest of the body as it is (CHN-006).
func setBodyValue(prepared *Outgoing, path, bodyType string, value []byte) error {
	if bodyType != model.BodyJSON {
		return errors.New(i18n.Tr("The request has no JSON body."))
	}
	body, err := prepared.Body()
	if err != nil {
		// not testable: the body of the type json is held in memory, so
		// reading it never fails.
		return err
	}
	start, end, err := locate(body, path, i18n.Tr("The body of the request is no valid JSON."),
		i18n.Tr("The path %1 selects no value in the body of the request.", path))
	if err != nil {
		return err
	}
	replaced := append(append(append([]byte{}, body[:start]...), value...), body[end:]...)
	prepared.Body = func() ([]byte, error) { return replaced, nil }
	return nil
}

// setQuery sets the query parameter name of address to value: the first
// parameter of that name is replaced, otherwise one is appended. The other
// parameters keep their order and encoding.
func setQuery(address, name, value string) string {
	base, query, _ := strings.Cut(address, "?")
	encoded := url.QueryEscape(name) + "=" + url.QueryEscape(value)
	var parts []string
	replaced := false
	if query != "" {
		for _, part := range strings.Split(query, "&") {
			key, _, _ := strings.Cut(part, "=")
			if unescaped, err := url.QueryUnescape(key); err == nil && unescaped == name && !replaced {
				part, replaced = encoded, true
			}
			parts = append(parts, part)
		}
	}
	if !replaced {
		parts = append(parts, encoded)
	}
	return base + "?" + strings.Join(parts, "&")
}

// setActionHeader sets the header name of prepared to text after its
// authentication (CHN-019). In the headers Authorization and
// Proxy-Authorization, only the credentials after the scheme of the value
// the authentication sets are replaced (CHN-020); an access token that the
// action replaces is not obtained.
func setActionHeader(prepared *Outgoing, name, text string) {
	if strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "Proxy-Authorization") {
		scheme := ""
		for _, header := range prepared.Request.Headers {
			if strings.EqualFold(header.Name, name) {
				if before, _, found := strings.Cut(header.Value, " "); found {
					scheme = before
				}
				break
			}
		}
		if scheme == "" && prepared.OAuth != nil && strings.EqualFold(name, "Authorization") {
			scheme = "Bearer"
		}
		if strings.EqualFold(name, "Authorization") {
			prepared.OAuth = nil
		}
		if prefix := scheme + " "; scheme != "" && !strings.HasPrefix(strings.ToLower(text), strings.ToLower(prefix)) {
			text = prefix + text
		}
	}
	prepared.Request.Headers = setHeader(prepared.Request.Headers, name, text)
}

// setHeader sets the header name to value: the first header of that name,
// compared case-insensitively, is replaced, otherwise one is appended.
func setHeader(headers []transport.Header, name, value string) []transport.Header {
	result := append([]transport.Header{}, headers...)
	for idx := range result {
		if strings.EqualFold(result[idx].Name, name) {
			result[idx].Value = value
			return result
		}
	}
	return append(result, transport.Header{Name: name, Value: value})
}

// ApplyChainToken applies the value of the chain authentication of prepared
// as bearer token, header or query parameter, masked in the effective
// request (AUTH-015, SEC-012).
func ApplyChainToken(prepared *Outgoing, value string) {
	chain := prepared.Chain
	if chain == nil {
		return
	}
	prepared.Sensitive = append(prepared.Sensitive, value)
	switch chain.Apply {
	case model.ApplyHeader:
		prepared.Request.Headers = setHeader(prepared.Request.Headers, chain.Name, value)
	case model.ApplyQuery:
		prepared.Request.URL = setQuery(prepared.Request.URL, chain.Name, value)
	default:
		prepared.Request.Headers = setHeader(prepared.Request.Headers, "Authorization", "Bearer "+value)
	}
}
