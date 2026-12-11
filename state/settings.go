package state

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"nightwulf.org/alviss/store"
)

// Values of the settings.
const (
	AppearanceLight  = "light"
	AppearanceDark   = "dark"
	AppearanceSystem = "system"

	SecretStoreSystem = "system"
	SecretStoreVault  = "vault"

	// DefaultHighlightLimitMiB is the default size in MiB up to which the
	// response view highlights a body (RSP-003); MaxLimitMiB bounds the sizes
	// that can be set.
	DefaultHighlightLimitMiB = 2
	MaxLimitMiB              = 1024
	// DefaultResponseCacheMiB is the default total size in MiB of the
	// displayed text of the responses whose views are kept (RSP-036).
	DefaultResponseCacheMiB = 32

	// LogLevelInfo logs method, status and duration of each request;
	// LogLevelDebug also its content, masked (PRIV-003).
	LogLevelInfo  = "info"
	LogLevelDebug = "debug"

	// DefaultVaultLockMinutes is the default period of inactivity after which
	// the vault locks (SEC-009).
	DefaultVaultLockMinutes = 15
	// DefaultDisplayLimitMiB is the default size above which the response
	// view shows only the beginning of a body (RSP-023).
	DefaultDisplayLimitMiB = 10

	settingsFileName = "settings.json"
)

// Settings are the preferences of the user, kept in the configuration
// directory.
type Settings struct {
	// Appearance is AppearanceLight, AppearanceDark or AppearanceSystem
	// (PLAT-009).
	Appearance string `json:"appearance"`
	// VaultLockMinutes is the period of inactivity after which the vault
	// locks (SEC-009).
	VaultLockMinutes int `json:"vault_lock_minutes"`
	// SecretStore is SecretStoreSystem or SecretStoreVault (SEC-004,
	// SEC-005).
	SecretStore string `json:"secret_store"`
	// DisplayLimitMiB is the size in MiB above which the response view
	// shows only the beginning of a body (RSP-023).
	DisplayLimitMiB int `json:"display_limit_mib"`
	// ShowSplash tells whether the splash screen is shown at start
	// (PLAT-013).
	ShowSplash bool `json:"show_splash"`
	// HighlightLimitMiB is the size in MiB up to which the response view
	// highlights the syntax of a body; larger bodies are shown without
	// highlighting, so that slower computers stay responsive (RSP-003).
	HighlightLimitMiB int `json:"highlight_limit_mib"`
	// ResponseCacheMiB is the total size in MiB of the displayed text of the
	// responses shown before whose views are kept, so that they are shown
	// again at once (RSP-036).
	ResponseCacheMiB int `json:"response_cache_mib"`
	// LogLevel is LogLevelInfo or LogLevelDebug, which writes request and
	// response content, masked, to the log file (PRIV-003).
	LogLevel string `json:"log_level"`
}

// DefaultSettings returns the settings used where none are stored.
func DefaultSettings() Settings {
	return Settings{Appearance: AppearanceDark, VaultLockMinutes: DefaultVaultLockMinutes, SecretStore: SecretStoreSystem,
		DisplayLimitMiB: DefaultDisplayLimitMiB, ShowSplash: true, LogLevel: LogLevelInfo,
		HighlightLimitMiB: DefaultHighlightLimitMiB, ResponseCacheMiB: DefaultResponseCacheMiB}
}

// Normalized returns the settings with invalid values replaced by their
// defaults.
func (settings Settings) Normalized() Settings {
	defaults := DefaultSettings()
	switch settings.Appearance {
	case AppearanceLight, AppearanceDark, AppearanceSystem:
	default:
		settings.Appearance = defaults.Appearance
	}
	if settings.VaultLockMinutes <= 0 {
		settings.VaultLockMinutes = defaults.VaultLockMinutes
	}
	if settings.DisplayLimitMiB <= 0 {
		settings.DisplayLimitMiB = defaults.DisplayLimitMiB
	}
	switch settings.SecretStore {
	case SecretStoreSystem, SecretStoreVault:
	default:
		settings.SecretStore = defaults.SecretStore
	}
	if settings.HighlightLimitMiB <= 0 || settings.HighlightLimitMiB > MaxLimitMiB {
		settings.HighlightLimitMiB = defaults.HighlightLimitMiB
	}
	if settings.ResponseCacheMiB <= 0 || settings.ResponseCacheMiB > MaxLimitMiB {
		settings.ResponseCacheMiB = defaults.ResponseCacheMiB
	}
	if settings.LogLevel != LogLevelDebug {
		settings.LogLevel = LogLevelInfo
	}
	return settings
}

// LoadSettings reads the settings file. Missing settings take their default
// values.
func LoadSettings() (Settings, error) {
	directory, err := ConfigDir()
	if err != nil {
		return DefaultSettings(), err
	}
	path := filepath.Join(directory, settingsFileName)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return DefaultSettings(), nil
	}
	if err != nil {
		return DefaultSettings(), err
	}
	settings := DefaultSettings()
	if err := json.Unmarshal(data, &settings); err != nil {
		return DefaultSettings(), fmt.Errorf("settings file %s: %w", path, err)
	}
	return settings.Normalized(), nil
}

// SaveSettings writes the settings file.
func SaveSettings(settings Settings) error {
	directory, err := ConfigDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(settings.Normalized(), "", "  ")
	if err != nil {
		// not testable: Settings holds only plain data, whose encoding
		// cannot fail.
		return err
	}
	return store.WriteFile(filepath.Join(directory, settingsFileName), append(data, '\n'), 0o600)
}
