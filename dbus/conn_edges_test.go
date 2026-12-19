package dbus

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"net"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeBus serves one connection with handle after accepting the
// authentication unless handle is called with authenticate false.
type fakeBus struct {
	address string
}

func TestDialFailures(t *testing.T) {
	t.Run("an address without unix transport or with an invalid escape is refused", func(t *testing.T) {
		for _, address := range []string{"tcp:host=localhost", "unix:path=%zz", "unix:path=%4"} {
			if _, err := Dial(address); err == nil {
				t.Errorf("Dial(%q) succeeded", address)
			}
		}
	})

	t.Run("a missing socket is reported", func(t *testing.T) {
		if _, err := Dial("unix:path=" + filepath.Join(t.TempDir(), "missing")); err == nil {
			t.Error("Dial() succeeded")
		}
	})

	t.Run("the session bus needs an address", func(t *testing.T) {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "")
		if _, err := SessionBus(); err == nil {
			t.Error("SessionBus() succeeded without address")
		}
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+filepath.Join(t.TempDir(), "missing"))
		if _, err := SessionBus(); err == nil {
			t.Error("SessionBus() succeeded with a missing socket")
		}
	})

	t.Run("a closed or rejecting server fails the authentication", func(t *testing.T) {
		// The server closes only after the client sent AUTH, so that the
		// client always fails reading the answer; failing writes are covered
		// below.
		closing := newFakeBus(t, func(conn net.Conn, reader *bufio.Reader) {
			reader.ReadString('\n')
			conn.Close()
		})
		if _, err := Dial(closing.address); err == nil {
			t.Error("Dial() to a closing server succeeded")
		}
		rejecting := newFakeBus(t, func(conn net.Conn, reader *bufio.Reader) {
			reader.ReadString('\n')
			conn.Write([]byte("REJECTED EXTERNAL\r\n"))
		})
		if _, err := Dial(rejecting.address); err == nil || !strings.Contains(err.Error(), "authentication failed: REJECTED") {
			t.Errorf("Dial() error = %v", err)
		}
	})

	t.Run("a connection whose writes fail cannot authenticate", func(t *testing.T) {
		client, server := net.Pipe()
		server.Close()
		conn := &Conn{conn: client, reader: bufio.NewReader(client)}
		if err := conn.authenticate(); err == nil {
			t.Error("authenticate() succeeded")
		}
	})

	t.Run("a refused registration is reported as error", func(t *testing.T) {
		refusing := newFakeBus(t, func(conn net.Conn, reader *bufio.Reader) {
			hello := acceptAuthentication(t, conn, reader)
			answer(t, conn, &message{kind: typeError, serial: 1, replySerial: hello.serial, errorName: "org.example.Error",
				sender: busName, signature: "s", body: []any{"go away"}})
		})
		_, err := Dial(refusing.address)
		var refused *Error
		if !errors.As(err, &refused) || err.Error() != "dbus: org.example.Error: go away" {
			t.Errorf("Dial() error = %v", err)
		}
	})
}

func TestConnFailures(t *testing.T) {
	t.Run("a call is abandoned when its context ends", func(t *testing.T) {
		silent := newFakeBus(t, func(conn net.Conn, reader *bufio.Reader) {
			register(t, conn, reader)
			readMessage(reader)
			time.Sleep(time.Second)
		})
		conn := dial(t, silent.address)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		if _, err := conn.Call(ctx, "org.example", "/", "org.example", "Wait"); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Call() error = %v", err)
		}
	})

	t.Run("an invalid message from the bus ends the connection and fails pending calls", func(t *testing.T) {
		garbling := newFakeBus(t, func(conn net.Conn, reader *bufio.Reader) {
			register(t, conn, reader)
			readMessage(reader)
			conn.Write(bytes.Repeat([]byte{'x'}, 16))
		})
		conn := dial(t, garbling.address)
		_, err := conn.Call(context.Background(), "org.example", "/", "org.example", "Wait")
		if err == nil || !strings.Contains(err.Error(), "invalid byte order") {
			t.Errorf("Call() error = %v", err)
		}
		<-conn.Done()
		if _, err := conn.Subscribe(context.Background(), "/", "org.example", "Signal"); err == nil || len(conn.signals) != 0 {
			t.Errorf("Subscribe() error = %v, signals %d", err, len(conn.signals))
		}
	})

	t.Run("arguments that cannot be encoded are refused", func(t *testing.T) {
		conn := &Conn{pending: map[uint32]chan *message{}}
		if _, err := conn.Call(context.Background(), "d", "/", "i", "m", 1.5i); err == nil {
			t.Error("Call() with a complex number succeeded")
		}
		if _, err := conn.Call(context.Background(), "d", "/", "i", "m", Variant{Signature: "(", Value: 1}); err == nil {
			t.Error("Call() with an invalid variant succeeded")
		}
	})

	t.Run("signals beyond the capacity of a subscription are dropped", func(t *testing.T) {
		flooding := newFakeBus(t, func(conn net.Conn, reader *bufio.Reader) {
			register(t, conn, reader)
			addMatch, _ := readMessage(reader)
			for idx := range 20 {
				answer(t, conn, &message{kind: typeSignal, serial: uint32(10 + idx), path: "/", iface: "org.example", member: "Signal"})
			}
			answer(t, conn, &message{kind: typeMethodReturn, serial: 40, replySerial: addMatch.serial})
		})
		conn := dial(t, flooding.address)
		subscription, err := conn.Subscribe(context.Background(), "/", "org.example", "Signal")
		if err != nil || len(subscription.C) != cap(subscription.C) {
			t.Errorf("Subscribe() = %v, %d signals queued", err, len(subscription.C))
		}
	})
}

