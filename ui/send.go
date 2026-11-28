package ui

import (
	"bytes"
	"errors"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/template"
	"nightwulf.org/alviss/transport"
)

// Content types set according to the body type (HTTP-006).
const (
	contentTypeJSON   = "application/json"
	contentTypeXML    = "application/xml"
	contentTypeText   = "text/plain; charset=utf-8"
	contentTypeForm   = "application/x-www-form-urlencoded"
	contentTypeBinary = "application/octet-stream"
)

// outgoing is a request prepared on the UI thread. Its body is read in the
// goroutine that sends it, because it may come from files.
type outgoing struct {
	request transport.Request
	body    func() ([]byte, error)
	// oauth is set if the request needs an OAuth 2.0 access token.
	oauth *oauthRequest
	// sensitive holds further values to mask in the effective request, such
	// as Basic credentials made of secrets (SEC-012).
	sensitive []string
}

// preparation evaluates the templates of one request.
type preparation struct {
	refs *references
	// directory is the directory of the workspace file, against which file
	// paths are resolved (HTTP-005).
	directory string
	// markers is set when a URL is composed for display only. Secrets and
	// references that cannot be resolved are then replaced by markers, which
	// map to the text shown instead.
	markers map[string]string
}

// url composes the request URL from the base URL of the active environment
// and the request path, unless the request URL is absolute (HTTP-002).
// Enabled query parameters are appended.
func (work preparation) url(values model.RequestValues) (string, error) {
	path, err := work.parse(values.URL, i18n.Tr("the URL"))
	if err != nil {
		return "", err
	}
	address, err := work.evaluate(path, template.URL)
	if err != nil {
		return "", err
	}
	if !isAbsolute(address) {
		baseText := work.refs.api.BaseURL(work.refs.environment.ID)
		if baseText == "" {
			return "", errors.New(i18n.Tr("The URL %1 is not absolute, and %2 defines no base URL.", address, environmentLabel(work.refs.api, work.refs.environment)))
		}
		base, err := work.parse(baseText, i18n.Tr("the base URL"))
		if err != nil {
			return "", err
		}
		baseURL, err := work.evaluate(base, template.URL)
		if err != nil {
			return "", err
		}
		separator := ""
		switch {
		case values.URL == "" || strings.HasPrefix(values.URL, "?") || strings.HasPrefix(values.URL, "#"):
		case strings.HasPrefix(values.URL, "/"):
			baseURL = strings.TrimSuffix(baseURL, "/")
		case !strings.HasSuffix(baseURL, "/"):
			separator = "/"
		}
		prefix := &template.Template{Parts: []template.Part{{Text: baseURL + separator}}}
		address, err = work.evaluate(template.Concat(prefix, path), template.URL)
		if err != nil {
			return "", err
		}
		if !isAbsolute(address) {
			return "", errors.New(i18n.Tr("The base URL %1 is not absolute.", baseURL))
		}
	}
	var parameters []transport.Header
	for _, row := range values.Query {
		if !row.Enabled || row.Name == "" {
			continue
		}
		value, err := work.text(row.Value, i18n.Tr("the query parameter %1", row.Name), template.Verbatim)
		if err != nil {
			return "", err
		}
		parameters = append(parameters, transport.Header{Name: row.Name, Value: value})
	}
	return appendQuery(address, parameters), nil
}

// headers evaluates the effective headers. A value containing CR or LF
// after substitution is refused (TPL-007).
func (work preparation) headers(effective []model.Header) ([]transport.Header, error) {
	headers := make([]transport.Header, 0, len(effective))
	for _, header := range effective {
		value, err := work.text(header.Value, i18n.Tr("the header %1", header.Name), template.Verbatim)
		if err != nil {
			return nil, err
		}
		if strings.ContainsAny(value, "\r\n") {
			return nil, errors.New(i18n.Tr("The header %1 contains a line break after substitution and is not sent.", header.Name))
		}
		headers = append(headers, transport.Header{Name: header.Name, Value: value})
	}
	return headers, nil
}

