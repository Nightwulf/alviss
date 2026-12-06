package model

// Body types, authentication types, part kinds and extraction sources of SPECS
// Appendix A.
const (
	BodyNone           = "none"
	BodyJSON           = "json"
	BodyXML            = "xml"
	BodyText           = "text"
	BodyFormURLEncoded = "form_urlencoded"
	BodyMultipart      = "multipart"
	BodyBinary         = "binary"

	AuthNone   = "none"
	AuthBasic  = "basic"
	AuthBearer = "bearer"
	AuthAPIKey = "api_key"
	// AuthChain takes the authentication value from the response of the
	// last request of a chain (AUTH-015).
	AuthChain                   = "chain"
	AuthOAuth2ClientCredentials = "oauth2_client_credentials"

	PartText = "text"
	PartFile = "file"

	SourceBody   = "body"
	SourceHeader = "header"
	SourceStatus = "status"

	TargetBody   = "body"
	TargetQuery  = "query"
	TargetHeader = "header"

	// ValuePlaceholder stands for the source value in the template of an
	// action (CHN-003).
	ValuePlaceholder = "{{value}}"

	// SchemaVersion is the version of the workspace file format.
	SchemaVersion = 2

	// Defaults of SPECS Appendix A.
	DefaultTimeoutMS     = 30000
	DefaultMaxRedirects  = 10
	DefaultExpiryMarginS = 30

	// DefaultChainSource is the JSONPath of the value of a chain
	// authentication unless another is given (AUTH-015).
	DefaultChainSource = "$.access_token"
	// How the value of a chain authentication is applied (AUTH-015).
	ApplyBearer = "bearer"
	ApplyHeader = "header"
	ApplyQuery  = "query"
)

// Workspace is the top-level unit of work, stored in one workspace file.
type Workspace struct {
	ID   ULID
	Name string
	APIs []*API
}

// API represents one remote service. Its name is unique within the workspace.
type API struct {
	ID              ULID
	Name            string
	Values          Tracked[APIValues]
	Variables       []*Declaration
	Secrets         []*Declaration
	BaseEnvironment *Environment
	Environments    []*Environment
	Items           []Item
}

// APIValues are the editable values of an API.
type APIValues struct {
	Settings Settings `json:"settings"`
	// Auth is nil for no authentication.
	Auth    *Auth    `json:"auth,omitempty"`
	Headers []Header `json:"headers,omitempty"`
}

// Settings are the request settings of an API.
type Settings struct {
	TimeoutMS       int    `json:"timeout_ms,omitempty"`
	FollowRedirects bool   `json:"follow_redirects,omitempty"`
	MaxRedirects    int    `json:"max_redirects,omitempty"`
	Cookies         bool   `json:"cookies,omitempty"`
	Proxy           string `json:"proxy,omitempty"`
}

// Declaration declares a variable or a secret of an API.
type Declaration struct {
	ID   ULID
	Name string
}

// Environment is a named set of values of an API. The base environment has
// no name.
type Environment struct {
	ID ULID
	// Name is empty for a base environment that was never renamed; it is
	// then called DefaultBaseEnvironmentName (ENV-013).
	Name   string
	Values Tracked[EnvironmentValues]
}

// EnvironmentValues are the editable values of an environment.
type EnvironmentValues struct {
	Protected bool    `json:"protected,omitempty"`
	BaseURL   string  `json:"base_url,omitempty"`
	Values    []Value `json:"values,omitempty"`
	// Headers are the headers of the environment (ENV-010).
	Headers []Header `json:"headers,omitempty"`
	TLS     *TLS     `json:"tls,omitempty"`
}

// Value is the value of a declared variable in an environment.
type Value struct {
	Variable Reference `json:"variable"`
	Value    string    `json:"value,omitempty"`
}

// Reference refers to an element by identifier. The name serves readability
// only.
type Reference struct {
	Name string `json:"name,omitempty"`
	ID   ULID   `json:"id"`
}

