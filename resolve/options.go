package resolve

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"os"
	"time"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/transport"
)

// options returns the timeout, redirects and proxy of the API (HTTP-010,
// HTTP-011, HTTP-015) and the TLS options of the active environment (HTTP-012
// to HTTP-014).
func (work preparation) options(values model.RequestValues, settings model.Settings) (time.Duration, transport.Options, error) {
	timeout := values.TimeoutMS
	if timeout <= 0 {
		timeout = settings.TimeoutMS
	}
	options := transport.Options{FollowRedirects: settings.FollowRedirects, MaxRedirects: settings.MaxRedirects, Proxy: settings.Proxy}
	err := work.tls(&options)
	return time.Duration(timeout) * time.Millisecond, options, err
}

// EffectiveTLS returns the TLS settings of environment, or of the base
// environment of api, or nil (SPECS Appendix A.5).
func EffectiveTLS(api *model.API, environment *model.Environment) *model.TLS {
	if environment != nil {
		if settings := environment.Values.Working().TLS; settings != nil {
			return settings
		}
	}
	if api.BaseEnvironment == nil {
		return nil
	}
	return api.BaseEnvironment.Values.Working().TLS
}

// tls reads the CA certificates and the client certificate in effect into
// options (HTTP-012 to HTTP-014).
func (work preparation) tls(options *transport.Options) error {
	settings := EffectiveTLS(work.refs.API, work.refs.Environment)
	if settings == nil {
		return nil
	}
	options.Insecure = !settings.Verify
	for _, path := range settings.CAFiles {
		data, err := os.ReadFile(work.file(path))
		if err != nil {
			return errors.New(i18n.Tr("The CA file %1 cannot be read: %2", path, err))
		}
		options.RootCAs = append(options.RootCAs, data)
	}
	if settings.ClientCert == nil {
		return nil
	}
	certificate, err := os.ReadFile(work.file(settings.ClientCert.CertFile))
	if err != nil {
		return errors.New(i18n.Tr("The certificate file %1 cannot be read: %2", settings.ClientCert.CertFile, err))
	}
	key, err := os.ReadFile(work.file(settings.ClientCert.KeyFile))
	if err != nil {
		return errors.New(i18n.Tr("The key file %1 cannot be read: %2", settings.ClientCert.KeyFile, err))
	}
	if key, err = work.decryptKey(key, settings.ClientCert); err != nil {
		return err
	}
	pair, err := tls.X509KeyPair(certificate, key)
	if err != nil {
		return errors.New(i18n.Tr("The client certificate cannot be loaded: %1", err))
	}
	options.Certificate = &pair
	return nil
}

// decryptKey decrypts a key in legacy PEM encryption with the password of
// certificate; other keys are returned unchanged.
func (work preparation) decryptKey(key []byte, certificate *model.ClientCertificate) ([]byte, error) {
	block, _ := pem.Decode(key)
	if block == nil {
		return key, nil
	}
	if block.Type == "ENCRYPTED PRIVATE KEY" {
		return nil, errors.New(i18n.Tr("The key file %1 is encrypted as PKCS #8, which is not supported; use legacy PEM encryption or an unencrypted key.", certificate.KeyFile))
	}
	//lint:ignore SA1019 legacy PEM encryption is what OpenSSL writes with -traditional
	if !x509.IsEncryptedPEMBlock(block) {
		return key, nil
	}
	if certificate.KeyPasswordSecret == nil {
		return nil, errors.New(i18n.Tr("The key file %1 is encrypted, but no secret holds its password.", certificate.KeyFile))
	}
	password, err := work.refs.secretValue(certificate.KeyPasswordSecret.ID)
	if err != nil {
		return nil, err
	}
	//lint:ignore SA1019 see above
	decrypted, err := x509.DecryptPEMBlock(block, []byte(password))
	if err == nil {
		// A wrong password passes the padding check now and then.
		err = parsePrivateKey(decrypted)
	}
	if err != nil {
		return nil, errors.New(i18n.Tr("The key file %1 cannot be decrypted: %2", certificate.KeyFile, err))
	}
	return pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: decrypted}), nil
}

// parsePrivateKey reports whether der is a private key that tls.X509KeyPair
// accepts.
func parsePrivateKey(der []byte) error {
	var err error
	for _, parse := range []func([]byte) (any, error){
		func(data []byte) (any, error) { return x509.ParsePKCS1PrivateKey(data) },
		func(data []byte) (any, error) { return x509.ParseECPrivateKey(data) },
		x509.ParsePKCS8PrivateKey,
	} {
		if _, err = parse(der); err == nil {
			return nil
		}
	}
	return err
}
