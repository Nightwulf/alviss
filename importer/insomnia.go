package importer

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
)

// insomniaVariable matches the Insomnia expressions {{ _.name }} and
// {{ name }}, including nested names such as {{ _.auth.user }}.
var insomniaVariable = regexp.MustCompile(`^(?:_\.)?([A-Za-z_$][\w$-]*(?:\.[A-Za-z_$][\w$-]*)*)$`)

// insomniaExport is an Insomnia v4 JSON export.
type insomniaExport struct {
	Type      string             `json:"_type"`
	Format    int                `json:"__export_format"`
	Resources []insomniaResource `json:"resources"`
}

// insomniaResource is one resource of an export; which fields are set
// depends on its type.
type insomniaResource struct {
	ID          string          `json:"_id"`
	ParentID    string          `json:"parentId"`
	Type        string          `json:"_type"`
	Name        string          `json:"name"`
	SortKey     float64         `json:"metaSortKey"`
	Data        json.RawMessage `json:"data"`
	Environment json.RawMessage `json:"environment"`
	// Requests.
	Method         string         `json:"method"`
	URL            string         `json:"url"`
	Parameters     []insomniaPair `json:"parameters"`
	Headers        []insomniaPair `json:"headers"`
	Body           insomniaBody   `json:"body"`
	Authentication insomniaAuth   `json:"authentication"`
	PreRequest     string         `json:"preRequestScript"`
	AfterResponse  string         `json:"afterResponseScript"`
	// Cookie jars.
	Cookies []json.RawMessage `json:"cookies"`
}

type insomniaPair struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
	Type     string `json:"type"`
	FileName string `json:"fileName"`
}

type insomniaBody struct {
	MimeType string         `json:"mimeType"`
	Text     string         `json:"text"`
	Params   []insomniaPair `json:"params"`
	FileName string         `json:"fileName"`
}

type insomniaAuth struct {
	Type              string `json:"type"`
	Disabled          bool   `json:"disabled"`
	Username          string `json:"username"`
	Password          string `json:"password"`
	Token             string `json:"token"`
	Prefix            string `json:"prefix"`
	Key               string `json:"key"`
	Value             string `json:"value"`
	AddTo             string `json:"addTo"`
	GrantType         string `json:"grantType"`
	AccessTokenURL    string `json:"accessTokenUrl"`
	ClientID          string `json:"clientId"`
	ClientSecret      string `json:"clientSecret"`
	Scope             string `json:"scope"`
	CredentialsInBody bool   `json:"credentialsInBody"`
}

// insomniaSettings are the request settings with their default values;
// other values cannot be converted.
var insomniaSettings = map[string]any{
	"settingFollowRedirects":          "global",
	"settingSendCookies":              true,
	"settingStoreCookies":             true,
	"settingEncodeUrl":                true,
	"settingRebuildPath":              true,
	"settingDisableRenderRequestBody": false,
}

// insomniaImport converts one export.
type insomniaImport struct {
	build    *builder
	children map[string][]insomniaResource
	raw      map[string]map[string]any
}

// insomniaAPI is an API built from a top-level folder or from the requests
// outside any folder (XCH-030).
type insomniaAPI struct {
	*apiBuilder
	// variables holds the variable values of every environment as in the
	// export, after the folder variables were applied.
	variables map[*model.Environment]map[string]insomniaValue
	// requests are the converted requests with their URLs as in the export;
	// the URLs are converted once the base URL is known.
	requests []insomniaRequest
}

type insomniaRequest struct {
	request *model.Request
	name    string
	url     string
}

// insomniaValue is a variable value with the element it comes from.
type insomniaValue struct {
	value   string
	element string
}

// insomniaLeadingVariable matches an expression at the beginning of a URL.
var insomniaLeadingVariable = regexp.MustCompile(`^\{\{(.*?)\}\}`)

// insomniaOrigin matches a URL beginning with a literal scheme, host and
// port.
var insomniaOrigin = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*)://([^/?#{}\s]+)(.*)$`)

// defaultPorts are the ports of URLs without port.
var defaultPorts = map[string]string{"http": "80", "https": "443"}

