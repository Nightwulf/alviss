package store

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"nightwulf.org/alviss/model"
)

// inlineWidth is the maximum line width, including indentation, up to which
// an object whose members are all scalars is written on one line.
const inlineWidth = 100

// object is a JSON object with members in serialization order.
type object []entry

type entry struct {
	key   string
	value any
}

// array is a JSON array.
type array []any

// Encode serializes the saved state of workspace according to SPECS Appendix
// A.2. Identical content always produces identical bytes (WS-003).
func Encode(workspace *model.Workspace) []byte {
	apis := array{}
	for _, api := range workspace.APIs {
		apis = append(apis, encodeAPI(api))
	}
	root := object{
		{"schema_version", model.SchemaVersion},
		{"id", string(workspace.ID)},
		{"name", workspace.Name},
		{"apis", apis},
	}
	var output strings.Builder
	writeValue(&output, root, 0, 0, true)
	output.WriteByte('\n')
	return []byte(output.String())
}

func (members object) add(key string, value any) object {
	return append(members, entry{key, value})
}

// addIf adds the member only if condition holds, which omits optional members
// holding their default value.
func (members object) addIf(condition bool, key string, value any) object {
	if condition {
		return members.add(key, value)
	}
	return members
}

func encodeAPI(api *model.API) object {
	values := api.Values.Saved()
	result := object{{"id", string(api.ID)}, {"name", api.Name}}
	if settings := encodeSettings(values.Settings); len(settings) > 0 {
		result = result.add("settings", settings)
	}
	result = result.addIf(values.Auth != nil, "auth", encodeAuth(values.Auth))
	result = result.addIf(len(values.Headers) > 0, "headers", encodeHeaders(values.Headers))
	result = result.add("variables", encodeDeclarations(api.Variables))
	result = result.add("secrets", encodeDeclarations(api.Secrets))
	result = result.add("base_environment", encodeEnvironment(api.BaseEnvironment, true))
	environments := array{}
	for _, environment := range api.Environments {
		environments = append(environments, encodeEnvironment(environment, false))
	}
	result = result.add("environments", environments)
	return result.add("items", encodeItems(api.Items))
}

func encodeSettings(settings model.Settings) object {
	defaults := model.DefaultSettings()
	return object{}.
		addIf(settings.TimeoutMS != defaults.TimeoutMS, "timeout_ms", settings.TimeoutMS).
		addIf(settings.FollowRedirects != defaults.FollowRedirects, "follow_redirects", settings.FollowRedirects).
		addIf(settings.MaxRedirects != defaults.MaxRedirects, "max_redirects", settings.MaxRedirects).
		addIf(settings.Cookies != defaults.Cookies, "cookies", settings.Cookies).
		addIf(settings.Proxy != "", "proxy", settings.Proxy)
}

func encodeDeclarations(declarations []*model.Declaration) array {
	result := array{}
	for _, declaration := range declarations {
		result = append(result, object{{"id", string(declaration.ID)}, {"name", declaration.Name}})
	}
	return result
}

func encodeEnvironment(environment *model.Environment, base bool) object {
	if environment == nil {
		return object{}
	}
	values := environment.Values.Saved()
	result := object{{"id", string(environment.ID)}}
	result = result.addIf(!base, "name", environment.Name)
	result = result.addIf(!base && values.Protected, "protected", true)
	result = result.addIf(values.BaseURL != "", "base_url", values.BaseURL)
	entries := array{}
	for _, value := range values.Values {
		entries = append(entries, object{{"variable", encodeReference(value.Variable)}, {"value", value.Value}})
	}
	result = result.add("values", entries)
	if values.TLS != nil {
		result = result.add("tls", encodeTLS(values.TLS))
	}
	return result
}

func encodeTLS(tls *model.TLS) object {
	result := object{}.addIf(!tls.Verify, "verify", false)
	if len(tls.CAFiles) > 0 {
		files := array{}
		for _, file := range tls.CAFiles {
			files = append(files, file)
		}
		result = result.add("ca_files", files)
	}
	if certificate := tls.ClientCert; certificate != nil {
		certificateObject := object{{"cert_file", certificate.CertFile}, {"key_file", certificate.KeyFile}}
		if certificate.KeyPasswordSecret != nil {
			certificateObject = certificateObject.add("key_password_secret", encodeReference(*certificate.KeyPasswordSecret))
		}
		result = result.add("client_cert", certificateObject)
	}
	return result
}

