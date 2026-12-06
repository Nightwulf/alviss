package importer

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
)

// collectionFile is the name of the root file of an OpenCollection stored as
// a tree of files, folderFile the name of the file describing a folder and
// environmentsDirectory the directory holding the environments.
const (
	collectionFile        = "opencollection.yml"
	folderFile            = "folder.yml"
	environmentsDirectory = "environments"
)

// brunoVariable matches a Bruno expression naming a variable; process.env
// and dynamic variables such as {{$randomInt}} have no equivalent.
var brunoVariable = regexp.MustCompile(`^[A-Za-z_][\w.-]*$`)

// ocCollection is an OpenCollection 1.0 document.
type ocCollection struct {
	OpenCollection string     `yaml:"opencollection"`
	Info           ocInfo     `yaml:"info"`
	Config         ocConfig   `yaml:"config"`
	Items          []ocItem   `yaml:"items"`
	Request        ocDefaults `yaml:"request"`
	Bundled        bool       `yaml:"bundled"`
}

type ocInfo struct {
	Name string  `yaml:"name"`
	Type string  `yaml:"type"`
	Seq  float64 `yaml:"seq"`
}

type ocConfig struct {
	Environments       []ocEnvironment `yaml:"environments"`
	Proxy              any             `yaml:"proxy"`
	ClientCertificates []any           `yaml:"clientCertificates"`
	Protobuf           any             `yaml:"protobuf"`
}

// ocItem is a request or a folder; requests of other types are reported.
type ocItem struct {
	Info     ocInfo         `yaml:"info"`
	HTTP     *ocHTTP        `yaml:"http"`
	Runtime  ocRuntime      `yaml:"runtime"`
	Settings map[string]any `yaml:"settings"`
	Examples []any          `yaml:"examples"`
	Items    []ocItem       `yaml:"items"`
	Request  ocDefaults     `yaml:"request"`
}

type ocHTTP struct {
	Method  string    `yaml:"method"`
	URL     string    `yaml:"url"`
	Headers []ocPair  `yaml:"headers"`
	Params  []ocParam `yaml:"params"`
	Body    any       `yaml:"body"`
	Auth    any       `yaml:"auth"`
}

type ocPair struct {
	Name     string `yaml:"name"`
	Value    string `yaml:"value"`
	Disabled bool   `yaml:"disabled"`
}

type ocParam struct {
	Name     string `yaml:"name"`
	Value    string `yaml:"value"`
	Type     string `yaml:"type"`
	Disabled bool   `yaml:"disabled"`
}

type ocDefaults struct {
	Headers   []ocPair       `yaml:"headers"`
	Auth      any            `yaml:"auth"`
	Variables []ocVariable   `yaml:"variables"`
	Scripts   []any          `yaml:"scripts"`
	Settings  map[string]any `yaml:"settings"`
}

type ocRuntime struct {
	Variables  []ocVariable `yaml:"variables"`
	Scripts    []any        `yaml:"scripts"`
	Assertions []any        `yaml:"assertions"`
	Actions    []any        `yaml:"actions"`
}

type ocVariable struct {
	Name     string `yaml:"name"`
	Value    any    `yaml:"value"`
	Secret   bool   `yaml:"secret"`
	Disabled bool   `yaml:"disabled"`
}

type ocEnvironment struct {
	Name               string       `yaml:"name"`
	Variables          []ocVariable `yaml:"variables"`
	Extends            string       `yaml:"extends"`
	ExternalSecrets    any          `yaml:"externalSecrets"`
	ClientCertificates []any        `yaml:"clientCertificates"`
	DotEnvFilePath     string       `yaml:"dotEnvFilePath"`
}

// brunoImport converts one collection.
type brunoImport struct {
	build *builder
	api   *apiBuilder
}

// Bruno converts a Bruno collection in the OpenCollection YAML format, as a
// single YAML file or as ZIP archive of a collection stored as a tree of
// files (XCH-034). The collection becomes an API that contains the requests
// of all folders directly, with the settings of the folders transferred,
// the collection variables the values of the base environment and the
// environments the environments. A ZIP archive of a collection in the .bru
// format is refused (XCH-012).
func Bruno(data []byte, secrets Secrets) (*Result, error) {
	collection, err := readCollection(data)
	if err != nil {
		return nil, err
	}
	build, err := newBuilder(secrets)
	if err != nil {
		// not testable: see newBuilder.
		return nil, err
	}
	conversion := &brunoImport{build: build, api: build.addAPI(collection.Info.Name)}
	conversion.collection(collection)
	return build.finish([]*apiBuilder{conversion.api})
}

