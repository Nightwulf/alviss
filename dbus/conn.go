package dbus

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Message types and header fields of the D-Bus specification.
const (
	typeMethodCall   = 1
	typeMethodReturn = 2
	typeError        = 3
	typeSignal       = 4

	fieldPath        = 1
	fieldInterface   = 2
	fieldMember      = 3
	fieldErrorName   = 4
	fieldReplySerial = 5
	fieldDestination = 6
	fieldSender      = 7
	fieldSignature   = 8

	protocolVersion = 1
	maximumMessage  = 128 << 20

	busName      = "org.freedesktop.DBus"
	busPath      = ObjectPath("/org/freedesktop/DBus")
	busInterface = "org.freedesktop.DBus"
)

// ErrClosed reports a call on a closed connection.
var ErrClosed = errors.New("dbus: the connection is closed")

// Error is an error reply of a method call.
type Error struct {
	Name    string
	Message string
}

// Conn is a connection to a message bus. It is safe for concurrent use.
type Conn struct {
	conn   net.Conn
	reader *bufio.Reader

	writeMutex sync.Mutex
	mutex      sync.Mutex
	serial     uint32
	pending    map[uint32]chan *message
	signals    map[*Subscription]bool
	err        error
	done       chan struct{}
}

// Subscription receives the bodies of matching signals.
type Subscription struct {
	conn   *Conn
	rule   string
	path   ObjectPath
	iface  string
	member string
	// C receives the bodies of the signals. Signals are dropped while it is
	// full.
	C chan []any
}

type message struct {
	kind        byte
	flags       byte
	serial      uint32
	path        ObjectPath
	iface       string
	member      string
	errorName   string
	replySerial uint32
	destination string
	sender      string
	signature   string
	body        []any
}

// SessionBus connects to the session bus named by DBUS_SESSION_BUS_ADDRESS.
func SessionBus() (*Conn, error) {
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if address == "" {
		return nil, errors.New("dbus: no session bus address")
	}
	return Dial(address)
}

// Dial connects to the bus at address, authenticates with SASL EXTERNAL and
// registers with the bus.
func Dial(address string) (*Conn, error) {
	network, target, err := parseAddress(address)
	if err != nil {
		return nil, err
	}
	socket, err := net.Dial(network, target)
	if err != nil {
		return nil, err
	}
	conn := &Conn{conn: socket, reader: bufio.NewReader(socket), pending: map[uint32]chan *message{}, signals: map[*Subscription]bool{}, done: make(chan struct{})}
	if err := conn.authenticate(); err != nil {
		socket.Close()
		return nil, err
	}
	go conn.receive()
	if _, err := conn.Call(context.Background(), busName, busPath, busInterface, "Hello"); err != nil {
		conn.Close()
		return nil, err
	}
	return conn, nil
}

// Error implements error.
func (err *Error) Error() string {
	return fmt.Sprintf("dbus: %s: %s", err.Name, err.Message)
}