// Insomnia converts an Insomnia v4 JSON export, as written by Insomnia
// 2023.5.8 (XCH-030): every top-level folder of a workspace becomes an API
// that contains the requests of all its deeper folders directly, with the
// settings of those folders transferred, and the requests outside any folder become
// an additional API named after the workspace. Every API receives the base
// environment and the sub environments of the workspace (XCH-022) and a
// base URL where its URLs allow one (XCH-023 to XCH-025). Template
// expressions are converted where an equivalent exists (XCH-008). The name
// of the first workspace is proposed for a new workspace (XCH-026).
func Insomnia(data []byte, secrets Secrets) (*Result, error) {
	var export insomniaExport
	if err := json.Unmarshal(data, &export); err != nil || export.Type != "export" || export.Format != 4 {
		return nil, errors.New(i18n.Tr("The file is not an Insomnia v4 JSON export."))
	}
	var raw struct {
		Resources []map[string]any `json:"resources"`
	}
	json.Unmarshal(data, &raw)
	build, err := newBuilder(secrets)
	if err != nil {
		// not testable: see newBuilder.
		return nil, err
	}
	conversion := &insomniaImport{build: build, children: map[string][]insomniaResource{}, raw: map[string]map[string]any{}}
	known := map[string]bool{"": true}
	for idx, resource := range export.Resources {
		conversion.children[resource.ParentID] = append(conversion.children[resource.ParentID], resource)
		conversion.raw[resource.ID] = raw.Resources[idx]
		known[resource.ID] = true
	}
	for _, list := range conversion.children {
		sort.SliceStable(list, func(left, right int) bool { return list[left].SortKey < list[right].SortKey })
	}
	var apis []*apiBuilder
	workspaces := 0
	for _, resource := range export.Resources {
		switch {
		case resource.Type == "workspace" && resource.ParentID == "":
			if workspaces == 0 {
				build.result.Name = resource.Name
			}
			workspaces++
			apis = append(apis, conversion.workspace(resource)...)
		case !known[resource.ParentID]:
			build.problem(resource.Name, "The element belongs to nothing in the export.")
		}
	}
	if workspaces == 0 {
		return nil, errors.New(i18n.Tr("The export contains no workspace."))
	}
	if len(apis) == 0 {
		return nil, errors.New(i18n.Tr("The export contains neither folders nor requests."))
	}
	return build.finish(apis)
}

// workspace converts the top-level folders of workspace into APIs, followed
// by an API for the requests outside any folder, if there are any.
func (conversion *insomniaImport) workspace(workspace insomniaResource) []*apiBuilder {
	var environments, requests []insomniaResource
	var apis []*apiBuilder
	for _, child := range conversion.children[workspace.ID] {
		switch child.Type {
		case "environment":
			environments = append(environments, child)
		case "request":
			requests = append(requests, child)
		}
	}
	for _, child := range conversion.children[workspace.ID] {
		switch child.Type {
		case "environment", "request":
		case "request_group":
			api := conversion.api(child.Name, environments, conversion.variables(child.Name, child.Environment))
			api.api.Values.Update(func(values *model.APIValues) {
				if auth := conversion.auth(api, child); auth != nil && auth.Type != model.AuthNone {
					values.Auth = auth
				}
			})
			for _, item := range conversion.children[child.ID] {
				conversion.item(api, &api.api.Items, item)
			}
			apis = append(apis, conversion.baseURL(api))
		default:
			var ignored []model.Item
			conversion.item(nil, &ignored, child)
		}
	}
	if len(requests) > 0 {
		api := conversion.api(workspace.Name, environments, nil)
		for _, request := range requests {
			conversion.item(api, &api.api.Items, request)
		}
		apis = append(apis, conversion.baseURL(api))
	}
	return apis
}