// readCollection reads a single YAML file or a ZIP archive.
func readCollection(data []byte) (*ocCollection, error) {
	if bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return readArchive(data)
	}
	return parseCollection(data)
}

func parseCollection(data []byte) (*ocCollection, error) {
	var collection ocCollection
	if err := yaml.Unmarshal(data, &collection); err != nil || collection.OpenCollection == "" {
		return nil, errors.New(i18n.Tr("The file is not a Bruno collection in the OpenCollection format."))
	}
	return &collection, nil
}

// readArchive reads a collection stored as a tree of files from a ZIP
// archive. Its root is the directory holding the shallowest opencollection.yml.
func readArchive(data []byte) (*ocCollection, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, errors.New(i18n.Tr("The file is not a valid ZIP archive."))
	}
	files := map[string][]byte{}
	root, found, bru := "", false, false
	for _, file := range archive.File {
		if file.FileInfo().IsDir() {
			continue
		}
		name := path.Clean(file.Name)
		bru = bru || strings.HasSuffix(name, ".bru")
		if !strings.HasSuffix(name, ".yml") && !strings.HasSuffix(name, ".yaml") {
			continue
		}
		content, err := readZipFile(file)
		if err != nil {
			return nil, err
		}
		files[name] = content
		if path.Base(name) == collectionFile && (!found || strings.Count(name, "/") < strings.Count(root, "/")) {
			root, found = name, true
		}
	}
	if !found {
		if bru {
			return nil, errors.New(i18n.Tr("The archive holds a collection in the .bru format, which is not supported. Export the collection in the OpenCollection YAML format."))
		}
		return nil, errors.New(i18n.Tr("The archive holds no %1.", collectionFile))
	}
	collection, err := parseCollection(files[root])
	if err != nil {
		return nil, err
	}
	if collection.Bundled {
		return collection, nil
	}
	base := path.Dir(root)
	collection.Items, err = treeItems(files, base)
	if err != nil {
		return nil, err
	}
	collection.Config.Environments = nil
	for _, name := range sortedKeys(files) {
		if path.Dir(name) != path.Join(base, environmentsDirectory) {
			continue
		}
		var environment ocEnvironment
		if err := yaml.Unmarshal(files[name], &environment); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		collection.Config.Environments = append(collection.Config.Environments, environment)
	}
	return collection, nil
}

// treeItems returns the items stored below directory: a file per request
// and a directory with a folder.yml per folder.
func treeItems(files map[string][]byte, directory string) ([]ocItem, error) {
	var items []ocItem
	folders := map[string]bool{}
	for _, name := range sortedKeys(files) {
		relative := strings.TrimPrefix(name, directory+"/")
		if directory == "." {
			relative = name
		}
		if relative == name && directory != "." {
			continue
		}
		parts := strings.Split(relative, "/")
		switch {
		case len(parts) == 1 && parts[0] != collectionFile && parts[0] != folderFile:
			var item ocItem
			if err := yaml.Unmarshal(files[name], &item); err != nil {
				return nil, fmt.Errorf("%s: %w", name, err)
			}
			items = append(items, item)
		case len(parts) > 1 && parts[0] != environmentsDirectory && !folders[parts[0]]:
			folders[parts[0]] = true
			folder := path.Join(directory, parts[0])
			var item ocItem
			if content, ok := files[path.Join(folder, folderFile)]; ok {
				if err := yaml.Unmarshal(content, &item); err != nil {
					return nil, fmt.Errorf("%s: %w", path.Join(folder, folderFile), err)
				}
			}
			if item.Info.Name == "" {
				item.Info.Name = parts[0]
			}
			item.Info.Type = "folder"
			children, err := treeItems(files, folder)
			if err != nil {
				return nil, err
			}
			item.Items = children
			items = append(items, item)
		}
	}
	return items, nil
}

func readZipFile(file *zip.File) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	return io.ReadAll(reader)
}

