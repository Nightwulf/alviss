package importer

import (
	"encoding/json"
	"errors"
	"fmt"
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

// Insomnia converts an Insomnia v4 JSON export, as written by Insomnia
// 2023.5.8 (XCH-010): every workspace becomes an API, folders become groups,
// the base environment becomes the base environment and its sub environments
// become environments. Template expressions are converted where an
// equivalent exists (XCH-008).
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
	for _, resource := range export.Resources {
		switch {
		case resource.Type == "workspace" && resource.ParentID == "":
			apis = append(apis, conversion.workspace(resource))
		case !known[resource.ParentID]:
			build.problem(resource.Name, "The element belongs to nothing in the export.")
		}
	}
	if len(apis) == 0 {
		return nil, errors.New(i18n.Tr("The export contains no workspace."))
	}
	return build.finish(apis)
}

func (conversion *insomniaImport) workspace(workspace insomniaResource) *apiBuilder {
	api := conversion.build.addAPI(workspace.Name)
	children := conversion.children[workspace.ID]
	// Environments come first, so that variables are declared with values
	// before requests refer to them.
	for _, child := range children {
		if child.Type == "environment" {
			conversion.environments(api, child)
		}
	}
	for _, child := range children {
		if child.Type != "environment" {
			conversion.item(api, &api.api.Items, child)
		}
	}
	return api
}

// environments converts the base environment and its sub environments.
func (conversion *insomniaImport) environments(api *apiBuilder, base insomniaResource) {
	conversion.values(api, api.api.BaseEnvironment, base)
	for _, sub := range conversion.children[base.ID] {
		conversion.values(api, api.environment(sub.Name), sub)
	}
}

// values sets the values of the data of an Insomnia environment. Nested
// objects become variables with dotted names.
func (conversion *insomniaImport) values(api *apiBuilder, environment *model.Environment, source insomniaResource) {
	var data map[string]any
	json.Unmarshal(source.Data, &data)
	flat := map[string]string{}
	for _, name := range flatten("", data, flat) {
		conversion.build.problem(source.Name+": "+name, "The variable is defined more than once; the last value is used.")
	}
	for _, name := range sortedKeys(flat) {
		value := flat[name]
		element := source.Name + ": " + name
		if strings.Contains(value, "{{") || strings.Contains(value, "{%") {
			conversion.build.problem(element, "Template expressions in variable values are kept as text.")
		}
		api.setValue(environment, element, name, value)
	}
}

// item converts a folder or request into items.
func (conversion *insomniaImport) item(api *apiBuilder, items *[]model.Item, resource insomniaResource) {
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

func (conversion *insomniaImport) folder(api *apiBuilder, resource insomniaResource) *model.Group {
	group := conversion.build.group(resource.Name)
	if environment := strings.TrimSpace(string(resource.Environment)); environment != "" && environment != "{}" && environment != "null" {
		conversion.build.problem(resource.Name, "Folder environments are not supported.")
	}
	group.Values = model.NewTracked(model.GroupValues{Auth: conversion.auth(api, resource)})
	for _, child := range conversion.children[resource.ID] {
		conversion.item(api, &group.Items, child)
	}
	return group
}

func (conversion *insomniaImport) request(api *apiBuilder, resource insomniaResource) *model.Request {
	request := conversion.build.request(api.uniqueRequestName(resource.Name))
	element := resource.Name
	text := conversion.text(api, element)
	values := model.RequestValues{Method: strings.ToUpper(resource.Method), Body: conversion.body(resource, text), Auth: conversion.auth(api, resource)}
	if values.Method == "" {
		values.Method = "GET"
	}
	values.URL = text(resource.URL)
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
func (conversion *insomniaImport) auth(api *apiBuilder, resource insomniaResource) *model.Auth {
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
func (conversion *insomniaImport) text(api *apiBuilder, element string) func(string) string {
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
