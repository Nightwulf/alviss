package store

import (
	"fmt"
	"strconv"
	"strings"

	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
)

var (
	bodyTypes = []string{model.BodyNone, model.BodyJSON, model.BodyXML, model.BodyText, model.BodyFormURLEncoded, model.BodyMultipart, model.BodyBinary}
	authKeys  = map[string][]string{
		model.AuthNone:   {"type"},
		model.AuthBasic:  {"type", "username", "password"},
		model.AuthBearer: {"type", "token"},
		model.AuthAPIKey: {"type", "name", "value", "in"},
		model.AuthOAuth2ClientCredentials: {"type", "token_url", "client_id", "client_secret", "scope",
			"extra_params", "client_auth", "expiry_margin_s", "retry_on_401"},
		model.AuthChain: {"type", "chain", "source", "apply", "name"},
	}
)

// decoder converts a parsed document into a workspace. Validation errors
// abort decoding through a panic with a *FormatError, which Decode recovers,
// so that the many checks need no error plumbing.
type decoder struct {
	data []byte
	// ids maps every identifier to the path where it was defined (ORG-017).
	ids map[model.ULID]string
	// legacy is set while a document of schema version 1 is read, whose
	// items are groups and requests; its groups are dissolved (ORG-016).
	legacy bool
}

// fields gives checked access to the members of an object node.
type fields struct {
	decode *decoder
	node   *node
	path   string
}

// Decode reads a workspace file. If data does not conform to SPECS Appendix A,
// it returns a *FormatError locating the first error (WS-021).
func Decode(data []byte) (workspace *model.Workspace, err error) {
	return decodeDocument(data, false)
}

// decodeDocument reads a workspace file of the current schema version, whose
// content is that of schema version 1 if legacy holds.
func decodeDocument(data []byte, legacy bool) (workspace *model.Workspace, err error) {
	root, err := parseDocument(data)
	if err != nil {
		return nil, err
	}
	decode := &decoder{data: data, ids: map[model.ULID]string{}, legacy: legacy}
	defer func() {
		if recovered := recover(); recovered != nil {
			formatError, ok := recovered.(*FormatError)
			if !ok {
				// not testable: decoding panics only with *FormatError; any
				// other panic is a defect and is passed on.
				panic(recovered)
			}
			workspace, err = nil, formatError
		}
	}()
	return decode.workspace(root), nil
}

func (decode *decoder) fail(at *node, path, cause string, arguments ...any) {
	offset := 0
	if at != nil {
		offset = at.offset
	}
	panic(newFormatError(decode.data, offset, path, fmt.Sprintf(cause, arguments...)))
}

// object checks that at is an object whose members are all in allowed.
func (decode *decoder) object(at *node, path string, allowed ...string) fields {
	if at.kind != kindObject {
		decode.fail(at, path, "expected an object")
	}
	for _, entry := range at.members {
		if !contains(allowed, entry.key) {
			panic(newFormatError(decode.data, entry.offset, path, fmt.Sprintf("unknown member %q", entry.key)))
		}
	}
	return fields{decode: decode, node: at, path: path}
}

func (object fields) get(key string) *node {
	for _, entry := range object.node.members {
		if entry.key == key {
			return entry.value
		}
	}
	return nil
}

func (object fields) has(key string) bool {
	return object.get(key) != nil
}

func (object fields) required(key string) *node {
	value := object.get(key)
	if value == nil {
		object.decode.fail(object.node, object.path, "missing member %q", key)
	}
	return value
}

func (object fields) child(key string) string {
	return object.path + "." + key
}

func (object fields) string(key string) string {
	return object.decode.string(object.required(key), object.child(key))
}

// template reads a template in storage form (TPL-013).
func (object fields) template(key string) string {
	return object.decode.template(object.required(key), object.child(key))
}

func (object fields) optionalTemplate(key string) string {
	if value := object.get(key); value != nil {
		return object.decode.template(value, object.child(key))
	}
	return ""
}

