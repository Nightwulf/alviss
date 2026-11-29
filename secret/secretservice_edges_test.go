package secret

import (
	"bufio"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"nightwulf.org/alviss/dbus"
)

func TestSecretServiceFailures(t *testing.T) {
	ctx := context.Background()
	broken := errors.New("broken")

	t.Run("SEC-006/a failing call of every operation is reported", func(t *testing.T) {
		cases := map[string]func(*SecretService) error{
			"GetSecrets":  func(service *SecretService) error { _, _, err := service.Get(ctx, testAddress); return err },
			"SearchItems": func(service *SecretService) error { _, _, err := service.Get(ctx, testAddress); return err },
			"ReadAlias":   func(service *SecretService) error { return service.Set(ctx, testAddress, Label{}, "x") },
			"CreateItem":  func(service *SecretService) error { return service.Set(ctx, testAddress, Label{}, "x") },
			"Unlock":      func(service *SecretService) error { return service.Set(ctx, testAddress, Label{}, "x") },
			"Delete":      func(service *SecretService) error { return service.Delete(ctx, testAddress) },
		}
		for member, operation := range cases {
			fake, service := newFakeSecretService(true)
			service.Set(ctx, testAddress, Label{}, "hunter2")
			fake.failures[member] = broken
			if err := operation(service); !errors.Is(err, broken) {
				t.Errorf("%s: error = %v", member, err)
			}
		}
	})

	t.Run("SEC-006/searching fails before deleting", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		service.Check(ctx)
		fake.failures["SearchItems"] = broken
		if err := service.Delete(ctx, testAddress); !errors.Is(err, broken) {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("SEC-006/an unreachable service fails every operation", func(t *testing.T) {
		service := &SecretService{connect: func() (bus, error) { return nil, broken }}
		checks := []error{service.Check(ctx), service.Set(ctx, testAddress, Label{}, "x"), service.Delete(ctx, testAddress)}
		_, _, err := service.Get(ctx, testAddress)
		checks = append(checks, err)
		for idx, err := range checks {
			if !errors.Is(err, broken) || !strings.HasPrefix(err.Error(), "the Secret Service cannot be reached: ") {
				t.Errorf("operation %d: error = %v", idx, err)
			}
		}
	})

	t.Run("SEC-004/a lost connection is opened again", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		service.Check(ctx)
		fake.failures["Ping"] = broken
		if err := service.Check(ctx); err != nil {
			t.Errorf("Check() = %v", err)
		}
	})

	t.Run("SEC-004/invalid session answers are refused", func(t *testing.T) {
		cases := map[string]func(*fakeService){
			"no public key": func(fake *fakeService) {
				fake.replies["OpenSession"] = []any{dbus.Variant{Signature: "s", Value: "x"}, dbus.ObjectPath("/s")}
			},
			"another error": func(fake *fakeService) {
				fake.failures["OpenSession"] = &dbus.Error{Name: "org.freedesktop.DBus.Error.AccessDenied"}
			},
			"no session": func(fake *fakeService) {
				fake.replies["OpenSession"] = []any{dbus.Variant{Signature: "ay", Value: []byte{2}}, "nope"}
			},
		}
		for name, prepare := range cases {
			fake, service := newFakeSecretService(true)
			prepare(fake)
			if err := service.Check(ctx); err == nil {
				t.Errorf("%s: Check() succeeded", name)
			}
		}
	})

	t.Run("SEC-004/a failing plain session is reported", func(t *testing.T) {
		service := &SecretService{connect: func() (bus, error) { return plainFailing{}, nil }}
		if err := service.Check(ctx); err == nil {
			t.Error("Check() succeeded")
		}
	})

	t.Run("SEC-004/a missing secret in the answer is reported", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		service.Set(ctx, testAddress, Label{}, "hunter2")
		fake.replies["GetSecrets"] = []any{map[any]any{}}
		if _, _, err := service.Get(ctx, testAddress); err == nil || err.Error() != "the Secret Service returned no secret" {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("SEC-004/a secret that cannot be decrypted is reported", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		service.Set(ctx, testAddress, Label{}, "hunter2")
		item := dbus.ObjectPath("/collection/default/1")
		fake.replies["GetSecrets"] = []any{map[any]any{item: dbus.Struct{service.session, []byte{1}, []byte{2}, contentType}}}
		if _, _, err := service.Get(ctx, testAddress); err == nil || err.Error() != errorInvalidSecret {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("SEC-004/a missing collection is created, with a prompt if needed", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		fake.replies["ReadAlias"] = []any{dbus.ObjectPath("/")}
		fake.replies["CreateCollection"] = []any{dbus.ObjectPath("/collection/new"), dbus.ObjectPath("/")}
		if err := service.Set(ctx, testAddress, Label{}, "x"); err != nil {
			t.Errorf("created: Set() = %v", err)
		}
		fake.replies["CreateCollection"] = []any{dbus.ObjectPath("/"), dbus.ObjectPath("/prompt/2")}
		fake.completed <- []any{false, dbus.Variant{Signature: "o", Value: dbus.ObjectPath("/collection/prompted")}}
		fake.replies["Prompt"] = nil
		if err := service.Set(ctx, testAddress, Label{}, "x"); err != nil {
			t.Errorf("prompted: Set() = %v", err)
		}
		fake.replies["CreateCollection"] = []any{dbus.ObjectPath("/"), dbus.ObjectPath("/prompt/3")}
		fake.completed <- []any{true, dbus.Variant{}}
		if err := service.Set(ctx, testAddress, Label{}, "x"); !errors.Is(err, ErrCancelled) {
			t.Errorf("dismissed: Set() = %v", err)
		}
		fake.failures["CreateCollection"] = broken
		if err := service.Set(ctx, testAddress, Label{}, "x"); !errors.Is(err, broken) {
			t.Errorf("failed: Set() = %v", err)
		}
	})

	t.Run("SEC-004/prompts that cannot be shown or are abandoned are reported", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		service.Set(ctx, testAddress, Label{}, "hunter2")
		fake.locked = true
		fake.subscribeErr = broken
		if _, _, err := service.Get(ctx, testAddress); !errors.Is(err, broken) {
			t.Errorf("subscribe: error = %v", err)
		}
		fake.subscribeErr = nil
		fake.failures["Prompt"] = broken
		if _, _, err := service.Get(ctx, testAddress); !errors.Is(err, broken) {
			t.Errorf("prompt: error = %v", err)
		}
		delete(fake.failures, "Prompt")
		fake.replies["Prompt"] = nil
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		if _, _, err := service.Get(cancelled, testAddress); !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled: error = %v", err)
		}
	})

	t.Run("SEC-015/a failing deletion prompt is reported", func(t *testing.T) {
		fake, service := newFakeSecretService(true)
		service.Set(ctx, testAddress, Label{}, "hunter2")
		fake.replies["Delete"] = []any{dbus.ObjectPath("/prompt/4")}
		fake.subscribeErr = broken
		if err := service.Delete(ctx, testAddress); !errors.Is(err, broken) {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("SEC-004/a session key of invalid length fails encryption and decryption", func(t *testing.T) {
		service := &SecretService{key: []byte{1, 2, 3}}
		if _, _, err := service.encrypt([]byte("x")); err == nil {
			t.Error("encrypt() succeeded")
		}
		if _, err := service.decrypt(make([]byte, 16), make([]byte, 16)); err == nil {
			t.Error("decrypt() succeeded")
		}
	})

	t.Run("SEC-004/invalid padding is refused", func(t *testing.T) {
		service := &SecretService{key: make([]byte, 16)}
		if _, err := service.decrypt(make([]byte, 16), make([]byte, 16)); err == nil || err.Error() != errorInvalidSecret {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("SEC-004/an encryption that fails stops storing", func(t *testing.T) {
		_, service := newFakeSecretService(true)
		service.Check(ctx)
		service.key = []byte{1}
		if err := service.Set(ctx, testAddress, Label{}, "x"); err == nil {
			t.Error("Set() succeeded")
		}
	})
}

func TestSessionBus(t *testing.T) {
	address := privateBus(t)

	t.Run("SEC-004/the Secret Service is looked for on the session bus", func(t *testing.T) {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", address)
		if err := NewSecretService().Check(context.Background()); err == nil {
			t.Error("Check() succeeded on a bus without Secret Service")
		}
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
		if err := NewSystem().(*SecretService).Check(context.Background()); err == nil {
			t.Error("Check() succeeded without bus")
		}
	})

	t.Run("SEC-004/signals are subscribed to and unsubscribed from", func(t *testing.T) {
		conn, err := dbus.Dial(address)
		if err != nil {
			t.Fatal(err)
		}
		connection := sessionBus{conn}
		_, cancel, err := connection.Subscribe(context.Background(), "/prompt/1", promptInterface, "Completed")
		if err != nil {
			t.Fatalf("Subscribe() = %v", err)
		}
		cancel()
		connection.Close()
		if _, _, err := connection.Subscribe(context.Background(), "/prompt/1", promptInterface, "Completed"); err == nil {
			t.Error("Subscribe() on a closed connection succeeded")
		}
	})
}

// plainFailing is a bus that refuses encrypted sessions and fails plain
// ones.
type plainFailing struct{}

// Call implements bus.
func (plainFailing) Call(_ context.Context, _ string, _ dbus.ObjectPath, _, member string, args ...any) ([]any, error) {
	if args[0] == algorithmPlain {
		return nil, errors.New("plain refused")
	}
	return nil, &dbus.Error{Name: "org.freedesktop.DBus.Error.NotSupported"}
}

// Subscribe implements bus.
func (plainFailing) Subscribe(context.Context, dbus.ObjectPath, string, string) (<-chan []any, func(), error) {
	return nil, func() {}, nil
}

// Close implements bus.
func (plainFailing) Close() error { return nil }

// privateBus starts a dbus-daemon of its own for the test and returns its
// address. The session bus of the user is never used.
func privateBus(t *testing.T) string {
	t.Helper()
	daemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon is not installed")
	}
	directory := socketDirectory(t)
	config := filepath.Join(directory, "bus.conf")
	address := "unix:path=" + filepath.Join(directory, "bus")
	content := `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>` + address + `</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`
	if err := os.WriteFile(config, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command(daemon, "--config-file="+config, "--nofork", "--print-address=1")
	output, err := command.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		command.Process.Kill()
		command.Wait()
	})
	line, err := bufio.NewReader(output).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon did not start: %v", err)
	}
	return strings.TrimSpace(line)
}

// socketDirectory returns a new directory with a short path for Unix sockets,
// whose paths are limited to 108 bytes, and removes it when the test ends.
// t.TempDir is not used, because its path contains the name of the test.
func socketDirectory(t *testing.T) string {
	t.Helper()
	directory, err := os.MkdirTemp("", "dbus")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(directory) })
	return directory
}
