package dbus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestMarshal(t *testing.T) {
	cases := []struct {
		name      string
		signature string
		value     any
		want      []byte
	}{
		{"string", "s", "abc", []byte{3, 0, 0, 0, 'a', 'b', 'c', 0}},
		{"object path", "o", ObjectPath("/s"), []byte{2, 0, 0, 0, '/', 's', 0}},
		{"signature", "g", Signature("a{sv}"), []byte{5, 'a', '{', 's', 'v', '}', 0}},
		{"boolean", "b", true, []byte{1, 0, 0, 0}},
		{"uint32", "u", uint32(0x01020304), []byte{4, 3, 2, 1}},
		{"variant", "v", Variant{Signature: "u", Value: uint32(7)}, []byte{1, 'u', 0, 0, 7, 0, 0, 0}},
		{"byte array", "ay", []byte{1, 2, 3}, []byte{3, 0, 0, 0, 1, 2, 3}},
		{"string array", "as", []string{"a", "bc"}, []byte{15, 0, 0, 0, 1, 0, 0, 0, 'a', 0, 0, 0, 2, 0, 0, 0, 'b', 'c', 0}},
		{"dictionary", "a{ss}", map[string]string{"k": "v"},
			[]byte{14, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 'k', 0, 0, 0, 1, 0, 0, 0, 'v', 0}},
		{"empty dictionary", "a{sv}", map[string]Variant{}, []byte{0, 0, 0, 0, 0, 0, 0, 0}},
		{"secret struct", "(oayays)", Struct{ObjectPath("/s"), []byte{1, 2}, []byte{}, "text/plain"},
			[]byte{2, 0, 0, 0, '/', 's', 0, 0, 2, 0, 0, 0, 1, 2, 0, 0, 0, 0, 0, 0, 10, 0, 0, 0, 't', 'e', 'x', 't', '/', 'p', 'l', 'a', 'i', 'n', 0}},
	}
	for _, testCase := range cases {
		t.Run("marshalling a "+testCase.name+" matches the reference bytes", func(t *testing.T) {
			signature, err := SignatureOf(testCase.value)
			if err != nil || signature != testCase.signature {
				t.Fatalf("SignatureOf() = %q, %v, want %q", signature, err, testCase.signature)
			}
			enc := &encoder{order: binary.LittleEndian}
			if err := enc.value(testCase.signature, testCase.value); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(enc.data, testCase.want) {
				t.Errorf("bytes = %v, want %v", enc.data, testCase.want)
			}
			decoded, err := (&decoder{order: binary.LittleEndian, data: testCase.want}).value(testCase.signature)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(normalize(decoded), normalize(testCase.value)) {
				t.Errorf("decoded = %#v, want %#v", decoded, testCase.value)
			}
		})
	}

	t.Run("a message survives marshalling and reading", func(t *testing.T) {
		outgoing := &message{kind: typeMethodCall, serial: 7, path: "/org/freedesktop/secrets", iface: "org.freedesktop.Secret.Service",
			member: "OpenSession", destination: "org.freedesktop.secrets", signature: "sv", body: []any{"plain", Variant{Signature: "s", Value: ""}}}
		data, err := outgoing.marshal()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(data, []byte{'l', typeMethodCall, 0, 1}) || len(data)%8 == 1 {
			t.Errorf("header = %v", data[:16])
		}
		incoming, err := readMessage(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if incoming.serial != 7 || incoming.path != outgoing.path || incoming.member != "OpenSession" || incoming.signature != "sv" ||
			incoming.body[0] != "plain" || incoming.destination != outgoing.destination {
			t.Errorf("message = %+v", incoming)
		}
	})

	t.Run("invalid signatures and mismatching values are refused", func(t *testing.T) {
		for _, signature := range []string{"", "a", "(", "(s", "{ss", "x", "()"} {
			if _, err := splitSignature(signature); err == nil && signature != "" {
				t.Errorf("splitSignature(%q) error = nil", signature)
			}
		}
		if err := (&encoder{order: binary.LittleEndian}).value("u", "text"); !errors.Is(err, errSignature) {
			t.Errorf("error = %v", err)
		}
		if _, err := (&decoder{order: binary.LittleEndian, data: []byte{9, 0, 0, 0, 'a'}}).value("s"); err == nil {
			t.Error("a truncated string was read")
		}
	})
}

func TestAddress(t *testing.T) {
	cases := map[string]string{
		"unix:path=/run/user/1000/bus":                  "/run/user/1000/bus",
		"unix:abstract=/tmp/dbus-x,guid=0123":           "@/tmp/dbus-x",
		"tcp:host=localhost;unix:path=/tmp/a%20b":       "/tmp/a b",
		"unix:guid=1,path=/run/user/1000/bus,other=yes": "/run/user/1000/bus",
	}
	for address, want := range cases {
		network, target, err := parseAddress(address)
		if err != nil || network != "unix" || target != want {
			t.Errorf("parseAddress(%q) = %q, %q, %v, want %q", address, network, target, err, want)
		}
	}
	for _, address := range []string{"tcp:host=localhost", "unix:path=/x%2", ""} {
		if _, _, err := parseAddress(address); err == nil {
			t.Errorf("parseAddress(%q) error = nil", address)
		}
	}
}

func TestBus(t *testing.T) {
	address := privateBus(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	t.Run("a connection authenticates, registers and calls methods", func(t *testing.T) {
		conn, err := Dial(address)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		reply, err := conn.Call(ctx, busName, busPath, busInterface, "ListNames")
		if err != nil {
			t.Fatal(err)
		}
		if names := reply[0].([]any); len(names) < 2 || names[0] != busName {
			t.Errorf("names = %v", names)
		}
	})

	t.Run("an error reply becomes an Error", func(t *testing.T) {
		conn, err := Dial(address)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		_, err = conn.Call(ctx, busName, busPath, busInterface, "NoSuchMethod")
		var reply *Error
		if !errors.As(err, &reply) || reply.Name != "org.freedesktop.DBus.Error.UnknownMethod" {
			t.Errorf("error = %v", err)
		}
	})

	t.Run("signals reach their subscriptions", func(t *testing.T) {
		listener, err := Dial(address)
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		subscription, err := listener.Subscribe(ctx, busPath, busInterface, "NameOwnerChanged")
		if err != nil {
			t.Fatal(err)
		}
		other, err := Dial(address)
		if err != nil {
			t.Fatal(err)
		}
		defer other.Close()
		if _, err := other.Call(ctx, busName, busPath, busInterface, "RequestName", "org.example.AlvissTest", uint32(0)); err != nil {
			t.Fatal(err)
		}
		for {
			select {
			case body := <-subscription.C:
				if body[0] == "org.example.AlvissTest" {
					subscription.Cancel(ctx)
					return
				}
			case <-ctx.Done():
				t.Fatal("the signal did not arrive")
			}
		}
	})

	t.Run("pending calls fail when the connection closes", func(t *testing.T) {
		conn, err := Dial(address)
		if err != nil {
			t.Fatal(err)
		}
		conn.Close()
		if _, err := conn.Call(ctx, busName, busPath, busInterface, "ListNames"); err == nil {
			t.Error("a call on a closed connection succeeded")
		}
	})
}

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
	writeFile(t, config, `<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <listen>`+address+`</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
  </policy>
</busconfig>
`)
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

// normalize converts the generic results of decoding into the types used for
// marshalling, for comparison.
func normalize(value any) any {
	switch typed := value.(type) {
	case []any:
		var texts []string
		for _, item := range typed {
			text, ok := item.(string)
			if !ok {
				return typed
			}
			texts = append(texts, text)
		}
		return texts
	case map[any]any:
		strings, variants := map[string]string{}, map[string]Variant{}
		for key, item := range typed {
			switch entry := item.(type) {
			case string:
				strings[key.(string)] = entry
			case Variant:
				variants[key.(string)] = entry
			}
		}
		if len(variants) > 0 || len(typed) == 0 {
			return variants
		}
		return strings
	case map[string]string:
		return typed
	}
	return value
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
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
