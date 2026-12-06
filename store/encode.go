package store

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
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

// encoder serializes the elements of one workspace.
type encoder struct {
	// names maps the identifiers of all elements that references can point
	// to onto their current names.
	names map[model.ULID]string
}

// Encode serializes the saved state of workspace according to SPECS Appendix
// A.2. Identical content always produces identical bytes (WS-003).
func Encode(workspace *model.Workspace) []byte {
	encode := encoder{names: currentNames(workspace)}
	apis := array{}
	for _, api := range workspace.APIs {
		apis = append(apis, encode.api(api))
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

func (encode encoder) api(api *model.API) object {
	values := api.Values.Saved()
	result := object{{"id", string(api.ID)}, {"name", api.Name}}
	if settings := encodeSettings(values.Settings); len(settings) > 0 {
		result = result.add("settings", settings)
	}
	result = result.addIf(values.Auth != nil, "auth", encode.auth(values.Auth))
	result = result.addIf(len(values.Headers) > 0, "headers", encode.headers(values.Headers))
	result = result.add("variables", encodeDeclarations(api.Variables))
	result = result.add("secrets", encodeDeclarations(api.Secrets))
	result = result.add("base_environment", encode.environment(api.BaseEnvironment, true))
	environments := array{}
	for _, environment := range api.Environments {
		environments = append(environments, encode.environment(environment, false))
	}
	result = result.add("environments", environments)
	return result.add("items", encode.items(api.Items))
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

func (encode encoder) environment(environment *model.Environment, base bool) object {
	if environment == nil {
		return object{}
	}
	values := environment.Values.Saved()
	result := object{{"id", string(environment.ID)}}
	// A base environment that was never renamed has no name (ENV-013).
	result = result.addIf(!base || environment.Name != "", "name", environment.Name)
	result = result.addIf(!base && values.Protected, "protected", true)
	result = result.addIf(values.BaseURL != "", "base_url", encode.text(values.BaseURL))
	entries := array{}
	for _, value := range values.Values {
		entries = append(entries, object{{"variable", encode.reference(value.Variable)}, {"value", value.Value}})
	}
	result = result.add("values", entries)
	result = result.addIf(len(values.Headers) > 0, "headers", encode.headers(values.Headers))
	if values.TLS != nil {
		result = result.add("tls", encode.tls(values.TLS))
	}
	return result
}

func (encode encoder) tls(tls *model.TLS) object {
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
			certificateObject = certificateObject.add("key_password_secret", encode.reference(*certificate.KeyPasswordSecret))
		}
		result = result.add("client_cert", certificateObject)
	}
	return result
}

func (encode encoder) items(items []model.Item) array {
	result := array{}
	for _, item := range items {
		switch typed := item.(type) {
		case *model.Chain:
			result = append(result, encode.chain(typed))
		case *model.Request:
			result = append(result, encode.request(typed))
		}
	}
	return result
}

// chain encodes a chain with the requests it refers to and its actions (SPECS
// Appendix A.6).
func (encode encoder) chain(chain *model.Chain) object {
	values := chain.Values.Saved()
	requests := array{}
	for _, id := range chain.Requests {
		requests = append(requests, string(id))
	}
	result := object{{"kind", model.KindChain}, {"id", string(chain.ID)}, {"name", chain.Name}, {"requests", requests}}
	if len(values.Actions) > 0 {
		actions := array{}
		for _, action := range values.Actions {
			actions = append(actions, object{{"id", string(action.ID)}, {"from", string(action.From)}, {"to", string(action.To)}, {"source", action.Source}}.
				addIf(action.SourceExpression != "", "source_expression", action.SourceExpression).
				add("target", action.Target).
				add("target_expression", action.TargetExpression).
				addIf(action.Template != "", "template", action.Template))
		}
		result = result.add("actions", actions)
	}
	return result
}

func (encode encoder) request(request *model.Request) object {
	values := request.Values.Saved()
	result := object{
		{"kind", "request"}, {"id", string(request.ID)}, {"name", request.Name},
		{"method", values.Method}, {"url", encode.text(values.URL)},
	}.
		addIf(len(values.Query) > 0, "query", encode.headers(values.Query)).
		addIf(len(values.Headers) > 0, "headers", encode.headers(values.Headers)).
		addIf(len(values.SuppressHeaders) > 0, "suppress_headers", encodeStrings(values.SuppressHeaders)).
		addIf(values.Auth != nil, "auth", encode.auth(values.Auth)).
		addIf(values.Body.Type != "" && values.Body.Type != model.BodyNone, "body", encode.body(values.Body)).
		addIf(values.TimeoutMS > 0, "timeout_ms", values.TimeoutMS).
		addIf(values.AutoExecute, "auto_execute", true).
		addIf(values.WarnBeforeExecute, "warn_before_execute", true)
	if len(values.Extractions) > 0 {
		extractions := array{}
		for _, extraction := range values.Extractions {
			extractions = append(extractions, encodeExtraction(extraction))
		}
		result = result.add("extractions", extractions)
	}
	return result
}

func (encode encoder) headers(headers []model.Header) array {
	result := array{}
	for _, header := range headers {
		result = append(result, object{{"name", header.Name}, {"value", encode.text(header.Value)}}.addIf(!header.Enabled, "enabled", false))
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

func (encode encoder) body(body model.Body) object {
	result := object{{"type", body.Type}}
	switch body.Type {
	case model.BodyJSON, model.BodyXML, model.BodyText:
		return result.add("lines", encode.texts(body.Lines))
	case model.BodyFormURLEncoded:
		return result.add("fields", encode.headers(body.Fields))
	case model.BodyMultipart:
		parts := array{}
		for _, part := range body.Parts {
			partObject := object{{"name", part.Name}, {"kind", part.Kind}}
			if part.Kind == model.PartFile {
				partObject = partObject.add("path", part.Path)
			} else {
				partObject = partObject.add("value", encode.text(part.Value))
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

func (encode encoder) auth(auth *model.Auth) object {
	if auth == nil {
		return nil
	}
	result := object{{"type", auth.Type}}
	switch auth.Type {
	case model.AuthBasic:
		return result.add("username", encode.text(auth.Username)).add("password", encode.text(auth.Password))
	case model.AuthBearer:
		return result.add("token", encode.text(auth.Token))
	case model.AuthAPIKey:
		return result.add("name", encode.text(auth.Name)).add("value", encode.text(auth.Value)).add("in", auth.In)
	case model.AuthOAuth2ClientCredentials:
		return result.add("token_url", encode.text(auth.TokenURL)).
			add("client_id", encode.text(auth.ClientID)).
			add("client_secret", encode.text(auth.ClientSecret)).
			addIf(auth.Scope != "", "scope", encode.text(auth.Scope)).
			addIf(len(auth.ExtraParams) > 0, "extra_params", encode.headers(auth.ExtraParams)).
			add("client_auth", auth.ClientAuth).
			addIf(auth.ExpiryMarginS != model.DefaultExpiryMarginS, "expiry_margin_s", auth.ExpiryMarginS).
			addIf(auth.RetryOn401, "retry_on_401", true)
	case model.AuthChain:
		return result.add("chain", string(auth.Chain)).
			addIf(auth.Source != model.DefaultChainSource, "source", auth.Source).
			add("apply", auth.Apply).
			addIf(auth.Apply != model.ApplyBearer, "name", encode.text(auth.Name))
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

// reference writes reference in storage form with the current name of the
// referenced element (TPL-012).
func (encode encoder) reference(reference model.Reference) string {
	if name, ok := encode.names[reference.ID]; ok {
		reference.Name = name
	}
	return reference.Name + "@" + string(reference.ID)
}

// text returns a template with the names stored in its references updated to
// the current names (TPL-012).
func (encode encoder) text(value string) string {
	return template.Rename(value, func(id model.ULID) (string, bool) {
		name, ok := encode.names[id]
		return name, ok
	})
}

func (encode encoder) texts(values []string) array {
	result := array{}
	for _, value := range values {
		result = append(result, encode.text(value))
	}
	return result
}

// currentNames returns the names of all elements of workspace that
// references can point to, from their saved state.
func currentNames(workspace *model.Workspace) map[model.ULID]string {
	names := map[model.ULID]string{}
	for _, api := range workspace.APIs {
		names[api.ID] = api.Name
		for _, declaration := range append(append([]*model.Declaration{}, api.Variables...), api.Secrets...) {
			names[declaration.ID] = declaration.Name
		}
		for _, item := range api.Items {
			if request, ok := item.(*model.Request); ok {
				names[request.ID] = request.Name
				for _, extraction := range request.Values.Saved().Extractions {
					names[extraction.ID] = extraction.Name
				}
			}
		}
	}
	return names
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