func TestMessageEncoding(t *testing.T) {
	t.Run("messages that do not match their signature are refused", func(t *testing.T) {
		for _, outgoing := range []*message{
			{signature: "("},
			{signature: "s"},
			{signature: "u", body: []any{"text"}},
		} {
			if _, err := outgoing.marshal(); err == nil {
				t.Errorf("marshal(%+v) succeeded", outgoing)
			}
		}
	})

	t.Run("a signature longer than 255 characters cannot be sent", func(t *testing.T) {
		body := make([]any, 256)
		for idx := range body {
			body[idx] = byte(idx)
		}
		if _, err := (&message{signature: strings.Repeat("y", 256), body: body}).marshal(); err == nil {
			t.Error("marshal() succeeded")
		}
	})

	t.Run("big-endian messages are read", func(t *testing.T) {
		fixed := []byte{'B', typeSignal, 0, protocolVersion, 0, 0, 0, 0, 0, 0, 0, 7, 0, 0, 0, 0}
		incoming, err := readMessage(bytes.NewReader(fixed))
		if err != nil || incoming.serial != 7 || incoming.kind != typeSignal {
			t.Errorf("readMessage() = %+v, %v", incoming, err)
		}
	})

	t.Run("invalid messages are refused", func(t *testing.T) {
		little := func(fieldsLength, bodyLength uint32, rest []byte) []byte {
			data := []byte{'l', typeSignal, 0, protocolVersion}
			data = binary.LittleEndian.AppendUint32(data, bodyLength)
			data = binary.LittleEndian.AppendUint32(data, 1)
			data = binary.LittleEndian.AppendUint32(data, fieldsLength)
			return append(data, rest...)
		}
		signatureField := func(signature string) []byte {
			fields := &encoder{order: binary.LittleEndian, data: make([]byte, 12)}
			fields.value("a(yv)", []any{Struct{byte(fieldSignature), Variant{Signature: "g", Value: Signature(signature)}}})
			length := binary.LittleEndian.Uint32(fields.data[12:16])
			data := little(length, 0, fields.data[16:])
			return append(data, make([]byte, (8-len(data)%8)%8)...)
		}
		cases := map[string][]byte{
			"short":          {'l'},
			"version":        {'l', 1, 0, 9, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0},
			"too large":      little(0, maximumMessage, nil),
			"truncated":      little(8, 0, nil),
			"invalid fields": little(8, 0, []byte{9, 9, 9, 9, 9, 9, 9, 9}),
			"signature":      signatureField("("),
			"missing body":   signatureField("s"),
		}
		for name, data := range cases {
			if _, err := readMessage(bytes.NewReader(data)); err == nil {
				t.Errorf("%s: readMessage() succeeded", name)
			}
		}
	})
}

func newFakeBus(t *testing.T, handle func(net.Conn, *bufio.Reader)) *fakeBus {
	t.Helper()
	path := filepath.Join(socketDirectory(t), "bus")
	listener, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		handle(conn, bufio.NewReader(conn))
	}()
	return &fakeBus{address: "unix:path=" + path}
}

// acceptAuthentication accepts the SASL handshake and returns the Hello
// call.
func acceptAuthentication(t *testing.T, conn net.Conn, reader *bufio.Reader) *message {
	reader.ReadString('\n')
	conn.Write([]byte("OK 0123456789abcdef\r\n"))
	reader.ReadString('\n')
	hello, err := readMessage(reader)
	if err != nil {
		t.Errorf("reading Hello: %v", err)
		return &message{}
	}
	return hello
}

// register accepts the authentication and the registration.
func register(t *testing.T, conn net.Conn, reader *bufio.Reader) {
	hello := acceptAuthentication(t, conn, reader)
	answer(t, conn, &message{kind: typeMethodReturn, serial: 1, replySerial: hello.serial, sender: busName, signature: "s", body: []any{":1.1"}})
}

func answer(t *testing.T, conn net.Conn, outgoing *message) {
	data, err := outgoing.marshal()
	if err != nil {
		t.Errorf("marshal() = %v", err)
		return
	}
	conn.Write(data)
}

func dial(t *testing.T, address string) *Conn {
	t.Helper()
	conn, err := Dial(address)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn
}