func (object fields) optionalString(key string) string {
	if value := object.get(key); value != nil {
		return object.decode.string(value, object.child(key))
	}
	return ""
}

func (object fields) optionalBool(key string, fallback bool) bool {
	value := object.get(key)
	if value == nil {
		return fallback
	}
	if value.kind != kindBoolean {
		object.decode.fail(value, object.child(key), "expected true or false")
	}
	return value.text == "true"
}

func (object fields) integer(key string) int {
	return object.decode.integer(object.required(key), object.child(key))
}

func (object fields) optionalInteger(key string, fallback int) int {
	if value := object.get(key); value != nil {
		return object.decode.integer(value, object.child(key))
	}
	return fallback
}

func (object fields) array(key string) []*node {
	return object.decode.array(object.required(key), object.child(key))
}

func (object fields) optionalArray(key string) []*node {
	if value := object.get(key); value != nil {
		return object.decode.array(value, object.child(key))
	}
	return nil
}

func (object fields) oneOf(key string, allowed []string) string {
	value := object.string(key)
	if !contains(allowed, value) {
		object.decode.fail(object.required(key), object.child(key), "%q is not one of %s", value, strings.Join(allowed, ", "))
	}
	return value
}

// identifier reads the member "id" and records it as defined.
func (object fields) identifier() model.ULID {
	value := object.required("id")
	path := object.child("id")
	id, err := model.ParseULID(object.decode.string(value, path))
	if err != nil {
		object.decode.fail(value, path, "%v", err)
	}
	if first, ok := object.decode.ids[id]; ok {
		object.decode.fail(value, path, "identifier %s is already used at %s", id, first)
	}
	object.decode.ids[id] = path
	return id
}

// ulid reads the member key holding the identifier of another element.
func (object fields) ulid(key string) model.ULID {
	value := object.required(key)
	id, err := model.ParseULID(object.decode.string(value, object.child(key)))
	if err != nil {
		object.decode.fail(value, object.child(key), "%v", err)
	}
	return id
}

func (object fields) reference(key string) model.Reference {
	value := object.required(key)
	text := object.decode.string(value, object.child(key))
	separator := strings.LastIndexByte(text, '@')
	if separator < 0 {
		object.decode.fail(value, object.child(key), "reference %q is not in the form name@identifier", text)
	}
	id, err := model.ParseULID(text[separator+1:])
	if err != nil {
		object.decode.fail(value, object.child(key), "reference %q: %v", text, err)
	}
	return model.Reference{Name: text[:separator], ID: id}
}

func (decode *decoder) string(at *node, path string) string {
	if at.kind != kindString {
		decode.fail(at, path, "expected a string")
	}
	return at.text
}

// template checks that at is a template whose references are all in storage
// form (TPL-013, SPECS Appendix B.4 rule 4).
func (decode *decoder) template(at *node, path string) string {
	text := decode.string(at, path)
	if _, err := template.Parse(text, template.Storage); err != nil {
		decode.fail(at, path, "invalid template: %v", err)
	}
	return text
}

func (decode *decoder) integer(at *node, path string) int {
	if at.kind != kindNumber {
		decode.fail(at, path, "expected an integer")
	}
	value, err := strconv.Atoi(at.text)
	if err != nil {
		decode.fail(at, path, "expected an integer, found %s", at.text)
	}
	return value
}

func (decode *decoder) array(at *node, path string) []*node {
	if at.kind != kindArray {
		decode.fail(at, path, "expected an array")
	}
	return at.items
}

