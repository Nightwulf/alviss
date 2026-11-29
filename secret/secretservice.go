package secret

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/big"
	"sync"

	"nightwulf.org/alviss/dbus"
)

// Names of the Secret Service API.
const (
	serviceName         = "org.freedesktop.secrets"
	servicePath         = dbus.ObjectPath("/org/freedesktop/secrets")
	serviceInterface    = "org.freedesktop.Secret.Service"
	collectionInterface = "org.freedesktop.Secret.Collection"
	itemInterface       = "org.freedesktop.Secret.Item"
	promptInterface     = "org.freedesktop.Secret.Prompt"
	propertyLabel       = "org.freedesktop.Secret.Item.Label"
	propertyAttributes  = "org.freedesktop.Secret.Item.Attributes"
	collectionLabel     = "org.freedesktop.Secret.Collection.Label"
	noPrompt            = dbus.ObjectPath("/")
	defaultAlias        = "default"

	algorithmDH    = "dh-ietf1024-sha256-aes128-cbc-pkcs7"
	algorithmPlain = "plain"
	contentType    = "text/plain; charset=utf8"
	applicationTag = "alviss"
)

// Error messages of the Secret Service client.
const (
	errorUnreachable   = "the Secret Service cannot be reached: %w"
	errorInvalidSecret = "the Secret Service returned an invalid secret"
)

// dhPrime is the 1024-bit MODP group of RFC 2409, section 6.2, used by the
// Secret Service API with generator 2.
var dhPrime, _ = new(big.Int).SetString(
	"FFFFFFFFFFFFFFFFC90FDAA22168C234C4C6628B80DC1CD129024E088A67CC74020BBEA63B139B22514A08798E3404DD"+
		"EF9519B3CD3A431B302B0A6DF25F14374FE1356D6D51C245E485B576625E7EC6F44C42E9A637ED6B0BFF5CB6F406B7ED"+
		"EE386BFB5A899FA5AE9F24117C4B1FE649286651ECE65381FFFFFFFFFFFFFFFF", 16)

// bus is the part of a D-Bus connection the Secret Service backend uses.
type bus interface {
	Call(ctx context.Context, destination string, path dbus.ObjectPath, iface, member string, args ...any) ([]any, error)
	// Subscribe returns the bodies of the signal member of iface sent by the
	// object path and a function ending the subscription.
	Subscribe(ctx context.Context, path dbus.ObjectPath, iface, member string) (<-chan []any, func(), error)
	Close() error
}

// SecretService keeps secret values in the Secret Service of the desktop,
// such as KWallet or GNOME Keyring (SEC-004, SPECS Appendix C.2). It is safe
// for concurrent use.
type SecretService struct {
	connect func() (bus, error)

	mutex   sync.Mutex
	conn    bus
	session dbus.ObjectPath
	// key encrypts secrets in a session negotiated with Diffie-Hellman; it is
	// nil in a plain session.
	key []byte
}

// sessionBus adapts a dbus.Conn to bus.
type sessionBus struct {
	*dbus.Conn
}

// NewSecretService returns a backend that connects to the Secret Service on
// the session bus when it is first used.
func NewSecretService() *SecretService {
	return &SecretService{connect: func() (bus, error) {
		conn, err := dbus.SessionBus()
		if err != nil {
			return nil, err
		}
		return sessionBus{conn}, nil
	}}
}

// Check reports whether the Secret Service can be reached.
func (service *SecretService) Check(ctx context.Context) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	return service.open(ctx)
}

// Get implements Store.
func (service *SecretService) Get(ctx context.Context, address Address) (string, bool, error) {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if err := service.open(ctx); err != nil {
		return "", false, err
	}
	items, err := service.search(ctx, address)
	if err != nil || len(items) == 0 {
		return "", false, err
	}
	reply, err := service.conn.Call(ctx, serviceName, servicePath, serviceInterface, "GetSecrets", items[:1], service.session)
	if err != nil {
		return "", false, err
	}
	secrets, _ := reply[0].(map[any]any)
	encoded, ok := secrets[items[0]].(dbus.Struct)
	if !ok || len(encoded) != 4 {
		return "", false, errors.New("the Secret Service returned no secret")
	}
	parameters, _ := encoded[1].([]byte)
	value, _ := encoded[2].([]byte)
	plaintext, err := service.decrypt(parameters, value)
	if err != nil {
		return "", false, err
	}
	return string(plaintext), true, nil
}

// Set implements Store.
func (service *SecretService) Set(ctx context.Context, address Address, label Label, value string) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if err := service.open(ctx); err != nil {
		return err
	}
	collection, err := service.collection(ctx)
	if err != nil {
		return err
	}
	parameters, encrypted, err := service.encrypt([]byte(value))
	if err != nil {
		return err
	}
	properties := map[string]dbus.Variant{
		propertyLabel:      {Signature: "s", Value: label.String()},
		propertyAttributes: {Signature: "a{ss}", Value: attributes(address)},
	}
	secret := dbus.Struct{service.session, parameters, encrypted, contentType}
	reply, err := service.conn.Call(ctx, serviceName, collection, collectionInterface, "CreateItem", properties, secret, true)
	if err != nil {
		return err
	}
	_, err = service.prompt(ctx, reply[1])
	return err
}