// api adds an API named name with copies of the environments of the
// workspace, its base environment named like the Insomnia base environment. The folder variables go into its base environment and replace
// the variables of the same name of all environments (XCH-022).
func (conversion *insomniaImport) api(name string, environments []insomniaResource, folder map[string]insomniaValue) *insomniaAPI {
	api := &insomniaAPI{apiBuilder: conversion.build.addAPI(name), variables: map[*model.Environment]map[string]insomniaValue{}}
	base := map[string]insomniaValue{}
	for _, environment := range environments {
		// The base environment takes the name of the Insomnia base
		// environment (XCH-029).
		if strings.TrimSpace(environment.Name) != "" {
			api.api.BaseEnvironment.Name = environment.Name
		}
		for name, value := range conversion.variables(environment.Name, environment.Data) {
			base[name] = value
		}
	}
	for name, value := range folder {
		base[name] = value
	}
	conversion.values(api, api.api.BaseEnvironment, base)
	for _, environment := range environments {
		for _, sub := range conversion.children[environment.ID] {
			values := conversion.variables(sub.Name, sub.Data)
			for name := range folder {
				delete(values, name)
			}
			conversion.values(api, api.environment(sub.Name), values)
		}
	}
	return api
}

// variables returns the variables of the data of an Insomnia environment,
// nested objects as variables with dotted names. Data that is no object
// holds no variables.
func (conversion *insomniaImport) variables(element string, source json.RawMessage) map[string]insomniaValue {
	var data map[string]any
	json.Unmarshal(source, &data)
	flat := map[string]string{}
	for _, name := range flatten("", data, flat) {
		conversion.build.problem(element+": "+name, "The variable is defined more than once; the last value is used.")
	}
	variables := map[string]insomniaValue{}
	for name, value := range flat {
		variables[name] = insomniaValue{value: value, element: element + ": " + name}
	}
	return variables
}

// values sets the variables in environment.
func (conversion *insomniaImport) values(api *insomniaAPI, environment *model.Environment, variables map[string]insomniaValue) {
	api.variables[environment] = map[string]insomniaValue{}
	for _, name := range sortedKeys(variables) {
		variable := variables[name]
		if strings.Contains(variable.value, "{{") || strings.Contains(variable.value, "{%") {
			conversion.build.problem(variable.element, "Template expressions in variable values are kept as text.")
		}
		api.setValue(environment, variable.element, name, variable.value)
		if strings.TrimSpace(name) != "" {
			api.variables[environment][name] = variable
		}
	}
}

// baseURL sets the base URLs of api and the URLs of its requests: the value
// of a variable all URLs begin with (XCH-023), else the scheme, host and port
// all URLs share (XCH-024), else none, keeping the complete URLs (XCH-025).
func (conversion *insomniaImport) baseURL(api *insomniaAPI) *apiBuilder {
	if len(api.requests) == 0 {
		return api.apiBuilder
	}
	if name, paths, ok := api.commonVariable(); ok {
		for _, environment := range api.api.AllEnvironments() {
			variable, ok := api.variables[environment][name]
			if !ok {
				continue
			}
			baseURL := conversion.text(api, variable.element)(variable.value)
			if api.secret[name] {
				if environment != api.api.BaseEnvironment {
					continue
				}
				// The value is in the secret store; the reference resolves
				// it in every environment.
				baseURL = api.reference(name)
			}
			setBaseURL(environment, baseURL)
		}
		api.setURLs(conversion, paths)
		return api.apiBuilder
	}
	if origin, paths, ok := api.commonOrigin(); ok {
		setBaseURL(api.api.BaseEnvironment, origin)
		api.setURLs(conversion, paths)
		return api.apiBuilder
	}
	conversion.build.problem(api.api.Name, "The API has no base URL; its requests keep their complete URLs.")
	paths := make([]string, len(api.requests))
	for idx, request := range api.requests {
		paths[idx] = request.url
	}
	api.setURLs(conversion, paths)
	return api.apiBuilder
}

// commonVariable returns the variable all URLs begin with and the remainders
// of the URLs, if the variable has a value in an environment.
func (api *insomniaAPI) commonVariable() (string, []string, bool) {
	var common string
	paths := make([]string, len(api.requests))
	for idx, request := range api.requests {
		trimmed := strings.TrimSpace(request.url)
		match := insomniaLeadingVariable.FindStringSubmatch(trimmed)
		if match == nil {
			return "", nil, false
		}
		name, ok := insomniaName(strings.TrimSpace(match[1]))
		if !ok || (idx > 0 && name != common) {
			return "", nil, false
		}
		common, paths[idx] = name, trimmed[len(match[0]):]
	}
	for _, values := range api.variables {
		if _, ok := values[common]; ok {
			return common, paths, true
		}
	}
	return "", nil, false
}