func (decode *decoder) workspace(at *node) *model.Workspace {
	// The version is checked first, because a document of another version may
	// contain members this version does not know (WS-020).
	if at.kind != kindObject {
		decode.fail(at, "$", "expected an object")
	}
	versioned := fields{decode: decode, node: at, path: "$"}
	if version := versioned.integer("schema_version"); version != model.SchemaVersion {
		formatError := newFormatError(decode.data, versioned.required("schema_version").offset, "$.schema_version",
			fmt.Sprintf("schema version %d is not supported, this client reads version %d", version, model.SchemaVersion))
		formatError.kind = ErrUnsupportedVersion
		panic(formatError)
	}
	object := decode.object(at, "$", "schema_version", "id", "name", "apis")
	workspace := &model.Workspace{ID: object.identifier(), Name: object.string("name")}
	names := map[string]bool{}
	for idx, item := range object.array("apis") {
		path := fmt.Sprintf("$.apis[%d]", idx)
		api := decode.api(item, path)
		if names[api.Name] {
			decode.fail(item, path, "API name %q is used more than once", api.Name)
		}
		names[api.Name] = true
		workspace.APIs = append(workspace.APIs, api)
	}
	return workspace
}

func (decode *decoder) api(at *node, path string) *model.API {
	object := decode.object(at, path, "id", "name", "settings", "auth", "headers", "variables", "secrets",
		"base_environment", "environments", "items")
	api := &model.API{ID: object.identifier(), Name: object.string("name")}
	values := model.APIValues{Settings: model.DefaultSettings()}
	if settings := object.get("settings"); settings != nil {
		values.Settings = decode.settings(settings, object.child("settings"))
	}
	if auth := object.get("auth"); auth != nil {
		values.Auth = decode.auth(auth, object.child("auth"))
	}
	values.Headers = decode.headers(object.optionalArray("headers"), object.child("headers"))
	api.Values = model.NewTracked(values)
	api.Variables = decode.declarations(object.array("variables"), object.child("variables"))
	api.Secrets = decode.declarations(object.array("secrets"), object.child("secrets"))
	api.BaseEnvironment = decode.environment(object.required("base_environment"), object.child("base_environment"), true)
	environmentNames := map[string]bool{}
	for idx, item := range object.array("environments") {
		environment := decode.environment(item, fmt.Sprintf("%s.environments[%d]", path, idx), false)
		if environmentNames[environment.Name] {
			decode.fail(item, fmt.Sprintf("%s.environments[%d]", path, idx), "environment name %q is used more than once", environment.Name)
		}
		environmentNames[environment.Name] = true
		api.Environments = append(api.Environments, environment)
	}
	requestNames := map[string]bool{}
	if decode.legacy {
		api.Items = decode.legacyItems(object.array("items"), object.child("items"), requestNames)
		api.DissolveGroups()
		return api
	}
	chainNames := map[string]bool{}
	requests := map[model.ULID]bool{}
	type decodedChain struct {
		chain *model.Chain
		node  *node
		path  string
	}
	var chains []decodedChain
	for idx, item := range object.array("items") {
		itemPath := fmt.Sprintf("%s[%d]", object.child("items"), idx)
		kindObject := decode.object(item, itemPath, "kind", "id", "name", "method", "url", "query", "headers",
			"suppress_headers", "auth", "body", "timeout_ms", "auto_execute", "warn_before_execute", "extractions", "requests", "actions")
		if kindObject.oneOf("kind", []string{model.KindChain, model.KindRequest}) == model.KindRequest {
			request := decode.namedRequest(item, itemPath, requestNames)
			requests[request.ID] = true
			api.Items = append(api.Items, request)
			continue
		}
		chain := decode.chain(item, itemPath)
		if chainNames[chain.Name] {
			decode.fail(item, itemPath, "chain name %q is used more than once in the API", chain.Name)
		}
		chainNames[chain.Name] = true
		chains = append(chains, decodedChain{chain: chain, node: item, path: itemPath})
		api.Items = append(api.Items, chain)
	}
	// A chain refers to requests of its API, each at most once (ORG-018).
	for _, decoded := range chains {
		referred := map[model.ULID]bool{}
		for _, id := range decoded.chain.Requests {
			if !requests[id] || referred[id] {
				decode.fail(decoded.node, decoded.path+".requests", "request %s is no request of the API or is referred to more than once", id)
			}
			referred[id] = true
		}
	}
	return api
}

