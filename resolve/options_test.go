package resolve

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"nightwulf.org/alviss/model"
)

func writePEMs(t *testing.T, fixture *sendFixture) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "client"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	keyDER, _ := x509.MarshalECPrivateKey(key)
	encrypted, _ := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", keyDER, []byte("p4ss"), x509.PEMCipherAES256)
	directory := filepath.Dir(fixture.path)
	files := map[string][]byte{
		"cert.pem":   pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		"key.pem":    pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
		"legacy.pem": pem.EncodeToMemory(encrypted),
		"pkcs8.pem":  pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte("x")}),
		"plain.txt":  []byte("no PEM"),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(directory, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRequestOptions(t *testing.T) {
	t.Run("HTTP-010/HTTP-011/HTTP-015/timeout, redirects and proxy come from the request and the API", func(t *testing.T) {
		fixture := newSendFixture(t)
		fixture.api.Values.SetWorking(model.APIValues{Settings: model.Settings{TimeoutMS: 5000, FollowRedirects: true, MaxRedirects: 4, Proxy: "http://proxy:3128"}})
		prepared := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/"}, nil)
		options := prepared.Request.Options
		if prepared.Request.Timeout != 5*time.Second || !options.FollowRedirects || options.MaxRedirects != 4 || options.Proxy != "http://proxy:3128" ||
			options.Insecure || options.RootCAs != nil || options.Certificate != nil {
			t.Errorf("request = %+v", prepared.Request)
		}
		prepared = fixture.prepare(t, model.RequestValues{Method: "GET", URL: "http://example.org/", TimeoutMS: 250}, nil)
		if prepared.Request.Timeout != 250*time.Millisecond {
			t.Errorf("timeout of the request = %v", prepared.Request.Timeout)
		}
	})

	t.Run("HTTP-012/HTTP-013/the TLS settings of the active environment replace those of the base environment", func(t *testing.T) {
		fixture := newSendFixture(t)
		writePEMs(t, fixture)
		staging := fixture.environment(t, "staging")
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{TLS: &model.TLS{Verify: true, CAFiles: []string{"cert.pem"}}})
		prepared := fixture.prepare(t, model.RequestValues{Method: "GET", URL: "https://example.org/"}, staging)
		if len(prepared.Request.Options.RootCAs) != 1 || !strings.Contains(string(prepared.Request.Options.RootCAs[0]), "CERTIFICATE") || prepared.Request.Options.Insecure {
			t.Errorf("options from the base environment = %+v", prepared.Request.Options)
		}
		staging.Values.SetWorking(model.EnvironmentValues{TLS: &model.TLS{Verify: false}})
		prepared = fixture.prepare(t, model.RequestValues{Method: "GET", URL: "https://example.org/"}, staging)
		if len(prepared.Request.Options.RootCAs) != 0 || !prepared.Request.Options.Insecure {
			t.Errorf("options of staging = %+v", prepared.Request.Options)
		}
		fixture.api.BaseEnvironment = nil
		if EffectiveTLS(fixture.api, nil) != nil {
			t.Error("an API without base environment has TLS settings")
		}
	})

	t.Run("HTTP-014/a client certificate is loaded, an encrypted key with the password from the secret store", func(t *testing.T) {
		fixture := newSendFixture(t)
		writePEMs(t, fixture)
		password, _ := fixture.workspace.AddSecret(fixture.api.ID, "key password")
		secrets := func(_ *model.API, _ *model.Environment, secret *model.Declaration) (string, bool, error) {
			return "p4ss", secret.ID == password.ID, nil
		}
		for _, keyFile := range []string{"key.pem", "legacy.pem"} {
			fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{TLS: &model.TLS{Verify: true, ClientCert: &model.ClientCertificate{
				CertFile: "cert.pem", KeyFile: keyFile, KeyPasswordSecret: &model.Reference{Name: password.Name, ID: password.ID}}}})
			fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "https://example.org/"})
			prepared, err := Prepare(fixture.workspace, fixture.request, NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, secrets), fixture.path)
			if err != nil || prepared.Request.Options.Certificate == nil {
				t.Errorf("%s: certificate %v, error %v", keyFile, prepared.Request.Options.Certificate, err)
			}
		}
	})

	t.Run("HTTP-012/HTTP-014/unreadable files, missing passwords and unsupported keys refuse the request", func(t *testing.T) {
		fixture := newSendFixture(t)
		writePEMs(t, fixture)
		password, _ := fixture.workspace.AddSecret(fixture.api.ID, "key password")
		reference := &model.Reference{Name: password.Name, ID: password.ID}
		certificate := func(cert, key string, secret *model.Reference) *model.TLS {
			return &model.TLS{Verify: true, ClientCert: &model.ClientCertificate{CertFile: cert, KeyFile: key, KeyPasswordSecret: secret}}
		}
		cases := map[string]struct {
			tls     *model.TLS
			secrets SecretSource
		}{
			"The CA file missing.pem cannot be read":            {&model.TLS{Verify: true, CAFiles: []string{"missing.pem"}}, noSecrets},
			"The certificate file missing.pem cannot be read":   {certificate("missing.pem", "key.pem", nil), noSecrets},
			"The key file missing.pem cannot be read":           {certificate("cert.pem", "missing.pem", nil), noSecrets},
			"The client certificate cannot be loaded":           {certificate("cert.pem", "plain.txt", nil), noSecrets},
			"is encrypted as PKCS #8, which is not supported":   {certificate("cert.pem", "pkcs8.pem", nil), noSecrets},
			"is encrypted, but no secret holds its password":    {certificate("cert.pem", "legacy.pem", nil), noSecrets},
			"The secret key password has no value":              {certificate("cert.pem", "legacy.pem", reference), noSecrets},
			"refers to a secret that does not exist in the API": {certificate("cert.pem", "legacy.pem", &model.Reference{ID: "01JDX3K7Q4N9V8R2T6W5Y1Z0AB"}), noSecrets},
			"The key file legacy.pem cannot be decrypted": {certificate("cert.pem", "legacy.pem", reference), func(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
				return "wrong", true, nil
			}},
			"The secret key password cannot be read: locked": {certificate("cert.pem", "legacy.pem", reference), func(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
				return "", false, errors.New("locked")
			}},
		}
		for want, test := range cases {
			fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{TLS: test.tls})
			fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "https://example.org/"})
			_, err := Prepare(fixture.workspace, fixture.request, NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, test.secrets), fixture.path)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("error = %v, want %q", err, want)
			}
		}
	})

	t.Run("HTTP-014/a wrong password that passes the padding check is reported as wrong", func(t *testing.T) {
		fixture := newSendFixture(t)
		writePEMs(t, fixture)
		key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		keyDER, _ := x509.MarshalECPrivateKey(key)
		var accepted *pem.Block
		for attempt := 0; attempt < 100000 && accepted == nil; attempt++ {
			//lint:ignore SA1019 the legacy PEM encryption is tested
			encrypted, _ := x509.EncryptPEMBlock(rand.Reader, "EC PRIVATE KEY", keyDER, []byte("p4ss"), x509.PEMCipherAES256)
			//lint:ignore SA1019 the legacy PEM encryption is tested
			if _, err := x509.DecryptPEMBlock(encrypted, []byte("wrong")); err == nil {
				accepted = encrypted
			}
		}
		if accepted == nil {
			t.Fatal("no encryption accepted the wrong password")
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(fixture.path), "accepted.pem"), pem.EncodeToMemory(accepted), 0o600); err != nil {
			t.Fatal(err)
		}
		password, _ := fixture.workspace.AddSecret(fixture.api.ID, "key password")
		fixture.api.BaseEnvironment.Values.SetWorking(model.EnvironmentValues{TLS: &model.TLS{Verify: true, ClientCert: &model.ClientCertificate{
			CertFile: "cert.pem", KeyFile: "accepted.pem", KeyPasswordSecret: &model.Reference{Name: password.Name, ID: password.ID}}}})
		fixture.request.Values.SetWorking(model.RequestValues{Method: "GET", URL: "https://example.org/"})
		wrong := func(*model.API, *model.Environment, *model.Declaration) (string, bool, error) {
			return "wrong", true, nil
		}
		_, err := Prepare(fixture.workspace, fixture.request, NewReferences(fixture.workspace, fixture.api, fixture.api.BaseEnvironment, wrong), fixture.path)
		if err == nil || !strings.Contains(err.Error(), "The key file accepted.pem cannot be decrypted") {
			t.Errorf("error = %v", err)
		}
	})
}