func encodeItems(items []model.Item) array {
	result := array{}
	for _, item := range items {
		switch typed := item.(type) {
		case *model.Group:
			result = append(result, encodeGroup(typed))
		case *model.Request:
			result = append(result, encodeRequest(typed))
		}
	}
	return result
}

func encodeGroup(group *model.Group) object {
	values := group.Values.Saved()
	return object{{"kind", "group"}, {"id", string(group.ID)}, {"name", group.Name}}.
		addIf(values.Auth != nil, "auth", encodeAuth(values.Auth)).
		addIf(len(values.Headers) > 0, "headers", encodeHeaders(values.Headers)).
		addIf(len(values.SuppressHeaders) > 0, "suppress_headers", encodeStrings(values.SuppressHeaders)).
		add("items", encodeItems(group.Items))
}

func encodeRequest(request *model.Request) object {
	values := request.Values.Saved()
	result := object{
		{"kind", "request"}, {"id", string(request.ID)}, {"name", request.Name},
		{"method", values.Method}, {"url", values.URL},
	}.
		addIf(len(values.Query) > 0, "query", encodeHeaders(values.Query)).
		addIf(len(values.Headers) > 0, "headers", encodeHeaders(values.Headers)).
		addIf(len(values.SuppressHeaders) > 0, "suppress_headers", encodeStrings(values.SuppressHeaders)).
		addIf(values.Auth != nil, "auth", encodeAuth(values.Auth)).
		addIf(values.Body.Type != "" && values.Body.Type != model.BodyNone, "body", encodeBody(values.Body)).
		addIf(values.TimeoutMS > 0, "timeout_ms", values.TimeoutMS).
		addIf(values.AutoExecute, "auto_execute", true)
	if len(values.Extractions) > 0 {
		extractions := array{}
		for _, extraction := range values.Extractions {
			extractions = append(extractions, encodeExtraction(extraction))
		}
		result = result.add("extractions", extractions)
	}
	return result
}

func encodeHeaders(headers []model.Header) array {
	result := array{}
	for _, header := range headers {
		result = append(result, object{{"name", header.Name}, {"value", header.Value}}.addIf(!header.Enabled, "enabled", false))
	}
	return result
}

func encodeStrings(values []string) array {
	result := array{}
	for _, value := range values {
		result = append(result, value)
	}
	return result
}

func encodeBody(body model.Body) object {
	result := object{{"type", body.Type}}
	switch body.Type {
	case model.BodyJSON, model.BodyXML, model.BodyText:
		return result.add("lines", encodeStrings(body.Lines))
	case model.BodyFormURLEncoded:
		return result.add("fields", encodeHeaders(body.Fields))
	case model.BodyMultipart:
		parts := array{}
		for _, part := range body.Parts {
			partObject := object{{"name", part.Name}, {"kind", part.Kind}}
			if part.Kind == model.PartFile {
				partObject = partObject.add("path", part.Path)
			} else {
				partObject = partObject.add("value", part.Value)
			}
			partObject = partObject.addIf(part.ContentType != "", "content_type", part.ContentType)
			parts = append(parts, partObject.addIf(!part.Enabled, "enabled", false))
		}
		return result.add("parts", parts)
	case model.BodyBinary:
		return result.add("path", body.Path)
	}
	return result
}

func encodeAuth(auth *model.Auth) object {
	if auth == nil {
		return nil
	}
	result := object{{"type", auth.Type}}
	switch auth.Type {
	case model.AuthBasic:
		return result.add("username", auth.Username).add("password", auth.Password)
	case model.AuthBearer:
		return result.add("token", auth.Token)
	case model.AuthAPIKey:
		return result.add("name", auth.Name).add("value", auth.Value).add("in", auth.In)
	case model.AuthOAuth2ClientCredentials:
		return result.add("token_url", auth.TokenURL).
			add("client_id", auth.ClientID).
			add("client_secret", auth.ClientSecret).
			addIf(auth.Scope != "", "scope", auth.Scope).
			addIf(len(auth.ExtraParams) > 0, "extra_params", encodeHeaders(auth.ExtraParams)).
			add("client_auth", auth.ClientAuth).
			addIf(auth.ExpiryMarginS != model.DefaultExpiryMarginS, "expiry_margin_s", auth.ExpiryMarginS).
			addIf(auth.RetryOn401, "retry_on_401", true)
	}
	return result
}