// TLS holds the TLS settings of an environment.
type TLS struct {
	Verify     bool               `json:"verify,omitempty"`
	CAFiles    []string           `json:"ca_files,omitempty"`
	ClientCert *ClientCertificate `json:"client_cert,omitempty"`
}

// ClientCertificate is the client certificate presented during the TLS
// handshake.
type ClientCertificate struct {
	CertFile          string     `json:"cert_file,omitempty"`
	KeyFile           string     `json:"key_file,omitempty"`
	KeyPasswordSecret *Reference `json:"key_password_secret,omitempty"`
}

// Item is a chain or a request, or a group while a workspace of schema
// version 1 or an import is converted.
type Item interface {
	ItemID() ULID
	ItemName() string
	// Modified reports whether the item itself, not its descendants, has
	// unsaved values.
	Modified() bool
}

// Group is the container of schema version 1 of the workspace file, which
// holds groups and requests (SPECS Appendix A.10). Groups exist only while
// such a file or an import is converted; they are dissolved (ORG-016).
type Group struct {
	ID     ULID
	Name   string
	Values Tracked[GroupValues]
	Items  []Item
}

// GroupValues are the values of a group that its requests inherit.
type GroupValues struct {
	// Auth is nil to inherit the authentication.
	Auth            *Auth    `json:"auth,omitempty"`
	Headers         []Header `json:"headers,omitempty"`
	SuppressHeaders []string `json:"suppress_headers,omitempty"`
}

// Chain is a named sequence of references to requests of its API, sent in
// order by run chain (ORG-018, CHN-002). It contains no requests and defines
// no authentication or headers. Its name is unique among the chains of the
// API.
type Chain struct {
	ID   ULID
	Name string
	// Requests are the identifiers of the requests the chain refers to, in
	// execution order, each at most once. Changing them is a structural
	// change (WS-024).
	Requests []ULID
	Values   Tracked[ChainValues]
}

// ChainValues are the editable values of a chain.
type ChainValues struct {
	// Actions carry values from the response of a request of the chain into
	// a later request (CHN-016).
	Actions []Action `json:"actions,omitempty"`
}

// Action takes one value from the response of the request From and puts it
// into the request To, which must come after From in the chain (CHN-016,
// CHN-018).
type Action struct {
	ID   ULID `json:"id"`
	From ULID `json:"from"`
	To   ULID `json:"to"`
	// Source is SourceBody, SourceHeader or SourceStatus. SourceExpression
	// is the JSONPath selecting exactly one value or the header name.
	Source           string `json:"source,omitempty"`
	SourceExpression string `json:"source_expression,omitempty"`
	// Target is TargetBody, TargetQuery or TargetHeader. TargetExpression
	// is the JSONPath into the JSON body or the name.
	Target           string `json:"target,omitempty"`
	TargetExpression string `json:"target_expression,omitempty"`
	// Template is the optional value template in which {{value}} stands for
	// the source value.
	Template string `json:"template,omitempty"`
}

// Request is the definition of a single HTTP request. Its name is unique
// within its API.
type Request struct {
	ID     ULID
	Name   string
	Values Tracked[RequestValues]
}

// RequestValues are the editable values of a request.
type RequestValues struct {
	Method          string   `json:"method,omitempty"`
	URL             string   `json:"url,omitempty"`
	Query           []Header `json:"query,omitempty"`
	Headers         []Header `json:"headers,omitempty"`
	SuppressHeaders []string `json:"suppress_headers,omitempty"`
	// Auth is nil to inherit the authentication.
	Auth *Auth `json:"auth,omitempty"`
	Body Body  `json:"body"`
	// TimeoutMS is zero to use the default of the API.
	TimeoutMS   int  `json:"timeout_ms,omitempty"`
	AutoExecute bool `json:"auto_execute,omitempty"`
	// WarnBeforeExecute requires confirmation before every sending of the
	// request (HTTP-026).
	WarnBeforeExecute bool         `json:"warn_before_execute,omitempty"`
	Extractions       []Extraction `json:"extractions,omitempty"`
}

