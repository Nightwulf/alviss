package secret

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/argon2"
)

// passwords answers prompts with the given passwords in order and then
// cancels. It records the prompts.
type passwords struct {
	answers []string
	prompts []string
}

func TestVault(t *testing.T) {
	t.Run("SEC-005/SEC-007/the vault file follows Appendix C.4", func(t *testing.T) {
		path, vault, _ := newTestVault(t, "master")
		if err := vault.Set(context.Background(), testAddress, Label{}, "hunter2"); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path + VaultSuffix)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(data, []byte("hunter2")) {
			t.Error("the vault file holds the value in plain text")
		}
		var file vaultFile
		if err := json.Unmarshal(data, &file); err != nil {
			t.Fatal(err)
		}
		salt, _ := base64.StdEncoding.DecodeString(file.KDF.Salt)
		if file.Format != 1 || file.Cipher != "aes-256-gcm" || file.KDF.Algorithm != "argon2id" || file.KDF.Time != 3 ||
			file.KDF.MemoryKiB != 65536 || file.KDF.Parallelism != 4 || file.KDF.KeyLength != 32 || len(salt) != 16 {
			t.Errorf("file = %+v", file)
		}
		key := argon2.IDKey([]byte("master"), salt, 3, 65536, 4, 32)
		values, err := file.decrypt(key)
		if err != nil || values[testAddress.String()] != "hunter2" {
			t.Errorf("decrypted = %v, %v", values, err)
		}
		if info, _ := os.Stat(path + VaultSuffix); info.Mode().Perm() != 0o600 {
			t.Errorf("mode = %v", info.Mode().Perm())
		}
	})

	t.Run("SEC-007/every write uses a fresh nonce", func(t *testing.T) {
		path, vault, _ := newTestVault(t, "master")
		nonces := map[string]bool{}
		for _, value := range []string{"a", "a", "b"} {
			if err := vault.Set(context.Background(), testAddress, Label{}, value); err != nil {
				t.Fatal(err)
			}
			nonces[readVault(t, path).Nonce] = true
		}
		if len(nonces) != 3 {
			t.Errorf("nonces = %v", nonces)
		}
	})

	t.Run("SEC-008/a locked vault asks for the master password before resolving", func(t *testing.T) {
		path, vault, answers := newTestVault(t, "master", "master")
		vault.Set(context.Background(), testAddress, Label{}, "hunter2")
		vault.Lock()
		reopened := NewVault(path, answers.prompt, 0)
		value, found, err := reopened.Get(context.Background(), testAddress)
		if err != nil || !found || value != "hunter2" || len(answers.prompts) != 2 || answers.prompts[1] != "unlock" {
			t.Errorf("Get() = %q, %v, %v; prompts %v", value, found, err, answers.prompts)
		}
	})

	t.Run("SEC-007/a wrong master password is reported and never corrupts the vault", func(t *testing.T) {
		path, vault, _ := newTestVault(t, "master")
		vault.Set(context.Background(), testAddress, Label{}, "hunter2")
		before, _ := os.ReadFile(path + VaultSuffix)
		answers := &passwords{answers: []string{"wrong", "master"}}
		reopened := NewVault(path, answers.prompt, 0)
		if err := reopened.Set(context.Background(), testAddress, Label{}, "changed"); err != nil {
			t.Fatal(err)
		}
		if len(answers.prompts) != 2 || answers.prompts[1] != "unlock after a wrong password" {
			t.Errorf("prompts = %v", answers.prompts)
		}
		cancelled := NewVault(path, (&passwords{answers: []string{"wrong"}}).prompt, 0)
		after, _ := os.ReadFile(path + VaultSuffix)
		if _, _, err := cancelled.Get(context.Background(), testAddress); !errors.Is(err, ErrCancelled) {
			t.Errorf("Get() error = %v, want %v", err, ErrCancelled)
		}
		if unchanged, _ := os.ReadFile(path + VaultSuffix); !bytes.Equal(unchanged, after) || bytes.Equal(before, after) {
			t.Error("the vault changed after a wrong password")
		}
	})

	t.Run("SEC-009/the vault locks after the period without use and overwrites the key", func(t *testing.T) {
		_, vault, _ := newTestVault(t, "master")
		vault.SetLockAfter(50 * time.Millisecond)
		vault.Set(context.Background(), testAddress, Label{}, "hunter2")
		vault.mutex.Lock()
		key := vault.key
		vault.mutex.Unlock()
		deadline := time.Now().Add(5 * time.Second)
		for !vault.Locked() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if !vault.Locked() || !bytes.Equal(key, make([]byte, len(key))) {
			t.Errorf("locked = %v, key = %x", vault.Locked(), key)
		}
	})

	t.Run("reading a missing vault neither creates it nor asks", func(t *testing.T) {
		path, vault, answers := newTestVault(t)
		if _, found, err := vault.Get(context.Background(), testAddress); found || err != nil || len(answers.prompts) != 0 {
			t.Errorf("Get() = %v, %v; prompts %v", found, err, answers.prompts)
		}
		if err := vault.Delete(context.Background(), testAddress); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(path + VaultSuffix); !errors.Is(err, os.ErrNotExist) {
			t.Error("the vault was created")
		}
	})
}

func newTestVault(t *testing.T, answers ...string) (string, *Vault, *passwords) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workspace.json")
	prompts := &passwords{answers: answers}
	return path, NewVault(path, prompts.prompt, 0), prompts
}

func readVault(t *testing.T, path string) vaultFile {
	t.Helper()
	data, err := os.ReadFile(path + VaultSuffix)
	if err != nil {
		t.Fatal(err)
	}
	var file vaultFile
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	return file
}

func (answers *passwords) prompt(_ context.Context, create, retry bool) (string, error) {
	switch {
	case create:
		answers.prompts = append(answers.prompts, "create")
	case retry:
		answers.prompts = append(answers.prompts, "unlock after a wrong password")
	default:
		answers.prompts = append(answers.prompts, "unlock")
	}
	if len(answers.answers) == 0 {
		return "", ErrCancelled
	}
	answer := answers.answers[0]
	answers.answers = answers.answers[1:]
	return answer, nil
}