// commonOrigin returns the literal scheme, host and port all URLs begin with,
// as written in the first URL, and the remainders of the URLs.
func (api *insomniaAPI) commonOrigin() (string, []string, bool) {
	var origin, key string
	paths := make([]string, len(api.requests))
	for idx, request := range api.requests {
		match := insomniaOrigin.FindStringSubmatch(strings.TrimSpace(request.url))
		if match == nil || (match[3] != "" && !strings.ContainsAny(match[3][:1], "/?#")) {
			return "", nil, false
		}
		address, err := url.Parse(match[1] + "://" + match[2])
		if err != nil {
			return "", nil, false
		}
		scheme := strings.ToLower(address.Scheme)
		port := address.Port()
		if port == "" {
			port = defaultPorts[scheme]
		}
		current := scheme + "://" + address.User.String() + "@" + strings.ToLower(address.Hostname()) + ":" + port
		if idx == 0 {
			origin, key = match[1]+"://"+match[2], current
		} else if current != key {
			return "", nil, false
		}
		paths[idx] = match[3]
	}
	return origin, paths, true
}

// setURLs converts the URLs of the requests, given as paths in their order.
// The query of each path becomes query entries before those of the
// Insomnia parameter list (XCH-028).
func (api *insomniaAPI) setURLs(conversion *insomniaImport, paths []string) {
	for idx, request := range api.requests {
		values := request.request.Values.Working()
		path, query := conversion.splitQuery(api, request.name, paths[idx])
		values.URL = conversion.text(api, request.name)(path)
		values.Query = append(query, values.Query...)
		request.request.Values.SetWorking(values)
	}
}

// insomniaExpression matches a template expression or template tag of
// Insomnia.
var insomniaExpression = regexp.MustCompile(`\{\{.*?\}\}|\{%.*?%\}`)

// splitQuery removes the query from address and returns it as enabled
// query entries, with percent-encoding decoded and template expressions
// converted (XCH-028). Characters inside template expressions never start,
// end or divide the query.
func (conversion *insomniaImport) splitQuery(api *insomniaAPI, element, address string) (string, []model.Header) {
	start := indexOutside(address, '?')
	end := indexOutside(address, '#')
	if start < 0 || (end >= 0 && end < start) {
		return address, nil
	}
	if end < 0 {
		end = len(address)
	}
	query := address[start+1 : end]
	var entries []model.Header
	for len(query) > 0 {
		piece := query
		if next := indexOutside(query, '&'); next >= 0 {
			piece, query = query[:next], query[next+1:]
		} else {
			query = ""
		}
		if piece == "" {
			continue
		}
		name, value := piece, ""
		if separator := indexOutside(piece, '='); separator >= 0 {
			name, value = piece[:separator], piece[separator+1:]
		}
		if name == "" {
			conversion.build.problem(element, "The query parameter %1 has no name and is not sent.", piece)
		}
		entries = append(entries, model.Header{Name: conversion.queryText(api, element, name), Value: conversion.queryText(api, element, value), Enabled: true})
	}
	return address[:start] + address[end:], entries
}

// queryText decodes the percent-encoding of the text outside template
// expressions of a query name or value and converts the expressions. Text
// that is not correctly encoded is kept and reported.
func (conversion *insomniaImport) queryText(api *insomniaAPI, element, text string) string {
	var converted strings.Builder
	last := 0
	literal := func(part string) {
		decoded, err := url.QueryUnescape(part)
		if err != nil {
			conversion.build.problem(element, "The query text %1 is not correctly percent-encoded and is kept as it is.", part)
			decoded = part
		}
		converted.WriteString(escapeText(decoded))
	}
	for _, span := range insomniaExpression.FindAllStringIndex(text, -1) {
		literal(text[last:span[0]])
		converted.WriteString(conversion.text(api, element)(text[span[0]:span[1]]))
		last = span[1]
	}
	literal(text[last:])
	return converted.String()
}

