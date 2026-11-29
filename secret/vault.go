package secret

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"golang.org/x/crypto/argon2"

	"nightwulf.org/alviss/store"
)

// Parameters of SPECS Appendix C.4.
const (
	vaultFormat         = 1
	vaultCipher         = "aes-256-gcm"
	vaultAlgorithm      = "argon2id"
	vaultAdditionalData = "alviss-vault-1"
	vaultSaltLength     = 16
	vaultNonceLength    = 12
	vaultFileMode       = 0o600

	// VaultSuffix is appended to the workspace file name to name its vault.
	VaultSuffix = ".vault"
	// DefaultLockAfter is the default period of inactivity after which the
	// vault locks (SEC-009).
	DefaultLockAfter = 15 * time.Minute
)

var (
	// ErrWrongPassword reports a master password that does not open the
	// vault.
	ErrWrongPassword = errors.New("the master password is wrong")
	// ErrInvalidVault reports a vault file that does not conform to SPECS
	// Appendix C.4.
	ErrInvalidVault = errors.New("invalid vault file")

	// defaultKDF holds the key derivation parameters of new vaults.
	defaultKDF = vaultKDF{Algorithm: vaultAlgorithm, Time: 3, MemoryKiB: 65536, Parallelism: 4, KeyLength: 32}
)

// PasswordPrompt asks the user for the master password of the vault. create
// is true for a new vault, whose password the user enters twice. retry is
// true after a wrong password. It returns ErrCancelled if the user cancels.
type PasswordPrompt func(ctx context.Context, create, retry bool) (string, error)

// Vault keeps secret values encrypted in a file next to the workspace file
// (SEC-005, SEC-007). It is safe for concurrent use.
type Vault struct {
	path      string
	prompt    PasswordPrompt
	lockAfter time.Duration

	mutex sync.Mutex
	// key is the derived key while the vault is unlocked, kdf its
	// parameters.
	key   []byte
	kdf   vaultKDF
	timer *time.Timer
}

// vaultFile is the JSON document of SPECS Appendix C.4.
type vaultFile struct {
	Format     int      `json:"format"`
	KDF        vaultKDF `json:"kdf"`
	Cipher     string   `json:"cipher"`
	Nonce      string   `json:"nonce"`
	Ciphertext string   `json:"ciphertext"`
}

type vaultKDF struct {
	Algorithm   string `json:"algorithm"`
	Time        uint32 `json:"time"`
	MemoryKiB   uint32 `json:"memory_kib"`
	Parallelism uint8  `json:"parallelism"`
	Salt        string `json:"salt"`
	KeyLength   uint32 `json:"key_length"`
}

// NewVault returns the vault of the workspace file at workspacePath. It asks
// for the master password through prompt and locks after lockAfter without
// use; a lockAfter of zero never locks.
func NewVault(workspacePath string, prompt PasswordPrompt, lockAfter time.Duration) *Vault {
	return &Vault{path: workspacePath + VaultSuffix, prompt: prompt, lockAfter: lockAfter}
}

// Get implements Store. A missing vault holds no values and is not created.
func (vault *Vault) Get(ctx context.Context, address Address) (string, bool, error) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	values, err := vault.open(ctx, false)
	if err != nil || values == nil {
		return "", false, err
	}
	value, ok := values[address.String()]
	return value, ok, nil
}

// Set implements Store. A missing vault is created.
func (vault *Vault) Set(ctx context.Context, address Address, _ Label, value string) error {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	values, err := vault.open(ctx, true)
	if err != nil {
		return err
	}
	values[address.String()] = value
	return vault.write(values)
}

// Delete implements Store.
func (vault *Vault) Delete(ctx context.Context, address Address) error {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	values, err := vault.open(ctx, false)
	if err != nil || values == nil {
		return err
	}
	if _, ok := values[address.String()]; !ok {
		return nil
	}
	delete(values, address.String())
	return vault.write(values)
}

// Lock overwrites and releases the key (SEC-009). The next access asks for
// the master password again.
func (vault *Vault) Lock() {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.lock()
}

// Locked reports whether the vault is locked.
func (vault *Vault) Locked() bool {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	return vault.key == nil
}

// SetLockAfter changes the period of inactivity after which the vault locks.
func (vault *Vault) SetLockAfter(lockAfter time.Duration) {
	vault.mutex.Lock()
	defer vault.mutex.Unlock()
	vault.lockAfter = lockAfter
	vault.touch()
}

// open reads and decrypts the vault, unlocking it if necessary (SEC-008). A
// missing vault yields nil values, unless create holds; then a new vault is
// set up with a new master password.
func (vault *Vault) open(ctx context.Context, create bool) (map[string]string, error) {
	data, err := os.ReadFile(vault.path)
	if errors.Is(err, os.ErrNotExist) {
		if !create {
			return nil, nil
		}
		if err := vault.setUp(ctx); err != nil {
			return nil, err
		}
		vault.touch()
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var file vaultFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidVault, err)
	}
	if err := file.check(); err != nil {
		return nil, err
	}
	for retry := false; ; retry = true {
		if vault.key == nil {
			password, err := vault.prompt(ctx, false, retry)
			if err != nil {
				return nil, err
			}
			vault.kdf = file.KDF
			vault.key, err = file.KDF.derive(password)
			if err != nil {
				return nil, err
			}
		}
		values, err := file.decrypt(vault.key)
		if errors.Is(err, ErrWrongPassword) {
			vault.lock()
			continue
		}
		if err != nil {
			return nil, err
		}
		vault.kdf = file.KDF
		vault.touch()
		return values, nil
	}
}

