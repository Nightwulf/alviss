package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/state"
)

func TestPreferences(t *testing.T) {
	t.Run("PLAT-009/accepted settings apply without restart and are saved", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		presenter, screen, path := newOpenPresenter(t)
		presenter.Command(`{"command":"show_preferences"}`)
		var shown state.Settings
		if len(screen.preferences) != 1 || json.Unmarshal([]byte(screen.preferences[0]), &shown) != nil || shown != state.DefaultSettings() {
			t.Fatalf("preferences = %v", screen.preferences)
		}
		before := readFile(t, path)
		presenter.Command(`{"command":"preferences","state":{"appearance":"light","secret_store":"system","vault_lock_minutes":3}}`)
		if len(screen.appearances) != 1 || screen.appearances[0] != "light" {
			t.Errorf("appearances = %v", screen.appearances)
		}
		// RSP-003: the size limit of highlighting applies at once.
		presenter.Command(`{"command":"preferences","state":{"appearance":"light","secret_store":"system","vault_lock_minutes":3,"highlight_limit_mib":5}}`)
		if limits := screen.highlightLimits; len(limits) != 2 || limits[0] != 2<<20 || limits[1] != 5<<20 {
			t.Errorf("highlight limits = %v", limits)
		}
		waitFor(t, func() bool {
			loaded, _ := state.LoadSettings()
			return loaded.Appearance == state.AppearanceLight && loaded.VaultLockMinutes == 3
		})
		if readFile(t, path) != before || strings.Contains(readFile(t, path), "appearance") {
			t.Error("the settings reached the workspace file")
		}
	})

	t.Run("SEC-005/choosing the vault keeps secret values in the vault", func(t *testing.T) {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		presenter, _, _ := newOpenPresenter(t)
		presenter.stores = presenter.settingsStore
		presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"vault","vault_lock_minutes":15}}`)
		if _, ok := presenter.store.(*secret.Vault); !ok {
			t.Errorf("store = %T, want the vault", presenter.store)
		}
		presenter.Command(`{"command":"preferences","state":{"appearance":"dark","secret_store":"vault","vault_lock_minutes":1}}`)
		if presenter.settings.VaultLockMinutes != 1 {
			t.Errorf("settings = %+v", presenter.settings)
		}
		waitFor(t, func() bool {
			loaded, _ := state.LoadSettings()
			return loaded.SecretStore == state.SecretStoreVault && loaded.VaultLockMinutes == 1
		})
	})
}
