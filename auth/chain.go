package auth

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/jsonpath"
)

// expiryFields are the fields holding an absolute expiry, in the order they
// are consulted (AUTH-021).
var expiryFields = []string{"expires_at", "expiry_date", "expires_on", "expiresAt", "expiryDate", "expiresOn"}

// timestampLayouts are the ISO 8601 forms of an absolute expiry.
var timestampLayouts = []string{time.RFC3339Nano, "2006-01-02T15:04:05Z0700", "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"}

// millisecondsFrom is the smallest Unix time taken as milliseconds rather
// than seconds.
const millisecondsFrom = 1e12

// ChainToken is the value of a chain authentication in the response of the
// last request of the chain, with its expiry if one can be determined
// (AUTH-015, AUTH-021).
type ChainToken struct {
	Value string
	// Expiry is the time the value expires; Expires reports whether it
	// could be determined.
	Expiry  time.Time
	Expires bool
}

// Valid reports whether the token is valid at now: its expiry is known and
// has not passed (AUTH-019).
func (token ChainToken) Valid(now time.Time) bool {
	return token.Expires && now.Before(token.Expiry)
}

// ReadChainToken reads the value at path in the JSON body of a response
// received at received. A JSON string yields its content, any other node its
// compact serialization. The expiry comes, in this order, from the field
// expires_in in seconds counted from receipt, from an absolute expiry field
// as ISO 8601 timestamp or Unix time, and from the claim exp of the value if
// it is a JWT (AUTH-021).
func ReadChainToken(body []byte, path string, received time.Time) (ChainToken, error) {
	query, err := jsonpath.Parse(path)
	if err != nil {
		return ChainToken{}, errors.New(i18n.Tr("The path %1 is no valid JSONPath.", path))
	}
	document, err := jsonpath.Decode(body)
	if err != nil {
		return ChainToken{}, errors.New(i18n.Tr("The response is no JSON document."))
	}
	nodes := query.Select(document)
	if len(nodes) == 0 {
		return ChainToken{}, errors.New(i18n.Tr("The path %1 selects no value in the response.", path))
	}
	token := ChainToken{Value: nodeText(nodes[0].Value)}
	if object, ok := document.(*jsonpath.Object); ok {
		if value, ok := object.Get("expires_in"); ok {
			if seconds, ok := number(value); ok {
				token.Expiry, token.Expires = received.Add(time.Duration(seconds*float64(time.Second))), true
				return token, nil
			}
		}
		for _, field := range expiryFields {
			if value, ok := object.Get(field); ok {
				if expiry, ok := timestamp(value); ok {
					token.Expiry, token.Expires = expiry, true
					return token, nil
				}
			}
		}
	}
	token.Expiry, token.Expires = jwtExpiry(token.Value)
	return token, nil
}

// nodeText returns the content of a JSON string or the compact JSON
// serialization of any other value.
func nodeText(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	encoded, _ := json.Marshal(toPlain(value))
	return string(encoded)
}

// toPlain converts a value of jsonpath.Decode into values encoding/json
// serializes in the same member order.
func toPlain(value any) any {
	switch typed := value.(type) {
	case *jsonpath.Object:
		var buffer bytes.Buffer
		buffer.WriteByte('{')
		for idx, member := range typed.Members {
			if idx > 0 {
				buffer.WriteByte(',')
			}
			name, _ := json.Marshal(member.Name)
			element, _ := json.Marshal(toPlain(member.Value))
			buffer.Write(name)
			buffer.WriteByte(':')
			buffer.Write(element)
		}
		buffer.WriteByte('}')
		return json.RawMessage(buffer.Bytes())
	case []any:
		elements := make([]any, len(typed))
		for idx, element := range typed {
			elements[idx] = toPlain(element)
		}
		return elements
	}
	return value
}

// number returns a JSON number or a string holding one.
func number(value any) (float64, bool) {
	var text string
	switch typed := value.(type) {
	case json.Number:
		text = typed.String()
	case string:
		text = strings.TrimSpace(typed)
	default:
		return 0, false
	}
	parsed, err := strconv.ParseFloat(text, 64)
	return parsed, err == nil && !math.IsInf(parsed, 0) && !math.IsNaN(parsed)
}

// timestamp returns an absolute expiry given as ISO 8601 timestamp or as Unix
// time in seconds or, from millisecondsFrom on, in milliseconds.
func timestamp(value any) (time.Time, bool) {
	if text, ok := value.(string); ok {
		for _, layout := range timestampLayouts {
			if parsed, err := time.Parse(layout, strings.TrimSpace(text)); err == nil {
				return parsed, true
			}
		}
	}
	unix, ok := number(value)
	if !ok {
		return time.Time{}, false
	}
	if unix >= millisecondsFrom {
		return time.UnixMilli(int64(unix)), true
	}
	return time.Unix(int64(unix), 0), true
}

// jwtExpiry returns the claim exp of value if it is a JWT. The signature is
// not checked.
func jwtExpiry(value string) (time.Time, bool) {
	parts := strings.Split(value, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}, false
	}
	var claims map[string]any
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	if decoder.Decode(&claims) != nil {
		return time.Time{}, false
	}
	exp, ok := number(claims["exp"])
	if !ok {
		return time.Time{}, false
	}
	return time.Unix(int64(exp), 0), true
}
