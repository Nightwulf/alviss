//go:build !darwin

package secret

// NewSystem returns the Secret Service (SEC-004).
func NewSystem() Store {
	return NewSecretService()
}
