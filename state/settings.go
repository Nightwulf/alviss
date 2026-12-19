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

	// DefaultHighlightLimitMiB is the default highlighting limit (RSP-003);
	// MaxLimitMiB bounds the sizes.
	DefaultHighlightLimitMiB = 2
	MaxLimitMiB              = 1024
	// DefaultResponseCacheMiB is the default size of retained views (RSP-036).
	DefaultResponseCacheMiB = 32

	// LogLevelDebug also logs the content, masked (PRIV-003).
	LogLevelInfo  = "info"
	LogLevelDebug = "debug"

	// DefaultVaultLockMinutes is the default vault lock period (SEC-009).
	DefaultVaultLockMinutes = 15
	// DefaultDisplayLimitMiB is the default display limit (RSP-023).
	DefaultDisplayLimitMiB = 10

	settingsFileName = "settings.json"
)

// Settings are the preferences of the user.
type Settings struct {
	// Appearance is one of the Appearance constants (PLAT-009).
	Appearance string `json:"appearance"`
	// VaultLockMinutes is the inactivity after which the vault locks (SEC-009).
	VaultLockMinutes int `json:"vault_lock_minutes"`
	// SecretStore is SecretStoreSystem or SecretStoreVault (SEC-004, SEC-005).
	SecretStore string `json:"secret_store"`
	// DisplayLimitMiB is the display limit of the response view (RSP-023).
	DisplayLimitMiB int `json:"display_limit_mib"`
	// ShowSplash tells whether the splash screen is shown (PLAT-013).
	ShowSplash bool `json:"show_splash"`
	// HighlightLimitMiB is the size up to which bodies are highlighted (RSP-003).
	HighlightLimitMiB int `json:"highlight_limit_mib"`
	// ResponseCacheMiB is the total size of retained response views (RSP-036).
	ResponseCacheMiB int `json:"response_cache_mib"`
	// LogLevel is LogLevelInfo or LogLevelDebug (PRIV-003).
	LogLevel string `json:"log_level"`
}

// DefaultSettings returns the settings used where none are stored.
func DefaultSettings() Settings {
	return Settings{Appearance: AppearanceDark, VaultLockMinutes: DefaultVaultLockMinutes, SecretStore: SecretStoreSystem,
		DisplayLimitMiB: DefaultDisplayLimitMiB, ShowSplash: true, LogLevel: LogLevelInfo,
		HighlightLimitMiB: DefaultHighlightLimitMiB, ResponseCacheMiB: DefaultResponseCacheMiB}
}

// Normalized returns the settings with invalid values set to defaults.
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

// LoadSettings reads the settings file, with defaults for missing settings.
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
