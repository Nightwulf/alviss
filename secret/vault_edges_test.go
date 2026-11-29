package secret

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

func TestVaultEdges(t *testing.T) {
	ctx := context.Background()

	t.Run("SEC-008/a cancelled master password stops creating and unlocking", func(t *testing.T) {
		_, vault, _ := newTestVault(t)
		if err := vault.Set(ctx, testAddress, Label{}, "x"); !errors.Is(err, ErrCancelled) {
			t.Errorf("Set() error = %v", err)
		}
		_, created, _ := newTestVault(t, "secret")
		created.Set(ctx, testAddress, Label{}, "x")
		created.Lock()
		if err := created.Delete(ctx, testAddress); !errors.Is(err, ErrCancelled) {
			t.Errorf("Delete() error = %v", err)
		}
	})

	t.Run("SEC-015/values are deleted, missing ones are no error", func(t *testing.T) {
		_, vault, _ := newTestVault(t, "secret")
		vault.Set(ctx, testAddress, Label{}, "x")
		other := testAddress
		other.Secret = "01JDX3K7Q4N9V8R2T6W5Y1Z0AZ"
		if err := vault.Delete(ctx, other); err != nil {
			t.Errorf("Delete(missing) = %v", err)
		}
		if err := vault.Delete(ctx, testAddress); err != nil {
			t.Errorf("Delete() = %v", err)
		}
		if _, found, _ := vault.Get(ctx, testAddress); found {
			t.Error("the value is still there")
		}
	})

	t.Run("SEC-007/a vault that cannot be read or is invalid is reported", func(t *testing.T) {
		valid := func(t *testing.T) (string, vaultFile) {
			path, vault, _ := newTestVault(t, "secret")
			vault.Set(ctx, testAddress, Label{}, "x")
			return path, readVault(t, path)
		}
		cases := map[string]func(file *vaultFile){
			"format":     func(file *vaultFile) { file.Format = 9 },
			"parameters": func(file *vaultFile) { file.KDF.Time = 0 },
			"salt":       func(file *vaultFile) { file.KDF.Salt = "!" },
			"nonce":      func(file *vaultFile) { file.Nonce = "!" },
			"ciphertext": func(file *vaultFile) { file.Ciphertext = "!" },
		}
		for name, change := range cases {
			path, file := valid(t)
			change(&file)
			data, _ := json.Marshal(file)
			os.WriteFile(path+VaultSuffix, data, 0o600)
			opened := NewVault(path, (&passwords{answers: []string{"secret"}}).prompt, 0)
			if _, _, err := opened.Get(ctx, testAddress); !errors.Is(err, ErrInvalidVault) {
				t.Errorf("%s: error = %v", name, err)
			}
		}
		path, _ := valid(t)
		os.WriteFile(path+VaultSuffix, []byte("{"), 0o600)
		if _, _, err := NewVault(path, nil, 0).Get(ctx, testAddress); !errors.Is(err, ErrInvalidVault) {
			t.Errorf("JSON: error = %v", err)
		}
		os.Remove(path + VaultSuffix)
		os.Mkdir(path+VaultSuffix, 0o700)
		if _, _, err := NewVault(path, nil, 0).Get(ctx, testAddress); err == nil || errors.Is(err, ErrInvalidVault) {
			t.Errorf("directory: error = %v", err)
		}
	})

	t.Run("SEC-007/decrypted content that is no JSON is reported", func(t *testing.T) {
		key := make([]byte, 32)
		aead, _ := newAEAD(key)
		nonce := make([]byte, vaultNonceLength)
		rand.Read(nonce)
		file := vaultFile{Nonce: base64.StdEncoding.EncodeToString(nonce),
			Ciphertext: base64.StdEncoding.EncodeToString(aead.Seal(nil, nonce, []byte("no json"), []byte(vaultAdditionalData)))}
		if _, err := file.decrypt(key); !errors.Is(err, ErrInvalidVault) {
			t.Errorf("error = %v", err)
		}
		if _, err := file.decrypt([]byte{1}); err == nil {
			t.Error("a key of invalid length was accepted")
		}
	})

	t.Run("SEC-009/changing the period restarts it", func(t *testing.T) {
		_, vault, _ := newTestVault(t, "secret")
		vault.Set(ctx, testAddress, Label{}, "x")
		vault.SetLockAfter(time.Hour)
		vault.SetLockAfter(time.Hour)
		if vault.Locked() || vault.timer == nil {
			t.Error("the vault is locked or has no timer")
		}
		vault.Lock()
	})
}