func (decode *decoder) settings(at *node, path string) model.Settings {
	object := decode.object(at, path, "timeout_ms", "follow_redirects", "max_redirects", "cookies", "proxy")
	defaults := model.DefaultSettings()
	return model.Settings{
		TimeoutMS:       object.optionalInteger("timeout_ms", defaults.TimeoutMS),
		FollowRedirects: object.optionalBool("follow_redirects", defaults.FollowRedirects),
		MaxRedirects:    object.optionalInteger("max_redirects", defaults.MaxRedirects),
		Cookies:         object.optionalBool("cookies", defaults.Cookies),
		Proxy:           object.optionalString("proxy"),
	}
}

func (decode *decoder) declarations(items []*node, path string) []*model.Declaration {
	var declarations []*model.Declaration
	names := map[string]bool{}
	for idx, item := range items {
		itemPath := fmt.Sprintf("%s[%d]", path, idx)
		object := decode.object(item, itemPath, "id", "name")
		declaration := &model.Declaration{ID: object.identifier(), Name: object.string("name")}
		if names[declaration.Name] {
			decode.fail(item, itemPath, "name %q is declared more than once", declaration.Name)
		}
		names[declaration.Name] = true
		declarations = append(declarations, declaration)
	}
	return declarations
}

func (decode *decoder) environment(at *node, path string, base bool) *model.Environment {
	allowed := []string{"id", "name", "protected", "base_url", "values", "headers", "tls"}
	if base {
		allowed = []string{"id", "name", "base_url", "values", "headers", "tls"}
	}
	object := decode.object(at, path, allowed...)
	environment := &model.Environment{ID: object.identifier()}
	if base {
		// The name of the base environment is optional (ENV-013).
		environment.Name = object.optionalString("name")
	} else {
		environment.Name = object.string("name")
	}
	values := model.EnvironmentValues{
		Protected: object.optionalBool("protected", false),
		BaseURL:   object.optionalTemplate("base_url"),
	}
	for idx, item := range object.array("values") {
		valuePath := fmt.Sprintf("%s.values[%d]", path, idx)
		entry := decode.object(item, valuePath, "variable", "value")
		values.Values = append(values.Values, model.Value{Variable: entry.reference("variable"), Value: entry.string("value")})
	}
	values.Headers = decode.headers(object.optionalArray("headers"), object.child("headers"))
	if tls := object.get("tls"); tls != nil {
		values.TLS = decode.tls(tls, object.child("tls"))
	}
	environment.Values = model.NewTracked(values)
	return environment
}

func (decode *decoder) tls(at *node, path string) *model.TLS {
	object := decode.object(at, path, "verify", "ca_files", "client_cert")
	result := &model.TLS{Verify: object.optionalBool("verify", true)}
	for idx, item := range object.optionalArray("ca_files") {
		result.CAFiles = append(result.CAFiles, decode.string(item, fmt.Sprintf("%s.ca_files[%d]", path, idx)))
	}
	if certificate := object.get("client_cert"); certificate != nil {
		certificateObject := decode.object(certificate, object.child("client_cert"), "cert_file", "key_file", "key_password_secret")
		result.ClientCert = &model.ClientCertificate{
			CertFile: certificateObject.string("cert_file"),
			KeyFile:  certificateObject.string("key_file"),
		}
		if certificateObject.has("key_password_secret") {
			secret := certificateObject.reference("key_password_secret")
			result.ClientCert.KeyPasswordSecret = &secret
		}
	}
	return result
}