func (conversion *brunoImport) collection(collection *ocCollection) {
	api := conversion.api
	name := collection.Info.Name
	conversion.defaults(name, collection.Request, true)
	for _, variable := range collection.Request.Variables {
		conversion.variable(api.api.BaseEnvironment, name, variable)
	}
	values := api.api.Values.Working()
	values.Headers = conversion.headers(collection.Request.Headers, name)
	values.Auth = conversion.auth(collection.Request.Auth, name, true)
	api.api.Values.SetWorking(values)
	if collection.Config.Proxy != nil || len(collection.Config.ClientCertificates) > 0 || collection.Config.Protobuf != nil {
		conversion.build.problem(name, "Proxy, client certificate and protobuf settings are not imported.")
	}
	conversion.environments(collection.Config.Environments)
	conversion.items(&api.api.Items, collection.Items)
}

// defaults reports the parts of the defaults of the collection or a folder
// that cannot be converted; variables are converted only for the
// collection.
func (conversion *brunoImport) defaults(element string, defaults ocDefaults, collection bool) {
	if len(defaults.Scripts) > 0 {
		conversion.build.problem(element, "Scripts are not supported.")
	}
	if len(defaults.Variables) > 0 && !collection {
		conversion.build.problem(element, "Folder variables are not supported.")
	}
	if len(defaults.Settings) > 0 {
		conversion.build.problem(element, "Default request settings are not imported.")
	}
}

// environments converts the environments, resolving extends: the values of
// the extended environment come first.
func (conversion *brunoImport) environments(environments []ocEnvironment) {
	byName := map[string]ocEnvironment{}
	for _, environment := range environments {
		byName[environment.Name] = environment
	}
	for _, source := range environments {
		target := conversion.api.environment(source.Name)
		var chain []ocEnvironment
		seen := map[string]bool{}
		for current, ok := source, true; ok && !seen[current.Name]; current, ok = byName[current.Extends] {
			seen[current.Name] = true
			chain = append([]ocEnvironment{current}, chain...)
		}
		if source.Extends != "" && byName[source.Extends].Name == "" {
			conversion.build.problem(source.Name, "The extended environment %1 does not exist.", source.Extends)
		}
		for _, environment := range chain {
			for _, variable := range environment.Variables {
				conversion.variable(target, source.Name, variable)
			}
		}
		if source.ExternalSecrets != nil || len(source.ClientCertificates) > 0 || source.DotEnvFilePath != "" {
			conversion.build.problem(source.Name, "External secrets, client certificates and .env files are not imported.")
		}
	}
}

// variable sets the value of a variable in environment. Secret variables
// are exported without value; disabled ones are skipped.
func (conversion *brunoImport) variable(environment *model.Environment, element string, variable ocVariable) {
	element += ": " + variable.Name
	switch {
	case variable.Disabled:
		conversion.build.problem(element, "Disabled variables are not imported.")
	case variable.Secret:
		conversion.build.problem(element, "The value of the secret variable is not part of the export and must be entered again.")
		if strings.TrimSpace(variable.Name) != "" {
			conversion.api.declare(variable.Name)
		}
	default:
		conversion.api.setValue(environment, element, variable.Name, variableValue(variable.Value))
	}
}

// items converts items in the order of their sequence numbers.
func (conversion *brunoImport) items(target *[]model.Item, items []ocItem) {
	sorted := append([]ocItem{}, items...)
	sort.SliceStable(sorted, func(left, right int) bool { return sorted[left].Info.Seq < sorted[right].Info.Seq })
	for _, item := range sorted {
		switch {
		case item.Info.Type == "folder":
			*target = append(*target, conversion.folder(item))
		case item.HTTP != nil:
			*target = append(*target, conversion.request(item))
		default:
			conversion.build.problem(item.Info.Name, "Requests of the type %1 are not supported.", item.Info.Type)
		}
	}
}

func (conversion *brunoImport) folder(item ocItem) *model.Group {
	group := conversion.build.group(item.Info.Name)
	conversion.defaults(item.Info.Name, item.Request, false)
	group.Values = model.NewTracked(model.GroupValues{
		Headers: conversion.headers(item.Request.Headers, item.Info.Name),
		Auth:    conversion.auth(item.Request.Auth, item.Info.Name, false),
	})
	conversion.items(&group.Items, item.Items)
	return group
}