// Call calls the method member of iface on the object path of destination
// with args, whose signature is derived from their types, and returns the
// body of the reply.
func (conn *Conn) Call(ctx context.Context, destination string, path ObjectPath, iface, member string, args ...any) ([]any, error) {
	signature := ""
	for _, arg := range args {
		inner, err := SignatureOf(arg)
		if err != nil {
			return nil, err
		}
		signature += inner
	}
	reply := make(chan *message, 1)
	conn.mutex.Lock()
	if conn.err != nil {
		conn.mutex.Unlock()
		return nil, conn.err
	}
	conn.serial++
	serial := conn.serial
	conn.pending[serial] = reply
	conn.mutex.Unlock()
	defer func() {
		conn.mutex.Lock()
		delete(conn.pending, serial)
		conn.mutex.Unlock()
	}()
	call := &message{kind: typeMethodCall, serial: serial, path: path, iface: iface, member: member, destination: destination, signature: signature, body: args}
	if err := conn.send(call); err != nil {
		return nil, err
	}
	select {
	case answer := <-reply:
		if answer == nil {
			return nil, conn.failure()
		}
		if answer.kind == typeError {
			text := ""
			if len(answer.body) > 0 {
				text, _ = answer.body[0].(string)
			}
			return nil, &Error{Name: answer.errorName, Message: text}
		}
		return answer.body, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Subscribe subscribes to the signal member of iface sent by the object
// path, registering a match rule with the bus.
func (conn *Conn) Subscribe(ctx context.Context, path ObjectPath, iface, member string) (*Subscription, error) {
	rule := fmt.Sprintf("type='signal',path='%s',interface='%s',member='%s'", path, iface, member)
	subscription := &Subscription{conn: conn, rule: rule, path: path, iface: iface, member: member, C: make(chan []any, 16)}
	conn.mutex.Lock()
	conn.signals[subscription] = true
	conn.mutex.Unlock()
	if _, err := conn.Call(ctx, busName, busPath, busInterface, "AddMatch", rule); err != nil {
		conn.mutex.Lock()
		delete(conn.signals, subscription)
		conn.mutex.Unlock()
		return nil, err
	}
	return subscription, nil
}

// Close closes the connection. Pending calls fail with ErrClosed.
func (conn *Conn) Close() error {
	conn.mutex.Lock()
	if conn.err == nil {
		conn.err = ErrClosed
	}
	conn.mutex.Unlock()
	return conn.conn.Close()
}

// Done is closed when the connection ends.
func (conn *Conn) Done() <-chan struct{} {
	return conn.done
}

// Cancel removes the subscription and its match rule.
func (subscription *Subscription) Cancel(ctx context.Context) {
	conn := subscription.conn
	conn.mutex.Lock()
	delete(conn.signals, subscription)
	conn.mutex.Unlock()
	conn.Call(ctx, busName, busPath, busInterface, "RemoveMatch", subscription.rule)
}

// authenticate performs SASL EXTERNAL with the user identifier.
func (conn *Conn) authenticate() error {
	uid := hex.EncodeToString([]byte(strconv.Itoa(os.Getuid())))
	if _, err := conn.conn.Write([]byte("\x00AUTH EXTERNAL " + uid + "\r\n")); err != nil {
		return err
	}
	line, err := conn.reader.ReadString('\n')
	if err != nil {
		return err
	}
	if !strings.HasPrefix(line, "OK ") {
		return fmt.Errorf("dbus: authentication failed: %s", strings.TrimSpace(line))
	}
	_, err = conn.conn.Write([]byte("BEGIN\r\n"))
	return err
}

func (conn *Conn) send(outgoing *message) error {
	data, err := outgoing.marshal()
	if err != nil {
		return err
	}
	conn.writeMutex.Lock()
	defer conn.writeMutex.Unlock()
	_, err = conn.conn.Write(data)
	return err
}

// receive reads messages until the connection ends and hands replies to
// their calls and signals to their subscriptions.
func (conn *Conn) receive() {
	defer close(conn.done)
	for {
		incoming, err := readMessage(conn.reader)
		if err != nil {
			conn.mutex.Lock()
			if conn.err == nil {
				conn.err = err
			}
			for serial, reply := range conn.pending {
				close(reply)
				delete(conn.pending, serial)
			}
			conn.mutex.Unlock()
			return
		}
		conn.mutex.Lock()
		switch incoming.kind {
		case typeMethodReturn, typeError:
			if reply, ok := conn.pending[incoming.replySerial]; ok {
				reply <- incoming
				delete(conn.pending, incoming.replySerial)
			}
		case typeSignal:
			for subscription := range conn.signals {
				if subscription.path == incoming.path && subscription.iface == incoming.iface && subscription.member == incoming.member {
					select {
					case subscription.C <- incoming.body:
					default:
					}
				}
			}
		}
		conn.mutex.Unlock()
	}
}

func (conn *Conn) failure() error {
	conn.mutex.Lock()
	defer conn.mutex.Unlock()
	if conn.err != nil {
		return conn.err
	}
	// not testable: pending calls are failed only after receive has set
	// conn.err.
	return ErrClosed
}

// marshal encodes the message in little-endian byte order.
func (outgoing *message) marshal() ([]byte, error) {
	body := &encoder{order: binary.LittleEndian}
	types, err := splitSignature(outgoing.signature)
	if err != nil {
		return nil, err
	}
	if len(types) != len(outgoing.body) {
		return nil, fmt.Errorf("%w: %d values for %q", errSignature, len(outgoing.body), outgoing.signature)
	}
	for idx, value := range outgoing.body {
		if err := body.value(types[idx], value); err != nil {
			return nil, err
		}
	}
	fields := []any{}
	field := func(code byte, signature string, value any) {
		fields = append(fields, Struct{code, Variant{Signature: Signature(signature), Value: value}})
	}
	if outgoing.path != "" {
		field(fieldPath, "o", outgoing.path)
	}
	if outgoing.iface != "" {
		field(fieldInterface, "s", outgoing.iface)
	}
	if outgoing.member != "" {
		field(fieldMember, "s", outgoing.member)
	}
	if outgoing.errorName != "" {
		field(fieldErrorName, "s", outgoing.errorName)
	}
	if outgoing.replySerial != 0 {
		field(fieldReplySerial, "u", outgoing.replySerial)
	}
	if outgoing.destination != "" {
		field(fieldDestination, "s", outgoing.destination)
	}
	if outgoing.sender != "" {
		field(fieldSender, "s", outgoing.sender)
	}
	if outgoing.signature != "" {
		field(fieldSignature, "g", Signature(outgoing.signature))
	}
	header := &encoder{order: binary.LittleEndian}
	header.data = append(header.data, 'l', outgoing.kind, outgoing.flags, protocolVersion)
	header.uint32(uint32(len(body.data)))
	header.uint32(outgoing.serial)
	if err := header.value("a(yv)", fields); err != nil {
		return nil, err
	}
	header.align(8)
	return append(header.data, body.data...), nil
}

// readMessage reads one message in either byte order.
func readMessage(reader io.Reader) (*message, error) {
	fixed := make([]byte, 16)
	if _, err := io.ReadFull(reader, fixed); err != nil {
		return nil, err
	}
	var order binary.ByteOrder
	switch fixed[0] {
	case 'l':
		order = binary.LittleEndian
	case 'B':
		order = binary.BigEndian
	default:
		return nil, fmt.Errorf("dbus: invalid byte order %q", fixed[0])
	}
	if fixed[3] != protocolVersion {
		return nil, fmt.Errorf("dbus: unsupported protocol version %d", fixed[3])
	}
	bodyLength := int(order.Uint32(fixed[4:]))
	fieldsLength := int(order.Uint32(fixed[12:]))
	headerLength := 16 + fieldsLength
	headerLength += (8 - headerLength%8) % 8
	if headerLength+bodyLength > maximumMessage {
		return nil, errors.New("dbus: message too large")
	}
	data := make([]byte, headerLength+bodyLength)
	copy(data, fixed)
	if _, err := io.ReadFull(reader, data[16:]); err != nil {
		return nil, err
	}
	incoming := &message{kind: fixed[1], flags: fixed[2], serial: order.Uint32(fixed[8:])}
	header := &decoder{order: order, data: data[:16+fieldsLength], position: 12}
	fields, err := header.value("a(yv)")
	if err != nil {
		return nil, err
	}
	for _, entry := range fields.([]any) {
		pair := entry.(Struct)
		code, value := pair[0].(byte), pair[1].(Variant).Value
		switch code {
		case fieldPath:
			incoming.path, _ = value.(ObjectPath)
		case fieldInterface:
			incoming.iface, _ = value.(string)
		case fieldMember:
			incoming.member, _ = value.(string)
		case fieldErrorName:
			incoming.errorName, _ = value.(string)
		case fieldReplySerial:
			incoming.replySerial, _ = value.(uint32)
		case fieldDestination:
			incoming.destination, _ = value.(string)
		case fieldSender:
			incoming.sender, _ = value.(string)
		case fieldSignature:
			signature, _ := value.(Signature)
			incoming.signature = string(signature)
		}
	}
	types, err := splitSignature(incoming.signature)
	if err != nil {
		return nil, err
	}
	body := &decoder{order: order, data: data, position: headerLength}
	for _, signature := range types {
		value, err := body.value(signature)
		if err != nil {
			return nil, err
		}
		incoming.body = append(incoming.body, value)
	}
	return incoming, nil
}

// parseAddress returns the network and address of the first unix transport
// in a D-Bus server address.
func parseAddress(address string) (string, string, error) {
	for _, entry := range strings.Split(address, ";") {
		transport, parameters, found := strings.Cut(entry, ":")
		if !found || transport != "unix" {
			continue
		}
		for _, parameter := range strings.Split(parameters, ",") {
			key, value, _ := strings.Cut(parameter, "=")
			unescaped, err := unescapeAddress(value)
			if err != nil {
				return "", "", err
			}
			switch key {
			case "path":
				return "unix", unescaped, nil
			case "abstract":
				return "unix", "@" + unescaped, nil
			}
		}
	}
	return "", "", fmt.Errorf("dbus: no supported transport in %q", address)
}

func unescapeAddress(value string) (string, error) {
	var result strings.Builder
	for idx := 0; idx < len(value); idx++ {
		if value[idx] != '%' {
			result.WriteByte(value[idx])
			continue
		}
		if idx+2 >= len(value) {
			return "", fmt.Errorf("dbus: invalid escape in %q", value)
		}
		decoded, err := hex.DecodeString(value[idx+1 : idx+3])
		if err != nil {
			return "", err
		}
		result.Write(decoded)
		idx += 2
	}
	return result.String(), nil
}