// legacyItems reads the groups and requests of schema version 1, in which
// groups contain groups and requests (SPECS Appendix A.10). The groups are
// read as groups, which the caller dissolves.
func (decode *decoder) legacyItems(items []*node, path string, requestNames map[string]bool) []model.Item {
	var result []model.Item
	for idx, item := range items {
		itemPath := fmt.Sprintf("%s[%d]", path, idx)
		kindObject := decode.object(item, itemPath, "kind", "id", "name", "method", "url", "query", "headers",
			"suppress_headers", "auth", "body", "timeout_ms", "auto_execute", "extractions", "items")
		if kindObject.oneOf("kind", []string{"group", model.KindRequest}) == model.KindRequest {
			result = append(result, decode.namedRequest(item, itemPath, requestNames))
			continue
		}
		object := decode.object(item, itemPath, "kind", "id", "name", "auth", "headers", "suppress_headers", "items")
		values := model.GroupValues{
			Headers:         decode.headers(object.optionalArray("headers"), object.child("headers")),
			SuppressHeaders: decode.strings(object.optionalArray("suppress_headers"), object.child("suppress_headers")),
		}
		if auth := object.get("auth"); auth != nil {
			values.Auth = decode.auth(auth, object.child("auth"))
		}
		group := &model.Group{ID: object.identifier(), Name: object.string("name"), Values: model.NewTracked(values)}
		group.Items = decode.legacyItems(object.array("items"), object.child("items"), requestNames)
		result = append(result, group)
	}
	return result
}

// chain reads a chain: the identifiers of the requests it refers to and its
// actions (SPECS Appendix A.6). The caller checks the requests.
func (decode *decoder) chain(at *node, path string) *model.Chain {
	object := decode.object(at, path, "kind", "id", "name", "requests", "actions")
	chain := &model.Chain{ID: object.identifier(), Name: object.string("name")}
	for idx, item := range object.array("requests") {
		itemPath := fmt.Sprintf("%s[%d]", object.child("requests"), idx)
		id, err := model.ParseULID(decode.string(item, itemPath))
		if err != nil {
			decode.fail(item, itemPath, "%v", err)
		}
		chain.Requests = append(chain.Requests, id)
	}
	values := model.ChainValues{}
	for idx, item := range object.optionalArray("actions") {
		values.Actions = append(values.Actions, decode.action(item, fmt.Sprintf("%s[%d]", object.child("actions"), idx)))
	}
	chain.Values = model.NewTracked(values)
	return chain
}

// action reads an action of a chain (CHN-016). Whether its source precedes
// its target is checked when the chain is shown and run (CHN-018).
func (decode *decoder) action(at *node, path string) model.Action {
	object := decode.object(at, path, "id", "from", "to", "source", "source_expression", "target", "target_expression", "template")
	action := model.Action{
		ID:               object.identifier(),
		From:             object.ulid("from"),
		To:               object.ulid("to"),
		Source:           object.oneOf("source", []string{model.SourceBody, model.SourceHeader, model.SourceStatus}),
		SourceExpression: object.optionalString("source_expression"),
		Target:           object.oneOf("target", []string{model.TargetBody, model.TargetQuery, model.TargetHeader}),
		TargetExpression: object.string("target_expression"),
		Template:         object.optionalString("template"),
	}
	if action.Source != model.SourceStatus && action.SourceExpression == "" {
		decode.fail(at, object.child("source_expression"), "the source expression is missing")
	}
	return action
}

// namedRequest reads a request and checks that its name is unique in the API
// (ORG-006).
func (decode *decoder) namedRequest(at *node, path string, requestNames map[string]bool) *model.Request {
	request := decode.request(at, path)
	if requestNames[request.Name] {
		decode.fail(at, path, "request name %q is used more than once in the API", request.Name)
	}
	requestNames[request.Name] = true
	return request
}