func (conversion *brunoImport) request(item ocItem) *model.Request {
	element := item.Info.Name
	request := conversion.build.request(conversion.api.uniqueRequestName(element))
	text := conversion.text(element)
	values := model.RequestValues{Method: strings.ToUpper(item.HTTP.Method), Body: conversion.body(item.HTTP.Body, element),
		Headers: conversion.headers(item.HTTP.Headers, element), Auth: conversion.auth(item.HTTP.Auth, element, false)}
	if values.Method == "" {
		values.Method = "GET"
	}
	address := item.HTTP.URL
	for _, param := range item.HTTP.Params {
		if param.Type == "path" {
			// Alviss has no path parameters; their value is put into the path.
			address = strings.ReplaceAll(address, ":"+param.Name, param.Value)
			continue
		}
		values.Query = append(values.Query, model.Header{Name: param.Name, Value: text(param.Value), Enabled: !param.Disabled})
	}
	values.URL = text(address)
	runtime := item.Runtime
	if len(runtime.Scripts) > 0 || len(runtime.Assertions) > 0 || len(runtime.Actions) > 0 {
		conversion.build.problem(element, "Scripts, assertions and actions are not supported.")
	}
	if len(runtime.Variables) > 0 {
		conversion.build.problem(element, "Request variables are not supported.")
	}
	if len(item.Examples) > 0 {
		conversion.build.problem(element, "Examples are not imported.")
	}
	for _, setting := range sortedKeys(item.Settings) {
		value := item.Settings[setting]
		switch {
		case value == "inherit":
		case setting == "timeout":
			if timeout, ok := value.(int); ok {
				values.TimeoutMS = timeout
			}
		default:
			conversion.build.problem(element, "The setting %1 is not supported.", setting)
		}
	}
	request.Values = model.NewTracked(values)
	return request
}

func (conversion *brunoImport) headers(pairs []ocPair, element string) []model.Header {
	text := conversion.text(element)
	var headers []model.Header
	for _, pair := range pairs {
		headers = append(headers, model.Header{Name: pair.Name, Value: text(pair.Value), Enabled: !pair.Disabled})
	}
	return headers
}

// body converts a body or the selected one of its variants.
func (conversion *brunoImport) body(source any, element string) model.Body {
	text := conversion.text(element)
	if variants, ok := source.([]any); ok {
		source = nil
		for _, variant := range variants {
			entry, _ := variant.(map[string]any)
			if source == nil || entry["selected"] == true {
				source = entry["body"]
			}
		}
	}
	body, _ := source.(map[string]any)
	data, _ := body["data"].(string)
	entries, _ := body["data"].([]any)
	switch body["type"] {
	case nil:
		return model.Body{Type: model.BodyNone}
	case "json":
		return model.Body{Type: model.BodyJSON, Lines: strings.Split(text(data), "\n")}
	case "xml":
		return model.Body{Type: model.BodyXML, Lines: strings.Split(text(data), "\n")}
	case "text", "sparql":
		return model.Body{Type: model.BodyText, Lines: strings.Split(text(data), "\n")}
	case "form-urlencoded":
		var fields []model.Header
		for _, entry := range entries {
			field, _ := entry.(map[string]any)
			value, _ := field["value"].(string)
			fields = append(fields, model.Header{Name: fmt.Sprint(field["name"]), Value: text(value), Enabled: field["disabled"] != true})
		}
		return model.Body{Type: model.BodyFormURLEncoded, Fields: fields}
	case "multipart-form":
		var parts []model.Part
		for _, entry := range entries {
			field, _ := entry.(map[string]any)
			part := model.Part{Name: fmt.Sprint(field["name"]), Kind: model.PartText, Enabled: field["disabled"] != true}
			if contentType, ok := field["contentType"].(string); ok {
				part.ContentType = contentType
			}
			value := variableValue(field["value"])
			if field["type"] == "file" {
				if files, ok := field["value"].([]any); ok && len(files) > 1 {
					conversion.build.problem(element, "Only the first file of the part %1 is imported.", part.Name)
				}
				part.Kind, part.Path = model.PartFile, value
			} else {
				part.Value = text(value)
			}
			parts = append(parts, part)
		}
		return model.Body{Type: model.BodyMultipart, Parts: parts}
	case "file":
		for _, entry := range entries {
			file, _ := entry.(map[string]any)
			if file["selected"] == true {
				return model.Body{Type: model.BodyBinary, Path: fmt.Sprint(file["filePath"])}
			}
		}
		return model.Body{Type: model.BodyBinary}
	}
	conversion.build.problem(element, "The body type %1 is not supported.", body["type"])
	return model.Body{Type: model.BodyNone}
}

