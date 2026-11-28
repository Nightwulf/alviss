//go:build !darwin

package secret

// NewSystem returns the secret store of the operating system: the Secret
// Service (SEC-004). It connects when it is first used.
func NewSystem() Store {
	return NewSecretService()
}