func (decode *decoder) request(at *node, path string) *model.Request {
	keys := []string{"kind", "id", "name", "method", "url", "query", "headers",
		"suppress_headers", "auth", "body", "timeout_ms", "auto_execute", "extractions"}
	if !decode.legacy {
		keys = append(keys, "warn_before_execute")
	}
	object := decode.object(at, path, keys...)
	request := &model.Request{ID: object.identifier(), Name: object.string("name")}
	values := model.RequestValues{
		Method:            object.string("method"),
		URL:               object.template("url"),
		Query:             decode.headers(object.optionalArray("query"), object.child("query")),
		Headers:           decode.headers(object.optionalArray("headers"), object.child("headers")),
		SuppressHeaders:   decode.strings(object.optionalArray("suppress_headers"), object.child("suppress_headers")),
		Body:              model.Body{Type: model.BodyNone},
		TimeoutMS:         object.optionalInteger("timeout_ms", 0),
		AutoExecute:       object.optionalBool("auto_execute", false),
		WarnBeforeExecute: object.optionalBool("warn_before_execute", false),
	}
	if values.Method == "" {
		decode.fail(object.required("method"), object.child("method"), "the method is empty")
	}
	if auth := object.get("auth"); auth != nil {
		values.Auth = decode.auth(auth, object.child("auth"))
	}
	if body := object.get("body"); body != nil {
		values.Body = decode.body(body, object.child("body"))
	}
	names := map[string]bool{}
	for idx, item := range object.optionalArray("extractions") {
		extractionPath := fmt.Sprintf("%s.extractions[%d]", path, idx)
		extraction := decode.extraction(item, extractionPath)
		if names[extraction.Name] {
			decode.fail(item, extractionPath, "extraction name %q is used more than once in the request", extraction.Name)
		}
		names[extraction.Name] = true
		values.Extractions = append(values.Extractions, extraction)
	}
	request.Values = model.NewTracked(values)
	return request
}

func (decode *decoder) headers(items []*node, path string) []model.Header {
	var headers []model.Header
	for idx, item := range items {
		object := decode.object(item, fmt.Sprintf("%s[%d]", path, idx), "name", "value", "enabled")
		headers = append(headers, model.Header{
			Name:    object.string("name"),
			Value:   object.template("value"),
			Enabled: object.optionalBool("enabled", true),
		})
	}
	return headers
}

func (decode *decoder) strings(items []*node, path string) []string {
	var result []string
	for idx, item := range items {
		result = append(result, decode.string(item, fmt.Sprintf("%s[%d]", path, idx)))
	}
	return result
}

func (decode *decoder) body(at *node, path string) model.Body {
	object := decode.object(at, path, "type", "lines", "fields", "parts", "path")
	body := model.Body{Type: object.oneOf("type", bodyTypes)}
	allowed := map[string]string{
		model.BodyJSON: "lines", model.BodyXML: "lines", model.BodyText: "lines",
		model.BodyFormURLEncoded: "fields", model.BodyMultipart: "parts", model.BodyBinary: "path",
	}
	for _, key := range []string{"lines", "fields", "parts", "path"} {
		if object.has(key) && allowed[body.Type] != key {
			decode.fail(object.get(key), object.child(key), "member %q is not allowed for body type %q", key, body.Type)
		}
	}
	switch allowed[body.Type] {
	case "lines":
		for idx, item := range object.array("lines") {
			body.Lines = append(body.Lines, decode.template(item, fmt.Sprintf("%s.lines[%d]", path, idx)))
		}
	case "fields":
		body.Fields = decode.headers(object.array("fields"), object.child("fields"))
	case "parts":
		for idx, item := range object.array("parts") {
			body.Parts = append(body.Parts, decode.part(item, fmt.Sprintf("%s.parts[%d]", path, idx)))
		}
	case "path":
		body.Path = object.string("path")
	}
	return body
}