// indexOutside returns the index of the first occurrence of char
// outside template expressions, or -1.
func indexOutside(text string, char byte) int {
	spans := insomniaExpression.FindAllStringIndex(text, -1)
	for idx := range len(text) {
		inside := false
		for _, span := range spans {
			inside = inside || (idx >= span[0] && idx < span[1])
		}
		if !inside && text[idx] == char {
			return idx
		}
	}
	return -1
}

func setBaseURL(environment *model.Environment, baseURL string) {
	values := environment.Values.Working()
	values.BaseURL = baseURL
	environment.Values.SetWorking(values)
}

// item converts a folder or request into items.
func (conversion *insomniaImport) item(api *insomniaAPI, items *[]model.Item, resource insomniaResource) {
	switch resource.Type {
	case "request_group":
		*items = append(*items, conversion.folder(api, resource))
	case "request":
		*items = append(*items, conversion.request(api, resource))
	case "cookie_jar":
		if len(resource.Cookies) > 0 {
			conversion.build.problem(resource.Name, "Cookies are not imported.")
		}
	default:
		conversion.build.problem(resource.Name, "Elements of the type %1 are not supported.", resource.Type)
	}
}

func (conversion *insomniaImport) folder(api *insomniaAPI, resource insomniaResource) *model.Group {
	group := conversion.build.group(resource.Name)
	if environment := strings.TrimSpace(string(resource.Environment)); environment != "" && environment != "{}" && environment != "null" {
		conversion.build.problem(resource.Name, "Variables of folders below the top level are not supported.")
	}
	group.Values = model.NewTracked(model.GroupValues{Auth: conversion.auth(api, resource)})
	for _, child := range conversion.children[resource.ID] {
		conversion.item(api, &group.Items, child)
	}
	return group
}

func (conversion *insomniaImport) request(api *insomniaAPI, resource insomniaResource) *model.Request {
	request := conversion.build.request(api.uniqueRequestName(resource.Name))
	element := resource.Name
	text := conversion.text(api, element)
	values := model.RequestValues{Method: strings.ToUpper(resource.Method), Body: conversion.body(resource, text), Auth: conversion.auth(api, resource)}
	if values.Method == "" {
		values.Method = "GET"
	}
	api.requests = append(api.requests, insomniaRequest{request: request, name: element, url: resource.URL})
	values.Query = pairs(resource.Parameters, text)
	values.Headers = pairs(resource.Headers, text)
	if resource.PreRequest != "" || resource.AfterResponse != "" {
		conversion.build.problem(element, "Scripts are not supported.")
	}
	raw := conversion.raw[resource.ID]
	for _, setting := range sortedKeys(insomniaSettings) {
		if value, ok := raw[setting]; ok && fmt.Sprint(value) != fmt.Sprint(insomniaSettings[setting]) {
			conversion.build.problem(element, "The setting %1 is not supported.", setting)
		}
	}
	request.Values = model.NewTracked(values)
	return request
}

func (conversion *insomniaImport) body(resource insomniaResource, text func(string) string) model.Body {
	body := resource.Body
	mimeType := strings.ToLower(strings.TrimSpace(strings.Split(body.MimeType, ";")[0]))
	switch {
	case mimeType == "application/x-www-form-urlencoded":
		return model.Body{Type: model.BodyFormURLEncoded, Fields: pairs(body.Params, text)}
	case mimeType == "multipart/form-data":
		var parts []model.Part
		for _, param := range body.Params {
			part := model.Part{Name: param.Name, Kind: model.PartText, Enabled: !param.Disabled}
			if param.Type == "file" {
				part.Kind, part.Path = model.PartFile, param.FileName
			} else {
				part.Value = text(param.Value)
			}
			parts = append(parts, part)
		}
		return model.Body{Type: model.BodyMultipart, Parts: parts}
	case body.FileName != "":
		return model.Body{Type: model.BodyBinary, Path: body.FileName}
	case body.Text == "" && mimeType == "":
		return model.Body{Type: model.BodyNone}
	}
	bodyType := model.BodyText
	switch {
	case mimeType == "application/json" || strings.HasSuffix(mimeType, "+json") || mimeType == "application/graphql":
		bodyType = model.BodyJSON
	case mimeType == "application/xml" || mimeType == "text/xml" || strings.HasSuffix(mimeType, "+xml"):
		bodyType = model.BodyXML
	}
	return model.Body{Type: bodyType, Lines: strings.Split(text(body.Text), "\n")}
}

