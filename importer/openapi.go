package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"go.yaml.in/yaml/v3"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
)

// operationMethods are the HTTP methods of the operations of a path item, in
// the order of the OpenAPI specification.
var operationMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// pathParameter matches a path parameter in a path template.
var pathParameter = regexp.MustCompile(`\{([^{}]+)\}`)

// maxReferenceDepth limits the nesting of references, which catches cycles.
const maxReferenceDepth = 32

// object is a YAML or JSON object that keeps the order of its members.
type object struct {
	keys   []string
	values map[string]any
}

// openAPIImport converts one OpenAPI document.
type openAPIImport struct {
	build *builder
	api   *apiBuilder
	root  *object
	// groups maps tags to their groups.
	groups map[string]*model.Group
}

// OpenAPI creates an API with its requests from an OpenAPI 3.0 or 3.1
// document in JSON or YAML (XCH-013 to XCH-019). References are resolved
// within the document only; a reference to another document and a Swagger
// 2.0 document are refused (XCH-020).
func OpenAPI(data []byte, secrets Secrets) (*Result, error) {
	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil || len(document.Content) == 0 {
		return nil, errors.New(i18n.Tr("The file is not an OpenAPI document in JSON or YAML."))
	}
	root, ok := convertNode(document.Content[0]).(*object)
	if !ok {
		return nil, errors.New(i18n.Tr("The file is not an OpenAPI document in JSON or YAML."))
	}
	if _, swagger := root.values["swagger"]; swagger {
		return nil, errors.New(i18n.Tr("Swagger 2.0 documents are not supported. Convert the document to OpenAPI 3."))
	}
	version := text(root.get("openapi"))
	if !strings.HasPrefix(version, "3.0") && !strings.HasPrefix(version, "3.1") {
		return nil, errors.New(i18n.Tr("Only OpenAPI 3.0 and 3.1 documents are supported."))
	}
	if reference := externalReference(root); reference != "" {
		return nil, errors.New(i18n.Tr("The document refers to another document (%1), which is not supported.", reference))
	}
	build, err := newBuilder(secrets)
	if err != nil {
		// not testable: see newBuilder.
		return nil, err
	}
	info := asObject(root.get("info"))
	build.result.Name = text(info.get("title"))
	conversion := &openAPIImport{build: build, api: build.addAPI(build.result.Name), root: root, groups: map[string]*model.Group{}}
	conversion.servers()
	conversion.tags()
	conversion.securityDefault()
	conversion.paths()
	if root.get("webhooks") != nil {
		build.problem("webhooks", "Webhooks are not imported.")
	}
	return build.finish([]*apiBuilder{conversion.api})
}

// servers creates one environment per server with its URL, server variables
// replaced by their default values (XCH-014).
func (conversion *openAPIImport) servers() {
	for idx, entry := range asList(conversion.root.get("servers")) {
		server := asObject(conversion.resolve(entry))
		address := text(server.get("url"))
		variables := asObject(server.get("variables"))
		for _, name := range variables.names() {
			address = strings.ReplaceAll(address, "{"+name+"}", text(asObject(variables.get(name)).get("default")))
		}
		name := text(server.get("description"))
		if name == "" {
			name = fmt.Sprintf("Server %d", idx+1)
		}
		environment := conversion.api.environment(name)
		values := environment.Values.Working()
		values.BaseURL = escapeText(address)
		environment.Values.SetWorking(values)
	}
}

// tags creates the groups of the declared tags in their order; groups of
// tags used but not declared follow in the order of first use (XCH-015).
func (conversion *openAPIImport) tags() {
	for _, entry := range asList(conversion.root.get("tags")) {
		conversion.group(text(asObject(entry).get("name")))
	}
}

func (conversion *openAPIImport) group(tag string) *model.Group {
	if group := conversion.groups[tag]; group != nil {
		return group
	}
	group := conversion.build.group(tag)
	group.Values = model.NewTracked(model.GroupValues{})
	conversion.groups[tag] = group
	conversion.api.api.Items = append(conversion.api.api.Items, group)
	return group
}

// securityDefault applies the security requirement of the document to the
// API (XCH-019).
func (conversion *openAPIImport) securityDefault() {
	if requirements := conversion.root.get("security"); requirements != nil {
		values := conversion.api.api.Values.Working()
		values.Auth = conversion.security(requirements, conversion.api.api.Name, true)
		conversion.api.api.Values.SetWorking(values)
	}
}

