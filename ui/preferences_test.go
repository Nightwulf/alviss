package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
)

func TestPreferences(test *testing.T) {
	test.Run("PLAT-009/accepted settings apply without restart and are saved", func(test *testing.T) {
		test.Setenv("XDG_CONFIG_HOME", test.TempDir())
		presenter, screen, path := newOpenPresenter(test)
		presenter.Command(`{"command":"show_preferences"}`)
		var shown state.Settings
		if len(screen.preferences) != 1 || json.Unmarshal([]byte(screen.preferences[0]), &shown) != nil || shown != state.DefaultSettings() {
			test.Fatalf("preferences = %v", screen.preferences)
		}
		before := readFile(test, path)
		presenter.Command(`{"command":"preferences","state":{"appearance":"light","secret_store":"system","vault_lock_minutes":3}}`)
		if len(screen.appearances) != 1 || screen.appearances[0] != "light" {
			test.Errorf("appearances = %v", screen.appearances)
		}
		waitFor(test, func() bool {
			loaded, _ := state.LoadSettings()
			return loaded.Appearance == state.AppearanceLight && loaded.VaultLockMinutes == 3
		})
		if readFile(test, path) != before || strings.Contains(readFile(test, path), "appearance") {
			test.Error("the settings reached the workspace file")
		}
	})

	test.Run("SEC-005/choosing the vault keeps secret values in the vault", func(test *testing.T) {
		test.Setenv("XDG_CONFIG_HOME", test.TempDir())
		presenter, _, _ := newOpenPresenter(test)
		presenter.stores = presenter.settingsStore
		presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"vault","vault_lock_minutes":15}}`)
		if _, ok := presenter.store.(*secret.Vault); !ok {
			test.Errorf("store = %T, want the vault", presenter.store)
		}
		presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"vault","vault_lock_minutes":1}}`)
		if presenter.settings.VaultLockMinutes != 1 {
			test.Errorf("settings = %+v", presenter.settings)
		}
		waitFor(test, func() bool {
			loaded, _ := state.LoadSettings()
			return loaded.SecretStore == state.SecretStoreVault && loaded.VaultLockMinutes == 1
		})
	})
}