// body evaluates the body and returns a function reading it, together with
// the content type of its body type (HTTP-004, HTTP-006).
func (work preparation) body(body model.Body) (func() ([]byte, error), string, error) {
	fixed := func(data []byte) func() ([]byte, error) {
		return func() ([]byte, error) { return data, nil }
	}
	switch body.Type {
	case model.BodyJSON, model.BodyXML, model.BodyText:
		context, contentType := template.Verbatim, contentTypeText
		switch body.Type {
		case model.BodyJSON:
			context, contentType = template.JSON, contentTypeJSON
		case model.BodyXML:
			contentType = contentTypeXML
		}
		text, err := work.text(strings.Join(body.Lines, "\n"), i18n.Tr("the body"), context)
		if err != nil {
			return nil, "", err
		}
		return fixed([]byte(text)), contentType, nil
	case model.BodyFormURLEncoded:
		var fields []string
		for _, field := range body.Fields {
			if !field.Enabled || field.Name == "" {
				continue
			}
			value, err := work.text(field.Value, i18n.Tr("the form field %1", field.Name), template.Verbatim)
			if err != nil {
				return nil, "", err
			}
			fields = append(fields, url.QueryEscape(field.Name)+"="+url.QueryEscape(value))
		}
		return fixed([]byte(strings.Join(fields, "&"))), contentTypeForm, nil
	case model.BodyMultipart:
		return work.multipart(body.Parts)
	case model.BodyBinary:
		if body.Path == "" {
			return nil, "", errors.New(i18n.Tr("Choose the file to send as body."))
		}
		path := work.file(body.Path)
		return func() ([]byte, error) { return os.ReadFile(path) }, contentTypeBinary, nil
	}
	return fixed(nil), "", nil
}

// multipart evaluates the text parts now and reads the file parts when the
// body is read.
func (work preparation) multipart(parts []model.Part) (func() ([]byte, error), string, error) {
	type preparedPart struct {
		header textproto.MIMEHeader
		value  string
		path   string
	}
	var prepared []preparedPart
	for _, part := range parts {
		if !part.Enabled || part.Name == "" {
			continue
		}
		header := textproto.MIMEHeader{}
		entry := preparedPart{header: header}
		if part.Kind == model.PartFile {
			if part.Path == "" {
				return nil, "", errors.New(i18n.Tr("Choose the file of the part %1.", part.Name))
			}
			entry.path = work.file(part.Path)
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"; filename="%s"`, quoteField(part.Name), quoteField(filepath.Base(part.Path))))
			header.Set("Content-Type", contentTypeBinary)
		} else {
			value, err := work.text(part.Value, i18n.Tr("the part %1", part.Name), template.Verbatim)
			if err != nil {
				return nil, "", err
			}
			entry.value = value
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"`, quoteField(part.Name)))
		}
		if part.ContentType != "" {
			header.Set("Content-Type", part.ContentType)
		}
		prepared = append(prepared, entry)
	}
	var buffer bytes.Buffer
	writer := multipart.NewWriter(&buffer)
	read := func() ([]byte, error) {
		for _, part := range prepared {
			content := []byte(part.value)
			if part.path != "" {
				data, err := os.ReadFile(part.path)
				if err != nil {
					return nil, err
				}
				content = data
			}
			target, err := writer.CreatePart(part.header)
			if err != nil {
				return nil, err
			}
			if _, err := target.Write(content); err != nil {
				return nil, err
			}
		}
		if err := writer.Close(); err != nil {
			return nil, err
		}
		return buffer.Bytes(), nil
	}
	return read, writer.FormDataContentType(), nil
}

// text parses and evaluates a stored template. what names the template for
// error messages.
func (work preparation) text(stored, what string, context template.Context) (string, error) {
	parsed, err := work.parse(stored, what)
	if err != nil {
		return "", err
	}
	return work.evaluate(parsed, context)
}

// parse parses a stored template, which may still hold references in
// display form (TPL-002, TPL-008).
func (work preparation) parse(stored, what string) (*template.Template, error) {
	parsed, errs := template.Scan(stored)
	if len(errs) > 0 {
		return nil, errors.New(i18n.Tr("The template in %1 contains a syntax error: %2", what, errs[0].Message))
	}
	return parsed, nil
}