// paths creates one request per operation, in the group of its first tag or
// directly in the API (XCH-015).
func (conversion *openAPIImport) paths() {
	paths := asObject(conversion.root.get("paths"))
	for _, path := range paths.names() {
		item := asObject(conversion.resolve(paths.get(path)))
		if item.get("servers") != nil {
			conversion.build.problem(path, "Servers of paths are not imported.")
		}
		shared := asList(item.get("parameters"))
		for _, method := range operationMethods {
			if operation := item.get(method); operation != nil {
				conversion.operation(path, method, asObject(conversion.resolve(operation)), shared)
			}
		}
	}
}

func (conversion *openAPIImport) operation(path, method string, operation *object, shared []any) {
	name := text(operation.get("operationId"))
	if name == "" {
		name = strings.ToUpper(method) + " " + path
	}
	element := name
	request := conversion.build.request(conversion.api.uniqueRequestName(name))
	values := model.RequestValues{Method: strings.ToUpper(method), Body: model.Body{Type: model.BodyNone}}
	values.URL = conversion.pathTemplate(path, conversion.parameters(shared, operation, element, &values))
	if body := operation.get("requestBody"); body != nil {
		conversion.requestBody(asObject(conversion.resolve(body)), element, &values)
	}
	if requirements := operation.get("security"); requirements != nil {
		values.Auth = conversion.security(requirements, element, false)
	}
	for _, unsupported := range []string{"callbacks", "servers"} {
		if operation.get(unsupported) != nil {
			conversion.build.problem(element, "The member %1 of operations is not imported.", unsupported)
		}
	}
	request.Values = model.NewTracked(values)
	tags := asList(operation.get("tags"))
	if len(tags) == 0 {
		conversion.api.api.Items = append(conversion.api.api.Items, request)
		return
	}
	group := conversion.group(text(tags[0]))
	group.Items = append(group.Items, request)
}

// parameters adds the query and header parameters of the path item and the
// operation as disabled entries (XCH-017) and declares a variable for every
// path parameter (XCH-016). It returns the path parameters.
func (conversion *openAPIImport) parameters(shared []any, operation *object, element string, values *model.RequestValues) map[string]bool {
	merged := map[string]*object{}
	var order []string
	for _, entry := range append(append([]any{}, shared...), asList(operation.get("parameters"))...) {
		parameter := asObject(conversion.resolve(entry))
		key := text(parameter.get("in")) + ":" + text(parameter.get("name"))
		if merged[key] == nil {
			order = append(order, key)
		}
		merged[key] = parameter
	}
	pathParameters := map[string]bool{}
	for _, key := range order {
		parameter := merged[key]
		name := text(parameter.get("name"))
		value := conversion.example(parameter)
		switch text(parameter.get("in")) {
		case "path":
			pathParameters[name] = true
			if conversion.api.declared[name] == nil {
				conversion.api.setValue(conversion.api.api.BaseEnvironment, element, name, value)
			}
		case "query":
			values.Query = append(values.Query, model.Header{Name: name, Value: escapeText(value)})
		case "header":
			values.Headers = append(values.Headers, model.Header{Name: name, Value: escapeText(value)})
		default:
			conversion.build.problem(element, "The parameter %1 in the %2 is not supported.", name, text(parameter.get("in")))
		}
	}
	return pathParameters
}

// pathTemplate returns path with its path parameters referring to their
// variables.
func (conversion *openAPIImport) pathTemplate(path string, parameters map[string]bool) string {
	var converted strings.Builder
	last := 0
	for _, match := range pathParameter.FindAllStringSubmatchIndex(path, -1) {
		converted.WriteString(escapeText(path[last:match[0]]))
		name := path[match[2]:match[3]]
		if parameters[name] {
			converted.WriteString(conversion.api.reference(name))
		} else {
			converted.WriteString(escapeText(path[match[0]:match[1]]))
		}
		last = match[1]
	}
	converted.WriteString(escapeText(path[last:]))
	return converted.String()
}