// Delete implements Store.
func (service *SecretService) Delete(ctx context.Context, address Address) error {
	service.mutex.Lock()
	defer service.mutex.Unlock()
	if err := service.open(ctx); err != nil {
		return err
	}
	items, err := service.search(ctx, address)
	if err != nil {
		return err
	}
	for _, item := range items {
		reply, err := service.conn.Call(ctx, serviceName, item, itemInterface, "Delete")
		if err != nil {
			return err
		}
		if _, err := service.prompt(ctx, reply[0]); err != nil {
			return err
		}
	}
	return nil
}

// open connects to the bus and opens a session, preferring an encrypted one.
func (service *SecretService) open(ctx context.Context) error {
	if service.conn != nil {
		if _, err := service.conn.Call(ctx, serviceName, servicePath, "org.freedesktop.DBus.Peer", "Ping"); err == nil {
			return nil
		}
		service.conn.Close()
		service.conn = nil
	}
	conn, err := service.connect()
	if err != nil {
		return fmt.Errorf(errorUnreachable, err)
	}
	private, err := rand.Int(rand.Reader, new(big.Int).Sub(dhPrime, big.NewInt(2)))
	if err != nil {
		// not testable: crypto/rand does not fail on supported systems.
		conn.Close()
		return err
	}
	private.Add(private, big.NewInt(1))
	public := new(big.Int).Exp(big.NewInt(2), private, dhPrime)
	reply, err := conn.Call(ctx, serviceName, servicePath, serviceInterface, "OpenSession", algorithmDH, dbus.Variant{Signature: "ay", Value: public.Bytes()})
	var key []byte
	if err == nil {
		output, _ := reply[0].(dbus.Variant)
		peer, ok := output.Value.([]byte)
		if !ok {
			conn.Close()
			return errors.New("the Secret Service returned no public key")
		}
		key, err = sessionKey(private, new(big.Int).SetBytes(peer))
	} else {
		var unsupported *dbus.Error
		if !errors.As(err, &unsupported) || unsupported.Name != "org.freedesktop.DBus.Error.NotSupported" {
			conn.Close()
			return fmt.Errorf(errorUnreachable, err)
		}
		reply, err = conn.Call(ctx, serviceName, servicePath, serviceInterface, "OpenSession", algorithmPlain, dbus.Variant{Signature: "s", Value: ""})
	}
	if err != nil {
		conn.Close()
		return fmt.Errorf(errorUnreachable, err)
	}
	session, ok := reply[1].(dbus.ObjectPath)
	if !ok {
		conn.Close()
		return errors.New("the Secret Service returned no session")
	}
	service.conn, service.session, service.key = conn, session, key
	return nil
}

// search returns the unlocked items holding the value at address, unlocking
// locked ones through the system prompt.
func (service *SecretService) search(ctx context.Context, address Address) ([]dbus.ObjectPath, error) {
	reply, err := service.conn.Call(ctx, serviceName, servicePath, serviceInterface, "SearchItems", attributes(address))
	if err != nil {
		return nil, err
	}
	items := objectPaths(reply[0])
	if locked := objectPaths(reply[1]); len(locked) > 0 {
		unlocked, err := service.unlock(ctx, locked)
		if err != nil {
			return nil, err
		}
		items = append(items, unlocked...)
	}
	return items, nil
}

// collection returns the default collection, creating and unlocking it if
// necessary.
func (service *SecretService) collection(ctx context.Context) (dbus.ObjectPath, error) {
	reply, err := service.conn.Call(ctx, serviceName, servicePath, serviceInterface, "ReadAlias", defaultAlias)
	if err != nil {
		return "", err
	}
	collection, _ := reply[0].(dbus.ObjectPath)
	if collection == noPrompt || collection == "" {
		properties := map[string]dbus.Variant{collectionLabel: {Signature: "s", Value: "Default"}}
		reply, err := service.conn.Call(ctx, serviceName, servicePath, serviceInterface, "CreateCollection", properties, defaultAlias)
		if err != nil {
			return "", err
		}
		collection, _ = reply[0].(dbus.ObjectPath)
		if collection == noPrompt || collection == "" {
			result, err := service.prompt(ctx, reply[1])
			if err != nil {
				return "", err
			}
			collection, _ = result.Value.(dbus.ObjectPath)
		}
	}
	if _, err := service.unlock(ctx, []dbus.ObjectPath{collection}); err != nil {
		return "", err
	}
	return collection, nil
}