func encodeExtraction(extraction model.Extraction) object {
	result := object{{"id", string(extraction.ID)}, {"name", extraction.Name}, {"source", extraction.Source}}.
		addIf(extraction.Source != model.SourceStatus, "expression", extraction.Expression).
		addIf(extraction.Sensitive, "sensitive", true)
	if lifetime := extraction.Lifetime; lifetime != nil {
		if lifetime.Seconds != nil {
			result = result.add("lifetime", object{{"seconds", *lifetime.Seconds}})
		} else {
			result = result.add("lifetime", object{{"field", lifetime.Field}})
		}
	}
	return result.addIf(extraction.RetryOn401, "retry_on_401", true)
}

func encodeReference(reference model.Reference) string {
	return reference.Name + "@" + string(reference.ID)
}

// writeValue writes value at the given indentation. column is the width
// already used on the current line, last tells whether a comma follows.
func writeValue(output *strings.Builder, value any, indent, column int, last bool) {
	switch typed := value.(type) {
	case object:
		writeObject(output, typed, indent, column, last)
	case array:
		if len(typed) == 0 {
			output.WriteString("[]")
			return
		}
		output.WriteString("[\n")
		for idx, item := range typed {
			output.WriteString(strings.Repeat(" ", indent+2))
			writeValue(output, item, indent+2, indent+2, idx == len(typed)-1)
			if idx < len(typed)-1 {
				output.WriteByte(',')
			}
			output.WriteByte('\n')
		}
		output.WriteString(strings.Repeat(" ", indent))
		output.WriteByte(']')
	default:
		output.WriteString(scalar(value))
	}
}

func writeObject(output *strings.Builder, members object, indent, column int, last bool) {
	if len(members) == 0 {
		output.WriteString("{}")
		return
	}
	if inline, ok := inlineObject(members); ok {
		width := column + utf8.RuneCountInString(inline)
		if !last {
			width++
		}
		if width <= inlineWidth {
			output.WriteString(inline)
			return
		}
	}
	output.WriteString("{\n")
	for idx, member := range members {
		prefix := strings.Repeat(" ", indent+2) + quote(member.key) + ": "
		output.WriteString(prefix)
		isLast := idx == len(members)-1
		writeValue(output, member.value, indent+2, utf8.RuneCountInString(prefix), isLast)
		if !isLast {
			output.WriteByte(',')
		}
		output.WriteByte('\n')
	}
	output.WriteString(strings.Repeat(" ", indent))
	output.WriteByte('}')
}

// inlineObject returns the one-line form of an object whose members are all
// scalars.
func inlineObject(members object) (string, bool) {
	parts := make([]string, 0, len(members))
	for _, member := range members {
		switch member.value.(type) {
		case object, array:
			return "", false
		}
		parts = append(parts, quote(member.key)+": "+scalar(member.value))
	}
	return "{ " + strings.Join(parts, ", ") + " }", true
}

func scalar(value any) string {
	switch typed := value.(type) {
	case string:
		return quote(typed)
	case int:
		return strconv.Itoa(typed)
	case bool:
		return strconv.FormatBool(typed)
	}
	panic(fmt.Sprintf("store: unsupported value %T", value))
}

// quote writes text as JSON string. Only the quotation mark, the backslash
// and control characters are escaped; all other characters, including
// non-ASCII ones, are written as UTF-8 (SPECS Appendix A.2).
func quote(text string) string {
	var quoted strings.Builder
	quoted.WriteByte('"')
	for _, char := range strings.ToValidUTF8(text, "�") {
		switch char {
		case '"':
			quoted.WriteString(`\"`)
		case '\\':
			quoted.WriteString(`\\`)
		case '\b':
			quoted.WriteString(`\b`)
		case '\f':
			quoted.WriteString(`\f`)
		case '\n':
			quoted.WriteString(`\n`)
		case '\r':
			quoted.WriteString(`\r`)
		case '\t':
			quoted.WriteString(`\t`)
		default:
			if char < 0x20 {
				fmt.Fprintf(&quoted, `\u%04x`, char)
			} else {
				quoted.WriteRune(char)
			}
		}
	}
	quoted.WriteByte('"')
	return quoted.String()
}