// requestBody uses the example of the first media type as body (XCH-018).
func (conversion *openAPIImport) requestBody(body *object, element string, values *model.RequestValues) {
	content := asObject(body.get("content"))
	if len(content.names()) == 0 {
		return
	}
	mediaType := content.names()[0]
	media := asObject(conversion.resolve(content.get(mediaType)))
	example := media.get("example")
	if example == nil {
		for _, name := range asObject(media.get("examples")).names() {
			example = asObject(conversion.resolve(asObject(media.get("examples")).get(name))).get("value")
			break
		}
	}
	if example == nil {
		example = asObject(conversion.resolve(media.get("schema"))).get("example")
	}
	base := strings.ToLower(strings.TrimSpace(strings.Split(mediaType, ";")[0]))
	switch {
	case base == "application/json" || strings.HasSuffix(base, "+json"):
		values.Body = model.Body{Type: model.BodyJSON}
		if example != nil {
			encoded, _ := json.MarshalIndent(plain(example), "", "  ")
			values.Body.Lines = strings.Split(escapeText(string(encoded)), "\n")
		}
	case base == "application/x-www-form-urlencoded":
		values.Body = model.Body{Type: model.BodyFormURLEncoded}
		fields := asObject(example)
		for _, name := range fields.names() {
			values.Body.Fields = append(values.Body.Fields, model.Header{Name: name, Value: escapeText(text(fields.get(name))), Enabled: true})
		}
	case base == "multipart/form-data":
		values.Body = model.Body{Type: model.BodyMultipart}
		fields := asObject(example)
		for _, name := range fields.names() {
			values.Body.Parts = append(values.Body.Parts, model.Part{Name: name, Kind: model.PartText, Value: escapeText(text(fields.get(name))), Enabled: true})
		}
	case base == "application/octet-stream":
		values.Body = model.Body{Type: model.BodyBinary}
	default:
		bodyType := model.BodyText
		if base == "application/xml" || base == "text/xml" || strings.HasSuffix(base, "+xml") {
			bodyType = model.BodyXML
		}
		values.Body = model.Body{Type: bodyType}
		if example != nil {
			values.Body.Lines = strings.Split(escapeText(text(example)), "\n")
		}
	}
	if base != "application/json" && base != "application/xml" && base != "application/x-www-form-urlencoded" &&
		base != "multipart/form-data" && base != "application/octet-stream" && base != "text/plain" {
		values.Headers = append(values.Headers, model.Header{Name: "Content-Type", Value: escapeText(mediaType), Enabled: true})
	}
	if len(content.names()) > 1 {
		conversion.build.problem(element, "Only the first media type %1 of the request body is used.", mediaType)
	}
}

// security converts the first security scheme of the first requirement
// (XCH-019). An empty list means no authentication.
func (conversion *openAPIImport) security(requirements any, element string, apiLevel bool) *model.Auth {
	list := asList(requirements)
	if len(list) == 0 {
		if apiLevel {
			return nil
		}
		return &model.Auth{Type: model.AuthNone}
	}
	requirement := asObject(list[0])
	if len(list) > 1 || len(requirement.names()) > 1 {
		conversion.build.problem(element, "Only the first security scheme of the security requirements is used.")
	}
	if len(requirement.names()) == 0 {
		// An empty requirement makes the authentication optional.
		return nil
	}
	name := requirement.names()[0]
	schemes := asObject(asObject(conversion.root.get("components")).get("securitySchemes"))
	scheme := asObject(conversion.resolve(schemes.get(name)))
	variable := func(suffix string) string { return conversion.api.reference(name + "_" + suffix) }
	kind, httpScheme, location := text(scheme.get("type")), strings.ToLower(text(scheme.get("scheme"))), text(scheme.get("in"))
	switch {
	case kind == "http" && httpScheme == "bearer":
		return &model.Auth{Type: model.AuthBearer, Token: variable("token")}
	case kind == "http" && httpScheme == "basic":
		return &model.Auth{Type: model.AuthBasic, Username: variable("username"), Password: variable("password")}
	case kind == "apiKey" && (location == "header" || location == "query"):
		return &model.Auth{Type: model.AuthAPIKey, Name: escapeText(text(scheme.get("name"))), Value: variable("key"), In: location}
	case kind == "oauth2" && asObject(scheme.get("flows")).get("clientCredentials") != nil:
		flow := asObject(asObject(scheme.get("flows")).get("clientCredentials"))
		var scopes []string
		for _, scope := range asList(requirement.get(name)) {
			scopes = append(scopes, text(scope))
		}
		return &model.Auth{Type: model.AuthOAuth2ClientCredentials, TokenURL: escapeText(text(flow.get("tokenUrl"))), ClientID: variable("client_id"),
			ClientSecret: variable("client_secret"), Scope: escapeText(strings.Join(scopes, " ")), ClientAuth: "basic", ExpiryMarginS: model.DefaultExpiryMarginS}
	}
	description := kind
	if httpScheme != "" || location != "" {
		description += " (" + httpScheme + location + ")"
	}
	if scheme.get("type") == nil {
		description = name
	}
	conversion.build.problem(element, "The security scheme %1 is not supported.", description)
	return nil
}