// setUp asks for the master password of a new vault and derives its key with
// a new salt.
func (vault *Vault) setUp(ctx context.Context) error {
	password, err := vault.prompt(ctx, true, false)
	if err != nil {
		return err
	}
	salt := make([]byte, vaultSaltLength)
	if _, err := rand.Read(salt); err != nil {
		// not testable: crypto/rand does not fail on supported systems.
		return err
	}
	kdf := defaultKDF
	kdf.Salt = base64.StdEncoding.EncodeToString(salt)
	key, err := kdf.derive(password)
	if err != nil {
		// not testable: the salt was just generated and is always valid.
		return err
	}
	vault.kdf, vault.key = kdf, key
	return nil
}

// write encrypts values with a fresh nonce and replaces the vault file
// atomically.
func (vault *Vault) write(values map[string]string) error {
	plaintext, err := json.Marshal(values)
	if err != nil {
		// not testable: a map of strings always encodes.
		return err
	}
	nonce := make([]byte, vaultNonceLength)
	if _, err := rand.Read(nonce); err != nil {
		// not testable: crypto/rand does not fail on supported systems.
		return err
	}
	aead, err := newAEAD(vault.key)
	if err != nil {
		// not testable: the key always has the checked length of 32 bytes.
		return err
	}
	ciphertext := aead.Seal(nil, nonce, plaintext, []byte(vaultAdditionalData))
	clear(plaintext)
	file := vaultFile{
		Format:     vaultFormat,
		KDF:        vault.kdf,
		Cipher:     vaultCipher,
		Nonce:      base64.StdEncoding.EncodeToString(nonce),
		Ciphertext: base64.StdEncoding.EncodeToString(ciphertext),
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		// not testable: vaultFile holds only plain data.
		return err
	}
	return store.WriteFile(vault.path, append(data, '\n'), vaultFileMode)
}

// touch restarts the period after which the vault locks.
func (vault *Vault) touch() {
	if vault.timer != nil {
		vault.timer.Stop()
		vault.timer = nil
	}
	if vault.lockAfter > 0 && vault.key != nil {
		vault.timer = time.AfterFunc(vault.lockAfter, vault.Lock)
	}
}

func (vault *Vault) lock() {
	clear(vault.key)
	vault.key = nil
	if vault.timer != nil {
		vault.timer.Stop()
		vault.timer = nil
	}
}

// check verifies the parameters of the vault file.
func (file vaultFile) check() error {
	if file.Format != vaultFormat || file.Cipher != vaultCipher || file.KDF.Algorithm != vaultAlgorithm {
		return fmt.Errorf("%w: unsupported format %d, cipher %q or algorithm %q", ErrInvalidVault, file.Format, file.Cipher, file.KDF.Algorithm)
	}
	if file.KDF.KeyLength != 32 || file.KDF.Time == 0 || file.KDF.MemoryKiB == 0 || file.KDF.Parallelism == 0 {
		return fmt.Errorf("%w: invalid key derivation parameters", ErrInvalidVault)
	}
	return nil
}

// decrypt returns the values of the vault. A key that does not open it
// yields ErrWrongPassword.
func (file vaultFile) decrypt(key []byte) (map[string]string, error) {
	nonce, err := base64.StdEncoding.DecodeString(file.Nonce)
	if err != nil || len(nonce) != vaultNonceLength {
		return nil, fmt.Errorf("%w: invalid nonce", ErrInvalidVault)
	}
	ciphertext, err := base64.StdEncoding.DecodeString(file.Ciphertext)
	if err != nil {
		return nil, fmt.Errorf("%w: invalid ciphertext", ErrInvalidVault)
	}
	aead, err := newAEAD(key)
	if err != nil {
		return nil, err
	}
	plaintext, err := aead.Open(nil, nonce, ciphertext, []byte(vaultAdditionalData))
	if err != nil {
		return nil, ErrWrongPassword
	}
	defer clear(plaintext)
	values := map[string]string{}
	if err := json.Unmarshal(plaintext, &values); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidVault, err)
	}
	return values, nil
}

// derive derives the key from password with Argon2id (SEC-007).
func (kdf vaultKDF) derive(password string) ([]byte, error) {
	salt, err := base64.StdEncoding.DecodeString(kdf.Salt)
	if err != nil || len(salt) == 0 {
		return nil, fmt.Errorf("%w: invalid salt", ErrInvalidVault)
	}
	return argon2.IDKey([]byte(password), salt, kdf.Time, kdf.MemoryKiB, kdf.Parallelism, kdf.KeyLength), nil
}

func newAEAD(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
