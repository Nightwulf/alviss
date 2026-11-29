package secret

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"testing"

	"nightwulf.org/alviss/dbus"
)

// fakeService implements the Secret Service API in memory for tests,
// including encrypted sessions and prompts.
type fakeService struct {
	supportDH bool
	locked    bool
	dismiss   bool
	key       []byte
	items     map[dbus.ObjectPath]fakeItem
	prompts   int
	completed chan []any
	calls     []string
	itemCount int
	// failures and replies replace the answer to a method; subscribeErr
	// makes subscribing fail.
	failures     map[string]error
	replies      map[string][]any
	subscribeErr error
}

type fakeItem struct {
	label      string
	attributes map[string]string
	value      []byte
}

func TestSecretService(t *testing.T) {
	for _, supportDH := range []bool{true, false} {
		t.Run(fmt.Sprintf("SEC-004/values are stored, read and deleted with Diffie-Hellman %v", supportDH), func(t *testing.T) {
			fake, service := newFakeSecretService(supportDH)
			ctx := context.Background()
			label := Label{Workspace: "Work", API: "Shop", Environment: "staging", Secret: "password"}
			if err := service.Set(ctx, testAddress, label, "hunter2 ünï"); err != nil {
				t.Fatal(err)
			}
			if (fake.key != nil) != supportDH {
				t.Errorf("session key negotiated = %v, want %v", fake.key != nil, supportDH)
			}
			for _, item := range fake.items {
				if item.label != "Alviss: Work/Shop/staging/password" || item.attributes["application"] != "alviss" ||
					item.attributes["workspace"] != string(testAddress.Workspace) || item.attributes["api"] != string(testAddress.API) ||
					item.attributes["environment"] != string(testAddress.Environment) || item.attributes["secret"] != string(testAddress.Secret) {
					t.Errorf("item = %+v", item)
				}
			}
			value, found, err := service.Get(ctx, testAddress)
			if err != nil || !found || value != "hunter2 ünï" {
				t.Errorf("Get() = %q, %v, %v", value, found, err)
			}
			other := testAddress
			other.Environment = "01JDX3K7Q4N9V8R2T6W5Y1Z0AG"
			if _, found, _ := service.Get(ctx, other); found {
				t.Error("a value of another environment was found")
			}
			if err := service.Delete(ctx, testAddress); err != nil || len(fake.items) != 0 {
				t.Errorf("Delete() = %v, items = %d", err, len(fake.items))
			}
		})
	}

	t.Run("SEC-004/a locked collection is unlocked through the system prompt", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		ctx := context.Background()
		service.Set(ctx, testAddress, Label{}, "hunter2")
		fake.locked = true
		value, found, err := service.Get(ctx, testAddress)
		if err != nil || !found || value != "hunter2" || fake.prompts != 1 {
			t.Errorf("Get() = %q, %v, %v; prompts %d", value, found, err, fake.prompts)
		}
	})

	t.Run("SEC-004/a dismissed prompt cancels", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		ctx := context.Background()
		service.Set(ctx, testAddress, Label{}, "hunter2")
		fake.locked, fake.dismiss = true, true
		if _, _, err := service.Get(ctx, testAddress); !errors.Is(err, ErrCancelled) {
			t.Errorf("Get() error = %v, want %v", err, ErrCancelled)
		}
	})

	t.Run("the session key follows the Secret Service specification", func(t *testing.T) {
		private := big.NewInt(12345)
		peer := new(big.Int).Exp(big.NewInt(2), big.NewInt(67890), dhPrime)
		key, err := sessionKey(private, peer)
		other, _ := sessionKey(big.NewInt(67890), new(big.Int).Exp(big.NewInt(2), private, dhPrime))
		if err != nil || len(key) != 16 || !bytes.Equal(key, other) {
			t.Errorf("keys = %x, %x, %v", key, other, err)
		}
		if _, err := sessionKey(private, big.NewInt(1)); err == nil {
			t.Error("an invalid public key was accepted")
		}
	})
}

func newFakeSecretService(supportDH bool) (*fakeService, *SecretService) {
	fake := &fakeService{supportDH: supportDH, items: map[dbus.ObjectPath]fakeItem{}, completed: make(chan []any, 1),
		failures: map[string]error{}, replies: map[string][]any{}}
	return fake, &SecretService{connect: func() (bus, error) { return fake, nil }}
}

