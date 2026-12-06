package ui

import (
	"net/http/cookiejar"
	"strings"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
)

// jarKey identifies the cookie jar of an API in an environment (HTTP-016).
type jarKey struct {
	api, environment model.ULID
}

// settingsState is the settings of an API as shown and edited in the API
// editor (HTTP-010, HTTP-011, HTTP-015, HTTP-017).
type settingsState struct {
	TimeoutMS       int    `json:"timeout_ms"`
	FollowRedirects bool   `json:"follow_redirects"`
	MaxRedirects    int    `json:"max_redirects"`
	Cookies         bool   `json:"cookies"`
	Proxy           string `json:"proxy"`
}

// tlsState is the TLS settings of an environment as shown and edited in the
// API editor (HTTP-012 to HTTP-014). Own reports whether the environment
// defines them; otherwise those of the base environment apply.
type tlsState struct {
	Own               bool     `json:"own,omitempty"`
	Verify            bool     `json:"verify"`
	CAFiles           []string `json:"ca_files"`
	CertFile          string   `json:"cert_file"`
	KeyFile           string   `json:"key_file"`
	KeyPasswordSecret string   `json:"key_password_secret"`
}

// cookieJar returns the cookie jar of api in environment, or nil if cookie
// handling is disabled for api (HTTP-016, HTTP-017).
func (presenter *Presenter) cookieJar(api *model.API, environment *model.Environment) *cookiejar.Jar {
	if !api.Values.Working().Settings.Cookies {
		return nil
	}
	key := jarKey{api: api.ID, environment: environment.ID}
	jar := presenter.jars[key]
	if jar == nil {
		jar, _ = cookiejar.New(nil)
		presenter.jars[key] = jar
	}
	return jar
}

// clearCookies discards the cookies of the API id in its active environment
// (HTTP-018).
func (presenter *Presenter) clearCookies(id model.ULID) {
	if presenter.workspace == nil {
		return
	}
	api := presenter.workspace.API(id)
	if api == nil {
		return
	}
	environment := presenter.activeEnvironment(api)
	delete(presenter.jars, jarKey{api: api.ID, environment: environment.ID})
	presenter.screen.ShowMessage(i18n.Tr("The cookies of the API %1 in %2 were discarded.", api.Name, resolve.EnvironmentLabel(api, environment)))
}

func toSettingsState(settings model.Settings) settingsState {
	return settingsState{TimeoutMS: settings.TimeoutMS, FollowRedirects: settings.FollowRedirects, MaxRedirects: settings.MaxRedirects,
		Cookies: settings.Cookies, Proxy: settings.Proxy}
}

// applySettings converts edited settings; negative numbers count as zero.
func applySettingsState(state settingsState) model.Settings {
	return model.Settings{TimeoutMS: max(state.TimeoutMS, 0), FollowRedirects: state.FollowRedirects, MaxRedirects: max(state.MaxRedirects, 0),
		Cookies: state.Cookies, Proxy: strings.TrimSpace(state.Proxy)}
}

func toTLSState(settings *model.TLS) tlsState {
	if settings == nil {
		return tlsState{Verify: true, CAFiles: []string{}}
	}
	state := tlsState{Own: true, Verify: settings.Verify, CAFiles: append([]string{}, settings.CAFiles...)}
	if certificate := settings.ClientCert; certificate != nil {
		state.CertFile, state.KeyFile = certificate.CertFile, certificate.KeyFile
		if certificate.KeyPasswordSecret != nil {
			state.KeyPasswordSecret = string(certificate.KeyPasswordSecret.ID)
		}
	}
	return state
}

// applyTLSState converts edited TLS settings. Settings that change nothing
// are stored as none, so that the base environment applies.
func applyTLSState(state tlsState, api *model.API) *model.TLS {
	settings := &model.TLS{Verify: state.Verify}
	for _, path := range state.CAFiles {
		if path = strings.TrimSpace(path); path != "" {
			settings.CAFiles = append(settings.CAFiles, path)
		}
	}
	certFile, keyFile := strings.TrimSpace(state.CertFile), strings.TrimSpace(state.KeyFile)
	if certFile != "" || keyFile != "" {
		settings.ClientCert = &model.ClientCertificate{CertFile: certFile, KeyFile: keyFile}
		for _, declaration := range api.Secrets {
			if string(declaration.ID) == state.KeyPasswordSecret {
				settings.ClientCert.KeyPasswordSecret = &model.Reference{Name: declaration.Name, ID: declaration.ID}
			}
		}
	}
	if settings.Verify && len(settings.CAFiles) == 0 && settings.ClientCert == nil {
		return nil
	}
	return settings
}

// insecure reports whether TLS verification is disabled in the active
// environment of api (HTTP-013).
func (presenter *Presenter) insecure(api *model.API) bool {
	settings := resolve.EffectiveTLS(api, presenter.activeEnvironment(api))
	return settings != nil && !settings.Verify
}