// auth converts an authentication. inherit and a missing authentication
// inherit; at API level, where nothing can be inherited, they mean none.
func (conversion *brunoImport) auth(source any, element string, apiLevel bool) *model.Auth {
	text := conversion.text(element)
	config, _ := source.(map[string]any)
	field := func(name string) string {
		value, _ := config[name].(string)
		return text(value)
	}
	switch config["type"] {
	case nil:
		return nil
	case "none":
		if apiLevel {
			return nil
		}
		return &model.Auth{Type: model.AuthNone}
	case "basic":
		return &model.Auth{Type: model.AuthBasic, Username: field("username"), Password: field("password")}
	case "bearer":
		return &model.Auth{Type: model.AuthBearer, Token: field("token")}
	case "apikey":
		auth := &model.Auth{Type: model.AuthAPIKey, Name: field("key"), Value: field("value"), In: "header"}
		if config["placement"] == "query" {
			auth.In = "query"
		}
		return auth
	case "oauth2":
		if config["flow"] == "client_credentials" {
			return conversion.oauth(config, element, text)
		}
		conversion.build.problem(element, "The authentication %1 is not supported.", fmt.Sprintf("oauth2 (%v)", config["flow"]))
		return nil
	}
	conversion.build.problem(element, "The authentication %1 is not supported.", config["type"])
	return nil
}

func (conversion *brunoImport) oauth(config map[string]any, element string, text func(string) string) *model.Auth {
	value := func(source map[string]any, name string) string {
		found, _ := source[name].(string)
		return text(found)
	}
	credentials, _ := config["credentials"].(map[string]any)
	auth := &model.Auth{Type: model.AuthOAuth2ClientCredentials, TokenURL: value(config, "accessTokenUrl"), ClientID: value(credentials, "clientId"),
		ClientSecret: value(credentials, "clientSecret"), Scope: value(config, "scope"), ClientAuth: "basic", ExpiryMarginS: model.DefaultExpiryMarginS}
	if credentials["placement"] == "body" {
		auth.ClientAuth = "post"
	}
	parameters, _ := config["additionalParameters"].(map[string]any)
	extra, _ := parameters["accessTokenRequest"].([]any)
	for _, entry := range extra {
		parameter, _ := entry.(map[string]any)
		if placement, _ := parameter["placement"].(string); placement != "" && placement != "body" {
			conversion.build.problem(element, "The token request parameter %1 in the %2 is not supported.", parameter["name"], placement)
			continue
		}
		auth.ExtraParams = append(auth.ExtraParams, model.Header{Name: fmt.Sprint(parameter["name"]), Value: value(parameter, "value"), Enabled: true})
	}
	if refresh, _ := parameters["refreshTokenRequest"].([]any); len(refresh) > 0 || config["refreshTokenUrl"] != nil {
		conversion.build.problem(element, "Refresh tokens are not supported.")
	}
	if tokenConfig, _ := config["tokenConfig"].(map[string]any); tokenConfig["placement"] != nil {
		placement, _ := tokenConfig["placement"].(map[string]any)
		if _, query := placement["query"]; query {
			conversion.build.problem(element, "Access tokens in the query are not supported; the Authorization header is used.")
		}
	}
	return auth
}

// text returns the conversion of the templates of element (XCH-008).
func (conversion *brunoImport) text(element string) func(string) string {
	return func(value string) string {
		return conversion.api.convertTemplate(value, element, func(expression string) (string, bool) {
			if !brunoVariable.MatchString(expression) || strings.HasPrefix(expression, "process.env.") {
				return "", false
			}
			return expression, true
		})
	}
}

// variableValue returns the text of a variable value: a string, a typed
// value or the selected one of its variants.
func variableValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case map[string]any:
		if data, ok := typed["data"]; ok {
			return fmt.Sprint(data)
		}
	case []any:
		var chosen any
		for _, variant := range typed {
			entry, _ := variant.(map[string]any)
			if chosen == nil || entry["selected"] == true {
				chosen = entry["value"]
				if chosen == nil {
					chosen = variant
				}
			}
		}
		return variableValue(chosen)
	case nil:
		return ""
	}
	return fmt.Sprint(value)
}