// Call implements bus.
func (fake *fakeService) Call(_ context.Context, _ string, path dbus.ObjectPath, iface, member string, args ...any) ([]any, error) {
	fake.calls = append(fake.calls, member)
	if err := fake.failures[member]; err != nil {
		return nil, err
	}
	if reply, ok := fake.replies[member]; ok {
		return reply, nil
	}
	switch member {
	case "Ping":
		return nil, nil
	case "OpenSession":
		if args[0] == algorithmPlain {
			fake.key = nil
			return []any{dbus.Variant{Signature: "s", Value: ""}, dbus.ObjectPath("/session/plain")}, nil
		}
		if !fake.supportDH {
			return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.NotSupported", Message: "unsupported"}
		}
		private, _ := rand.Int(rand.Reader, dhPrime)
		public := new(big.Int).Exp(big.NewInt(2), private, dhPrime)
		peer := new(big.Int).SetBytes(args[1].(dbus.Variant).Value.([]byte))
		fake.key, _ = sessionKey(private, peer)
		return []any{dbus.Variant{Signature: "ay", Value: public.Bytes()}, dbus.ObjectPath("/session/dh")}, nil
	case "SearchItems":
		wanted := args[0].(map[string]string)
		unlocked, locked := []any{}, []any{}
		for path, item := range fake.items {
			if matches(item.attributes, wanted) {
				if fake.locked {
					locked = append(locked, path)
				} else {
					unlocked = append(unlocked, path)
				}
			}
		}
		return []any{unlocked, locked}, nil
	case "Unlock":
		if !fake.locked {
			return []any{toAny(args[0].([]dbus.ObjectPath)), dbus.ObjectPath("/")}, nil
		}
		return []any{[]any{}, dbus.ObjectPath("/prompt/1")}, nil
	case "Prompt":
		fake.prompts++
		if fake.dismiss {
			fake.completed <- []any{true, dbus.Variant{Signature: "s", Value: ""}}
		} else {
			fake.locked = false
			unlocked := []any{}
			for itemPath := range fake.items {
				unlocked = append(unlocked, itemPath)
			}
			fake.completed <- []any{false, dbus.Variant{Signature: "ao", Value: unlocked}}
		}
		return nil, nil
	case "GetSecrets":
		item := args[0].([]dbus.ObjectPath)[0]
		iv, value := fake.encrypt(fake.items[item].value)
		return []any{map[any]any{item: dbus.Struct{args[1], iv, value, contentType}}}, nil
	case "ReadAlias":
		return []any{dbus.ObjectPath("/collection/default")}, nil
	case "CreateItem":
		properties := args[0].(map[string]dbus.Variant)
		secret := args[1].(dbus.Struct)
		attributes := properties[propertyAttributes].Value.(map[string]string)
		for itemPath, item := range fake.items {
			if matches(item.attributes, attributes) {
				delete(fake.items, itemPath)
			}
		}
		fake.itemCount++
		itemPath := dbus.ObjectPath(fmt.Sprintf("/collection/default/%d", fake.itemCount))
		fake.items[itemPath] = fakeItem{label: properties[propertyLabel].Value.(string), attributes: attributes,
			value: fake.decrypt(secret[1].([]byte), secret[2].([]byte))}
		return []any{itemPath, dbus.ObjectPath("/")}, nil
	case "Delete":
		delete(fake.items, path)
		return []any{dbus.ObjectPath("/")}, nil
	}
	return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.UnknownMethod", Message: iface + "." + member}
}

// Subscribe implements bus.
func (fake *fakeService) Subscribe(context.Context, dbus.ObjectPath, string, string) (<-chan []any, func(), error) {
	if fake.subscribeErr != nil {
		return nil, nil, fake.subscribeErr
	}
	return fake.completed, func() {}, nil
}

// Close implements bus.
func (fake *fakeService) Close() error { return nil }

func (fake *fakeService) encrypt(plaintext []byte) ([]byte, []byte) {
	if fake.key == nil {
		return []byte{}, plaintext
	}
	block, _ := aes.NewCipher(fake.key)
	iv := make([]byte, aes.BlockSize)
	rand.Read(iv)
	padding := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append(append([]byte{}, plaintext...), bytes.Repeat([]byte{byte(padding)}, padding)...)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(padded, padded)
	return iv, padded
}

func (fake *fakeService) decrypt(iv, value []byte) []byte {
	if fake.key == nil {
		return value
	}
	block, _ := aes.NewCipher(fake.key)
	plaintext := make([]byte, len(value))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plaintext, value)
	return plaintext[:len(plaintext)-int(plaintext[len(plaintext)-1])]
}

func matches(attributes, wanted map[string]string) bool {
	for key, value := range wanted {
		if attributes[key] != value {
			return false
		}
	}
	return true
}

func toAny(paths []dbus.ObjectPath) []any {
	result := make([]any, len(paths))
	for idx, path := range paths {
		result[idx] = path
	}
	return result
}
