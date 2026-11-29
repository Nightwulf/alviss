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
}

// DefaultSettings returns the settings used where none are stored.
func DefaultSettings() Settings {
	return Settings{Appearance: AppearanceDark, VaultLockMinutes: DefaultVaultLockMinutes, SecretStore: SecretStoreSystem,
		DisplayLimitMiB: DefaultDisplayLimitMiB, ShowSplash: true}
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