// example returns the example or default value of a parameter as text.
func (conversion *openAPIImport) example(parameter *object) string {
	schema := asObject(conversion.resolve(parameter.get("schema")))
	for _, candidate := range []any{parameter.get("example"), schema.get("example"), parameter.get("default"), schema.get("default")} {
		if candidate != nil {
			return text(candidate)
		}
	}
	examples := asObject(parameter.get("examples"))
	for _, name := range examples.names() {
		return text(asObject(conversion.resolve(examples.get(name))).get("value"))
	}
	return ""
}

// resolve follows references within the document; a reference that cannot
// be resolved yields nothing.
func (conversion *openAPIImport) resolve(value any) any {
	for depth := 0; depth < maxReferenceDepth; depth++ {
		current, ok := value.(*object)
		if !ok || current.get("$ref") == nil {
			return value
		}
		value = pointer(conversion.root, text(current.get("$ref")))
	}
	return nil
}

// names returns the keys of the object in their order.
func (current *object) names() []string {
	if current == nil {
		return nil
	}
	return current.keys
}

func (current *object) get(key string) any {
	if current == nil {
		return nil
	}
	return current.values[key]
}

// pointer returns the value at the JSON pointer reference, a fragment such
// as #/components/schemas/Item, or nil.
func pointer(root *object, reference string) any {
	var value any = root
	for _, token := range strings.Split(strings.TrimPrefix(reference, "#/"), "/") {
		token = strings.ReplaceAll(strings.ReplaceAll(token, "~1", "/"), "~0", "~")
		switch typed := value.(type) {
		case *object:
			value = typed.get(token)
		case []any:
			var idx int
			if _, err := fmt.Sscan(token, &idx); err != nil || idx < 0 || idx >= len(typed) {
				return nil
			}
			value = typed[idx]
		default:
			return nil
		}
	}
	return value
}

// externalReference returns the first reference to another document, or an
// empty string.
func externalReference(value any) string {
	switch typed := value.(type) {
	case *object:
		for _, key := range typed.keys {
			if reference, ok := typed.values[key].(string); key == "$ref" && ok && !strings.HasPrefix(reference, "#") {
				return reference
			}
			if found := externalReference(typed.values[key]); found != "" {
				return found
			}
		}
	case []any:
		for _, item := range typed {
			if found := externalReference(item); found != "" {
				return found
			}
		}
	}
	return ""
}

// convertNode converts a YAML node into objects, lists and scalars.
func convertNode(node *yaml.Node) any {
	switch node.Kind {
	case yaml.MappingNode:
		result := &object{values: map[string]any{}}
		for idx := 0; idx+1 < len(node.Content); idx += 2 {
			key := node.Content[idx].Value
			if _, ok := result.values[key]; !ok {
				result.keys = append(result.keys, key)
			}
			result.values[key] = convertNode(node.Content[idx+1])
		}
		return result
	case yaml.SequenceNode:
		result := []any{}
		for _, item := range node.Content {
			result = append(result, convertNode(item))
		}
		return result
	case yaml.AliasNode:
		return convertNode(node.Alias)
	}
	var value any
	node.Decode(&value)
	return value
}

// plain converts objects into maps for encoding as JSON. Keys of JSON
// objects are written sorted.
func plain(value any) any {
	switch typed := value.(type) {
	case *object:
		result := map[string]any{}
		for _, key := range typed.keys {
			result[key] = plain(typed.values[key])
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for idx, item := range typed {
			result[idx] = plain(item)
		}
		return result
	}
	return value
}

func asObject(value any) *object {
	current, _ := value.(*object)
	return current
}

func asList(value any) []any {
	list, _ := value.([]any)
	return list
}

// text returns a scalar as text; other values are encoded as JSON.
func text(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case *object, []any:
		encoded, _ := json.Marshal(plain(typed))
		return string(encoded)
	}
	return fmt.Sprint(value)
}
