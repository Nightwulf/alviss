package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettings(t *testing.T) {
	t.Run("PLAT-009/settings survive a restart in the configuration directory", func(t *testing.T) {
		base := t.TempDir()
		t.Setenv("HOME", base)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "config"))
		if loaded, err := LoadSettings(); err != nil || loaded != DefaultSettings() {
			t.Fatalf("LoadSettings() without file = %+v, %v", loaded, err)
		}
		saved := Settings{Appearance: AppearanceSystem, VaultLockMinutes: 5, SecretStore: SecretStoreVault, DisplayLimitMiB: 20}
		if err := SaveSettings(saved); err != nil {
			t.Fatal(err)
		}
		if loaded, err := LoadSettings(); err != nil || loaded != saved {
			t.Errorf("LoadSettings() = %+v, %v, want %+v", loaded, err, saved)
		}
		if info, err := os.Stat(filepath.Join(base, "config", "alviss", "settings.json")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("settings file: %v", err)
		}
	})

	t.Run("PLAT-008/RSP-023/the default appearance is dark and the display limit 10 MiB", func(t *testing.T) {
		if defaults := DefaultSettings(); defaults.Appearance != AppearanceDark || defaults.VaultLockMinutes != 15 || defaults.SecretStore != SecretStoreSystem ||
			defaults.DisplayLimitMiB != 10 {
			t.Errorf("defaults = %+v", defaults)
		}
	})

	t.Run("invalid values take their defaults", func(t *testing.T) {
		normalized := Settings{Appearance: "purple", VaultLockMinutes: -1, SecretStore: "cloud", DisplayLimitMiB: -3}.Normalized()
		if normalized != DefaultSettings() {
			t.Errorf("Normalized() = %+v", normalized)
		}
	})
}