func (work preparation) evaluate(parsed *template.Template, context template.Context) (string, error) {
	return parsed.Evaluate(context, func(expression *template.Expression) (string, error) {
		value, err := work.refs.value(expression)
		if work.markers != nil && (err != nil || value.secret) {
			marker := fmt.Sprintf("ALVISSMARKER%dX", len(work.markers))
			work.markers[marker] = work.refs.label(expression)
			if err == nil {
				work.markers[marker] = secretMask
			}
			return marker, nil
		}
		return value.value, err
	})
}

// composedURL returns the URL request is sent to, for display: the base URL
// of the active environment joined with the request path, variables resolved
// and secrets masked (HTTP-002). References that cannot be resolved are shown
// as written.
func composedURL(request *model.Request, refs *references, workspacePath string) string {
	values := request.Values.Working()
	work := preparation{refs: refs, directory: filepath.Dir(workspacePath), markers: map[string]string{}}
	address, err := work.url(values)
	if err != nil {
		return refs.display(values.URL)
	}
	for marker, text := range work.markers {
		address = strings.ReplaceAll(address, marker, text)
	}
	return address
}

// file resolves a path stored relative to the directory of the workspace
// file (HTTP-005).
func (work preparation) file(path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(work.directory, filepath.FromSlash(path))
}

// prepare evaluates the working values of request in its API and active
// environment (WS-009, TPL-001).
func prepare(workspace *model.Workspace, request *model.Request, refs *references, workspacePath string) (outgoing, error) {
	values := request.Values.Working()
	if values.Method == "" {
		return outgoing{}, errors.New(i18n.Tr("Enter a method."))
	}
	if strings.TrimSpace(values.URL) == "" && refs.api.BaseURL(refs.environment.ID) == "" {
		return outgoing{}, errors.New(i18n.Tr("Enter a URL."))
	}
	work := preparation{refs: refs, directory: filepath.Dir(workspacePath)}
	address, err := work.url(values)
	if err != nil {
		return outgoing{}, err
	}
	inheritance, _ := workspace.InheritedIn(request.ID, refs.environment.ID)
	headers, err := work.headers(model.EffectiveHeaders(inheritance.Headers, values.Headers, values.SuppressHeaders))
	if err != nil {
		return outgoing{}, err
	}
	body, contentType, err := work.body(values.Body)
	if err != nil {
		return outgoing{}, err
	}
	if contentType != "" && !hasHeader(headers, "Content-Type") {
		headers = append(headers, transport.Header{Name: "Content-Type", Value: contentType})
	}
	prepared := outgoing{request: transport.Request{Method: values.Method, URL: address, Headers: headers}, body: body}
	auth, _ := model.EffectiveAuth(inheritance, values.Auth, request.ID)
	if err := work.applyAuth(auth, &prepared); err != nil {
		return outgoing{}, err
	}
	return prepared, nil
}

// relativePath returns path relative to the directory of the workspace file,
// or path itself if that is impossible (HTTP-005).
func relativePath(workspacePath, path string) string {
	relative, err := filepath.Rel(filepath.Dir(workspacePath), path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(relative)
}

// appendQuery appends the parameters to rawURL in their order, form-encoded
// (TPL-004). A fragment of rawURL is dropped, because it is never sent.
func appendQuery(rawURL string, parameters []transport.Header) string {
	base, _, _ := strings.Cut(rawURL, "#")
	var encoded []string
	for _, parameter := range parameters {
		encoded = append(encoded, url.QueryEscape(parameter.Name)+"="+url.QueryEscape(parameter.Value))
	}
	if len(encoded) == 0 {
		return base
	}
	separator := "?"
	if strings.Contains(base, "?") {
		separator = "&"
		if strings.HasSuffix(base, "?") || strings.HasSuffix(base, "&") {
			separator = ""
		}
	}
	return base + separator + strings.Join(encoded, "&")
}

func isAbsolute(address string) bool {
	parsed, err := url.Parse(address)
	return err == nil && parsed.Scheme != "" && parsed.Host != ""
}

func hasHeader(headers []transport.Header, name string) bool {
	for _, header := range headers {
		if strings.EqualFold(header.Name, name) {
			return true
		}
	}
	return false
}

// safeMethod reports whether method may be sent to a protected environment
// without confirmation (ENV-009).
func safeMethod(method string) bool {
	switch strings.ToUpper(method) {
	case "GET", "HEAD", "OPTIONS":
		return true
	}
	return false
}

func quoteField(value string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(value)
}