// auth converts the authentication of a request or folder. An unsupported
// authentication is reported and not applied.
func (conversion *insomniaImport) auth(api *insomniaAPI, resource insomniaResource) *model.Auth {
	source := resource.Authentication
	element := resource.Name
	text := conversion.text(api, element)
	switch {
	case source.Type == "" && resource.Type == "request_group":
		return nil
	case source.Type == "" || source.Type == "none" || source.Disabled:
		if resource.Type == "request_group" {
			return &model.Auth{Type: model.AuthNone}
		}
		return nil
	case source.Type == "basic":
		return &model.Auth{Type: model.AuthBasic, Username: text(source.Username), Password: text(source.Password)}
	case source.Type == "bearer":
		if source.Prefix != "" && source.Prefix != "Bearer" {
			conversion.build.problem(element, "The token prefix %1 is not supported; Bearer is used.", source.Prefix)
		}
		return &model.Auth{Type: model.AuthBearer, Token: text(source.Token)}
	case source.Type == "apikey" && (source.AddTo == "header" || source.AddTo == "" || source.AddTo == "queryParams"):
		auth := &model.Auth{Type: model.AuthAPIKey, Name: text(source.Key), Value: text(source.Value), In: "header"}
		if source.AddTo == "queryParams" {
			auth.In = "query"
		}
		return auth
	case source.Type == "oauth2" && source.GrantType == "client_credentials":
		auth := &model.Auth{Type: model.AuthOAuth2ClientCredentials, TokenURL: text(source.AccessTokenURL), ClientID: text(source.ClientID),
			ClientSecret: text(source.ClientSecret), Scope: text(source.Scope), ClientAuth: "basic", ExpiryMarginS: model.DefaultExpiryMarginS}
		if source.CredentialsInBody {
			auth.ClientAuth = "post"
		}
		return auth
	}
	kind := source.Type
	if source.GrantType != "" {
		kind += " (" + source.GrantType + ")"
	} else if source.AddTo != "" {
		kind += " (" + source.AddTo + ")"
	}
	conversion.build.problem(element, "The authentication %1 is not supported.", kind)
	return nil
}

// text returns the conversion of the templates of element. Template tags
// such as {% uuid %} have no equivalent and are reported (XCH-008).
func (conversion *insomniaImport) text(api *insomniaAPI, element string) func(string) string {
	return func(value string) string {
		if strings.Contains(value, "{%") {
			conversion.build.problem(element, "Template tags such as {%% uuid %%} have no equivalent and are kept as text.")
		}
		return api.convertTemplate(value, element, insomniaName)
	}
}

// insomniaName returns the variable an Insomnia expression refers to.
func insomniaName(expression string) (string, bool) {
	match := insomniaVariable.FindStringSubmatch(expression)
	if match == nil {
		return "", false
	}
	return match[1], true
}

// flatten stores the values of data in flat, nested objects with names
// joined by dots, in the order of the sorted keys. Values that are no strings
// are stored as JSON. It returns the names defined more than once; the last
// value is kept.
func flatten(prefix string, data map[string]any, flat map[string]string) []string {
	var duplicates []string
	for _, key := range sortedKeys(data) {
		name := key
		if prefix != "" {
			name = prefix + "." + key
		}
		if nested, ok := data[key].(map[string]any); ok {
			duplicates = append(duplicates, flatten(name, nested, flat)...)
			continue
		}
		if _, ok := flat[name]; ok {
			duplicates = append(duplicates, name)
		}
		if text, ok := data[key].(string); ok {
			flat[name] = text
		} else {
			encoded, _ := json.Marshal(data[key])
			flat[name] = string(encoded)
		}
	}
	return duplicates
}

func sortedKeys[T any](values map[string]T) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func pairs(pairs []insomniaPair, text func(string) string) []model.Header {
	var headers []model.Header
	for _, pair := range pairs {
		headers = append(headers, model.Header{Name: pair.Name, Value: text(pair.Value), Enabled: !pair.Disabled})
	}
	return headers
}
