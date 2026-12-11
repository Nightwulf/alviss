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
		saved := Settings{Appearance: AppearanceSystem, VaultLockMinutes: 5, SecretStore: SecretStoreVault, DisplayLimitMiB: 20, ShowSplash: false, LogLevel: LogLevelDebug, HighlightLimitMiB: 5, ResponseCacheMiB: 64}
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

	t.Run("PLAT-008/RSP-023/PLAT-013/the default appearance is dark, the display limit 10 MiB and the splash screen shown", func(t *testing.T) {
		if defaults := DefaultSettings(); defaults.Appearance != AppearanceDark || defaults.VaultLockMinutes != 15 || defaults.SecretStore != SecretStoreSystem ||
			defaults.DisplayLimitMiB != 10 || !defaults.ShowSplash {
			t.Errorf("defaults = %+v", defaults)
		}
	})

	t.Run("invalid values take their defaults", func(t *testing.T) {
		normalized := Settings{Appearance: "purple", VaultLockMinutes: -1, SecretStore: "cloud", DisplayLimitMiB: -3, ShowSplash: true}.Normalized()
		if normalized != DefaultSettings() {
			t.Errorf("Normalized() = %+v", normalized)
		}
	})

	t.Run("RSP-036/the size of kept responses lies between 1 and 1024 MiB, by default 32 MiB", func(t *testing.T) {
		for limit, want := range map[int]int{1: 1, 1024: 1024, 0: 32, -1: 32, 1025: 32} {
			if got := (Settings{ResponseCacheMiB: limit}).Normalized().ResponseCacheMiB; got != want {
				t.Errorf("Normalized(%d) = %d, want %d", limit, got, want)
			}
		}
	})

	t.Run("RSP-003/the size limit of highlighting lies between 1 and 1024 MiB", func(t *testing.T) {
		for limit, want := range map[int]int{1: 1, 1024: 1024, 0: 2, -1: 2, 1025: 2} {
			if got := (Settings{HighlightLimitMiB: limit}).Normalized().HighlightLimitMiB; got != want {
				t.Errorf("Normalized(%d) = %d, want %d", limit, got, want)
			}
		}
	})
}

func TestSplashSetting(t *testing.T) {
	t.Run("PLAT-013/a settings file without the splash setting shows the splash screen", func(t *testing.T) {
		directory := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", directory)
		os.MkdirAll(filepath.Join(directory, "alviss"), 0o700)
		os.WriteFile(filepath.Join(directory, "alviss", settingsFileName), []byte(`{"appearance":"light"}`), 0o600)
		if settings, err := LoadSettings(); err != nil || !settings.ShowSplash {
			t.Errorf("LoadSettings() = %+v, %v", settings, err)
		}
	})

	t.Run("PLAT-013/a disabled splash screen stays disabled", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		SaveSettings(Settings{ShowSplash: false})
		if settings, _ := LoadSettings(); settings.ShowSplash {
			t.Errorf("settings = %+v", settings)
		}
	})
}
