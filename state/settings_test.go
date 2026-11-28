package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettings(test *testing.T) {
	test.Run("PLAT-009/settings survive a restart in the configuration directory", func(test *testing.T) {
		base := test.TempDir()
		test.Setenv("HOME", base)
		test.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
		if loaded, err := LoadSettings(); err != nil || loaded != DefaultSettings() {
			test.Fatalf("LoadSettings() without file = %+v, %v", loaded, err)
		}
		saved := Settings{Appearance: AppearanceSystem, VaultLockMinutes: 5, SecretStore: SecretStoreVault}
		if err := SaveSettings(saved); err != nil {
			test.Fatal(err)
		}
		if loaded, err := LoadSettings(); err != nil || loaded != saved {
			test.Errorf("LoadSettings() = %+v, %v, want %+v", loaded, err, saved)
		}
		if info, err := os.Stat(filepath.Join(base, "config", "alviss", "settings.json")); err != nil || info.Mode().Perm() != 0o600 {
			test.Errorf("settings file: %v", err)
		}
	})

	test.Run("PLAT-008/the default appearance is dark", func(test *testing.T) {
		if defaults := DefaultSettings(); defaults.Appearance != AppearanceDark || defaults.VaultLockMinutes != 15 || defaults.SecretStore != SecretStoreSystem {
			test.Errorf("defaults = %+v", defaults)
		}
	})

	test.Run("invalid values take their defaults", func(test *testing.T) {
		normalized := Settings{Appearance: "purple", VaultLockMinutes: -1, SecretStore: "cloud"}.Normalized()
		if normalized != DefaultSettings() {
			test.Errorf("Normalized() = %+v", normalized)
		}
	})
}