// unlock unlocks objects, asking the user through the system prompt if
// necessary, and returns the unlocked ones.
func (service *SecretService) unlock(ctx context.Context, objects []dbus.ObjectPath) ([]dbus.ObjectPath, error) {
	reply, err := service.conn.Call(ctx, serviceName, servicePath, serviceInterface, "Unlock", objects)
	if err != nil {
		return nil, err
	}
	unlocked := objectPaths(reply[0])
	result, err := service.prompt(ctx, reply[1])
	if err != nil {
		return nil, err
	}
	return append(unlocked, objectPaths(result.Value)...), nil
}

// prompt shows the prompt at path, unless it is "/", and waits until the user
// completes it.
func (service *SecretService) prompt(ctx context.Context, value any) (dbus.Variant, error) {
	path, _ := value.(dbus.ObjectPath)
	if path == noPrompt || path == "" {
		return dbus.Variant{}, nil
	}
	completed, cancel, err := service.conn.Subscribe(ctx, path, promptInterface, "Completed")
	if err != nil {
		return dbus.Variant{}, err
	}
	defer cancel()
	if _, err := service.conn.Call(ctx, serviceName, path, promptInterface, "Prompt", ""); err != nil {
		return dbus.Variant{}, err
	}
	select {
	case body := <-completed:
		if dismissed, _ := body[0].(bool); dismissed {
			return dbus.Variant{}, ErrCancelled
		}
		result, _ := body[1].(dbus.Variant)
		return result, nil
	case <-ctx.Done():
		service.conn.Call(context.Background(), serviceName, path, promptInterface, "Dismiss")
		return dbus.Variant{}, ctx.Err()
	}
}

// encrypt returns the parameters and the value of a secret for the session.
func (service *SecretService) encrypt(plaintext []byte) ([]byte, []byte, error) {
	if service.key == nil {
		return []byte{}, plaintext, nil
	}
	block, err := aes.NewCipher(service.key)
	if err != nil {
		return nil, nil, err
	}
	iv := make([]byte, aes.BlockSize)
	if _, err := rand.Read(iv); err != nil {
		// not testable: crypto/rand does not fail on supported systems.
		return nil, nil, err
	}
	padding := aes.BlockSize - len(plaintext)%aes.BlockSize
	padded := append(append([]byte{}, plaintext...), bytes.Repeat([]byte{byte(padding)}, padding)...)
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(padded, padded)
	return iv, padded, nil
}

// decrypt returns the plaintext of a secret of the session.
func (service *SecretService) decrypt(parameters, value []byte) ([]byte, error) {
	if service.key == nil {
		return value, nil
	}
	block, err := aes.NewCipher(service.key)
	if err != nil {
		return nil, err
	}
	if len(parameters) != aes.BlockSize || len(value) == 0 || len(value)%aes.BlockSize != 0 {
		return nil, errors.New(errorInvalidSecret)
	}
	plaintext := make([]byte, len(value))
	cipher.NewCBCDecrypter(block, parameters).CryptBlocks(plaintext, value)
	padding := int(plaintext[len(plaintext)-1])
	if padding == 0 || padding > aes.BlockSize || !bytes.Equal(plaintext[len(plaintext)-padding:], bytes.Repeat([]byte{byte(padding)}, padding)) {
		return nil, errors.New(errorInvalidSecret)
	}
	return plaintext[:len(plaintext)-padding], nil
}

// Subscribe implements bus.
func (conn sessionBus) Subscribe(ctx context.Context, path dbus.ObjectPath, iface, member string) (<-chan []any, func(), error) {
	subscription, err := conn.Conn.Subscribe(ctx, path, iface, member)
	if err != nil {
		return nil, nil, err
	}
	return subscription.C, func() { subscription.Cancel(context.Background()) }, nil
}

// sessionKey derives the AES key of a session from the shared
// Diffie-Hellman secret, padded to the length of the prime, with HKDF-SHA256
// without salt and info.
func sessionKey(private, peer *big.Int) ([]byte, error) {
	if peer.Cmp(big.NewInt(1)) <= 0 || peer.Cmp(new(big.Int).Sub(dhPrime, big.NewInt(1))) >= 0 {
		return nil, errors.New("the Secret Service returned an invalid public key")
	}
	shared := new(big.Int).Exp(peer, private, dhPrime).FillBytes(make([]byte, (dhPrime.BitLen()+7)/8))
	return hkdf.Key(sha256.New, shared, nil, "", 16)
}

// attributes returns the item attributes of SPECS Appendix C.2.
func attributes(address Address) map[string]string {
	return map[string]string{
		"application": applicationTag,
		"workspace":   string(address.Workspace),
		"api":         string(address.API),
		"environment": string(address.Environment),
		"secret":      string(address.Secret),
	}
}

func objectPaths(value any) []dbus.ObjectPath {
	var paths []dbus.ObjectPath
	items, _ := value.([]any)
	for _, item := range items {
		if path, ok := item.(dbus.ObjectPath); ok && path != noPrompt {
			paths = append(paths, path)
		}
	}
	return paths
}