// Header is a name-value pair of a header, a query parameter or a form field.
type Header struct {
	Name    string `json:"name,omitempty"`
	Value   string `json:"value,omitempty"`
	Enabled bool   `json:"enabled,omitempty"`
}

// Body is the body of a request.
type Body struct {
	Type   string   `json:"type,omitempty"`
	Lines  []string `json:"lines,omitempty"`
	Fields []Header `json:"fields,omitempty"`
	Parts  []Part   `json:"parts,omitempty"`
	Path   string   `json:"path,omitempty"`
}

// Part is a part of a multipart body.
type Part struct {
	Name        string `json:"name,omitempty"`
	Kind        string `json:"kind,omitempty"`
	Value       string `json:"value,omitempty"`
	Path        string `json:"path,omitempty"`
	ContentType string `json:"content_type,omitempty"`
	Enabled     bool   `json:"enabled,omitempty"`
}

// Auth is an authentication configuration. Only the fields of its Type are
// used.
type Auth struct {
	Type          string   `json:"type,omitempty"`
	Username      string   `json:"username,omitempty"`
	Password      string   `json:"password,omitempty"`
	Token         string   `json:"token,omitempty"`
	Name          string   `json:"name,omitempty"`
	Value         string   `json:"value,omitempty"`
	In            string   `json:"in,omitempty"`
	TokenURL      string   `json:"token_url,omitempty"`
	ClientID      string   `json:"client_id,omitempty"`
	ClientSecret  string   `json:"client_secret,omitempty"`
	Scope         string   `json:"scope,omitempty"`
	ExtraParams   []Header `json:"extra_params,omitempty"`
	ClientAuth    string   `json:"client_auth,omitempty"`
	ExpiryMarginS int      `json:"expiry_margin_s,omitempty"`
	RetryOn401    bool     `json:"retry_on_401,omitempty"`
	// Chain, Source and Apply configure the type chain: the chain of the
	// same API, the JSONPath into the response of its last request and how
	// the value is applied; Name names the header or query parameter
	// (AUTH-015).
	Chain  ULID   `json:"chain,omitempty"`
	Source string `json:"source,omitempty"`
	Apply  string `json:"apply,omitempty"`
}

// Extraction derives a named value from a response.
type Extraction struct {
	ID         ULID      `json:"id"`
	Name       string    `json:"name,omitempty"`
	Source     string    `json:"source,omitempty"`
	Expression string    `json:"expression,omitempty"`
	Sensitive  bool      `json:"sensitive,omitempty"`
	Lifetime   *Lifetime `json:"lifetime,omitempty"`
	RetryOn401 bool      `json:"retry_on_401,omitempty"`
}

// Lifetime is the lifetime of an extracted value: either fixed seconds or a
// JSONPath into the response yielding the seconds.
type Lifetime struct {
	Seconds *int   `json:"seconds,omitempty"`
	Field   string `json:"field,omitempty"`
}

// DefaultSettings returns the settings of an API that defines none.
func DefaultSettings() Settings {
	return Settings{TimeoutMS: DefaultTimeoutMS, FollowRedirects: true, MaxRedirects: DefaultMaxRedirects, Cookies: true}
}

// ItemID implements Item.
func (group *Group) ItemID() ULID { return group.ID }

// ItemName implements Item.
func (group *Group) ItemName() string { return group.Name }

// Modified implements Item.
func (group *Group) Modified() bool { return group.Values.Modified() }

// ItemID implements Item.
func (chain *Chain) ItemID() ULID { return chain.ID }

// ItemName implements Item.
func (chain *Chain) ItemName() string { return chain.Name }

// Modified implements Item.
func (chain *Chain) Modified() bool { return chain.Values.Modified() }

// ItemID implements Item.
func (request *Request) ItemID() ULID { return request.ID }

// ItemName implements Item.
func (request *Request) ItemName() string { return request.Name }

// Modified implements Item.
func (request *Request) Modified() bool { return request.Values.Modified() }