func (decode *decoder) part(at *node, path string) model.Part {
	object := decode.object(at, path, "name", "kind", "value", "path", "content_type", "enabled")
	part := model.Part{
		Name:        object.string("name"),
		Kind:        object.oneOf("kind", []string{model.PartText, model.PartFile}),
		ContentType: object.optionalString("content_type"),
		Enabled:     object.optionalBool("enabled", true),
	}
	if part.Kind == model.PartText {
		if object.has("path") {
			decode.fail(object.get("path"), object.child("path"), "a text part has no path")
		}
		part.Value = object.template("value")
	} else {
		if object.has("value") {
			decode.fail(object.get("value"), object.child("value"), "a file part has no value")
		}
		part.Path = object.string("path")
	}
	return part
}

func (decode *decoder) auth(at *node, path string) *model.Auth {
	if at.kind != kindObject {
		decode.fail(at, path, "expected an object")
	}
	typeObject := fields{decode: decode, node: at, path: path}
	authType := typeObject.oneOf("type", []string{model.AuthNone, model.AuthBasic, model.AuthBearer, model.AuthAPIKey, model.AuthOAuth2ClientCredentials, model.AuthChain})
	object := decode.object(at, path, authKeys[authType]...)
	auth := &model.Auth{Type: authType}
	switch authType {
	case model.AuthBasic:
		auth.Username, auth.Password = object.template("username"), object.template("password")
	case model.AuthBearer:
		auth.Token = object.template("token")
	case model.AuthAPIKey:
		auth.Name, auth.Value = object.template("name"), object.template("value")
		auth.In = object.oneOf("in", []string{"header", "query"})
	case model.AuthOAuth2ClientCredentials:
		auth.TokenURL = object.template("token_url")
		auth.ClientID = object.template("client_id")
		auth.ClientSecret = object.template("client_secret")
		auth.Scope = object.optionalTemplate("scope")
		auth.ExtraParams = decode.headers(object.optionalArray("extra_params"), object.child("extra_params"))
		auth.ClientAuth = object.oneOf("client_auth", []string{"basic", "post"})
		auth.ExpiryMarginS = object.optionalInteger("expiry_margin_s", model.DefaultExpiryMarginS)
		auth.RetryOn401 = object.optionalBool("retry_on_401", false)
	case model.AuthChain:
		auth.Chain = object.ulid("chain")
		auth.Source = model.DefaultChainSource
		if object.has("source") {
			auth.Source = object.string("source")
		}
		auth.Apply = object.oneOf("apply", []string{model.ApplyBearer, model.ApplyHeader, model.ApplyQuery})
		if auth.Apply != model.ApplyBearer {
			auth.Name = object.template("name")
		}
	}
	return auth
}

func (decode *decoder) extraction(at *node, path string) model.Extraction {
	object := decode.object(at, path, "id", "name", "source", "expression", "sensitive", "lifetime", "retry_on_401")
	extraction := model.Extraction{
		ID:         object.identifier(),
		Name:       object.string("name"),
		Source:     object.oneOf("source", []string{model.SourceBody, model.SourceHeader, model.SourceStatus}),
		Sensitive:  object.optionalBool("sensitive", false),
		RetryOn401: object.optionalBool("retry_on_401", false),
	}
	if extraction.Source == model.SourceStatus {
		if object.has("expression") {
			decode.fail(object.get("expression"), object.child("expression"), "a status extraction has no expression")
		}
	} else {
		extraction.Expression = object.string("expression")
	}
	if lifetime := object.get("lifetime"); lifetime != nil {
		lifetimeObject := decode.object(lifetime, object.child("lifetime"), "seconds", "field")
		if lifetimeObject.has("seconds") == lifetimeObject.has("field") {
			decode.fail(lifetime, object.child("lifetime"), "a lifetime has exactly one of \"seconds\" and \"field\"")
		}
		extraction.Lifetime = &model.Lifetime{Field: lifetimeObject.optionalString("field")}
		if lifetimeObject.has("seconds") {
			seconds := lifetimeObject.integer("seconds")
			extraction.Lifetime.Seconds = &seconds
		}
	}
	return extraction
}

func contains(list []string, value string) bool {
	for _, entry := range list {
		if entry == value {
			return true
		}
	}
	return false
}
