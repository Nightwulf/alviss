// Package dbus is a minimal D-Bus client covering only what the Secret
// Service backend needs: connecting to the session bus with SASL EXTERNAL,
// marshalling the required types, calling methods and receiving signals.
package dbus

import (
	"encoding/binary"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"unicode/utf8"
)

// errSignature reports a signature or value this package does not support.
var errSignature = errors.New("dbus: unsupported signature")

// ObjectPath is a D-Bus object path (type code o).
type ObjectPath string

// Signature is a D-Bus type signature (type code g).
type Signature string

// Variant is a value together with its signature (type code v).
type Variant struct {
	Signature Signature
	Value     any
}

// Struct is a D-Bus struct, its fields in order.
type Struct []any

// byteOrder writes into and appends to byte slices.
type byteOrder interface {
	binary.ByteOrder
	binary.AppendByteOrder
}

// encoder appends marshalled values to data. Alignment is relative to the
// start of data, which is the start of the message.
type encoder struct {
	order byteOrder
	data  []byte
}

// decoder reads marshalled values from data starting at position.
type decoder struct {
	order    binary.ByteOrder
	data     []byte
	position int
}

// value appends value according to the single complete type signature.
func (enc *encoder) value(signature string, value any) error {
	switch signature[0] {
	case 'y':
		number, ok := value.(byte)
		if !ok {
			return mismatch(signature, value)
		}
		enc.data = append(enc.data, number)
	case 'b':
		flag, ok := value.(bool)
		if !ok {
			return mismatch(signature, value)
		}
		number := uint32(0)
		if flag {
			number = 1
		}
		enc.uint32(number)
	case 'i':
		number, ok := value.(int32)
		if !ok {
			return mismatch(signature, value)
		}
		enc.uint32(uint32(number))
	case 'u':
		number, ok := value.(uint32)
		if !ok {
			return mismatch(signature, value)
		}
		enc.uint32(number)
	case 't':
		number, ok := value.(uint64)
		if !ok {
			return mismatch(signature, value)
		}
		enc.align(8)
		enc.data = enc.order.AppendUint64(enc.data, number)
	case 's', 'o':
		text, ok := stringValue(value)
		if !ok {
			return mismatch(signature, value)
		}
		enc.uint32(uint32(len(text)))
		enc.data = append(append(enc.data, text...), 0)
	case 'g':
		text, ok := value.(Signature)
		if !ok || len(text) > 255 {
			return mismatch(signature, value)
		}
		enc.signature(string(text))
	case 'v':
		variant, ok := value.(Variant)
		if !ok {
			return mismatch(signature, value)
		}
		enc.signature(string(variant.Signature))
		return enc.value(string(variant.Signature), variant.Value)
	case 'a':
		return enc.array(signature[1:], value)
	case '(':
		fields, ok := value.(Struct)
		if !ok {
			return mismatch(signature, value)
		}
		enc.align(8)
		types, err := splitSignature(signature[1 : len(signature)-1])
		if err != nil {
			return err
		}
		if len(types) != len(fields) {
			return mismatch(signature, value)
		}
		for idx, field := range fields {
			if err := enc.value(types[idx], field); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("%w: %q", errSignature, signature)
	}
	return nil
}

// array appends an array whose elements have the signature element.
func (enc *encoder) array(element string, value any) error {
	enc.align(4)
	lengthAt := len(enc.data)
	enc.uint32(0)
	enc.align(alignment(element))
	start := len(enc.data)
	switch {
	case element == "y":
		bytes, ok := value.([]byte)
		if !ok {
			return mismatch("a"+element, value)
		}
		enc.data = append(enc.data, bytes...)
	case element[0] == '{':
		types, err := splitSignature(element[1 : len(element)-1])
		if err != nil || len(types) != 2 {
			return fmt.Errorf("%w: %q", errSignature, element)
		}
		entries := reflect.ValueOf(value)
		if entries.Kind() != reflect.Map {
			return mismatch("a"+element, value)
		}
		keys := entries.MapKeys()
		sort.Slice(keys, func(left, right int) bool { return fmt.Sprint(keys[left]) < fmt.Sprint(keys[right]) })
		for _, key := range keys {
			enc.align(8)
			if err := enc.value(types[0], key.Interface()); err != nil {
				return err
			}
			if err := enc.value(types[1], entries.MapIndex(key).Interface()); err != nil {
				return err
			}
		}
	default:
		items := reflect.ValueOf(value)
		if items.Kind() != reflect.Slice {
			return mismatch("a"+element, value)
		}
		for idx := range items.Len() {
			if err := enc.value(element, items.Index(idx).Interface()); err != nil {
				return err
			}
		}
	}
	enc.order.PutUint32(enc.data[lengthAt:], uint32(len(enc.data)-start))
	return nil
}

func (enc *encoder) uint32(number uint32) {
	enc.align(4)
	enc.data = enc.order.AppendUint32(enc.data, number)
}

func (enc *encoder) signature(text string) {
	enc.data = append(append(append(enc.data, byte(len(text))), text...), 0)
}

func (enc *encoder) align(boundary int) {
	for len(enc.data)%boundary != 0 {
		enc.data = append(enc.data, 0)
	}
}

// value reads a value of the single complete type signature.
func (dec *decoder) value(signature string) (any, error) {
	switch signature[0] {
	case 'y':
		if err := dec.need(1); err != nil {
			return nil, err
		}
		number := dec.data[dec.position]
		dec.position++
		return number, nil
	case 'b':
		number, err := dec.uint32()
		if err != nil || number > 1 {
			return nil, dec.fail("invalid boolean")
		}
		return number == 1, nil
	case 'i':
		number, err := dec.uint32()
		return int32(number), err
	case 'u':
		return dec.uint32()
	case 't':
		dec.align(8)
		if err := dec.need(8); err != nil {
			return nil, err
		}
		number := dec.order.Uint64(dec.data[dec.position:])
		dec.position += 8
		return number, nil
	case 's', 'o':
		length, err := dec.uint32()
		if err != nil {
			return nil, err
		}
		text, err := dec.text(int(length))
		if signature[0] == 'o' {
			return ObjectPath(text), err
		}
		return text, err
	case 'g':
		return dec.signature()
	case 'v':
		inner, err := dec.signature()
		if err != nil {
			return nil, err
		}
		if _, err := splitSignature(string(inner)); err != nil {
			return nil, err
		}
		value, err := dec.value(string(inner))
		return Variant{Signature: inner, Value: value}, err
	case 'a':
		return dec.array(signature[1:])
	case '(':
		dec.align(8)
		types, err := splitSignature(signature[1 : len(signature)-1])
		if err != nil {
			return nil, err
		}
		fields := make(Struct, 0, len(types))
		for _, field := range types {
			value, err := dec.value(field)
			if err != nil {
				return nil, err
			}
			fields = append(fields, value)
		}
		return fields, nil
	}
	return nil, fmt.Errorf("%w: %q", errSignature, signature)
}

// array reads an array: []byte for bytes, map[any]any for dictionaries and
// []any otherwise.
func (dec *decoder) array(element string) (any, error) {
	length, err := dec.uint32()
	if err != nil {
		return nil, err
	}
	dec.align(alignment(element))
	end := dec.position + int(length)
	if end > len(dec.data) {
		return nil, dec.fail("array exceeds the message")
	}
	switch {
	case element == "y":
		bytes := make([]byte, end-dec.position)
		copy(bytes, dec.data[dec.position:end])
		dec.position = end
		return bytes, nil
	case element[0] == '{':
		types, err := splitSignature(element[1 : len(element)-1])
		if err != nil || len(types) != 2 {
			return nil, fmt.Errorf("%w: %q", errSignature, element)
		}
		entries := map[any]any{}
		for dec.position < end {
			dec.align(8)
			key, err := dec.value(types[0])
			if err != nil {
				return nil, err
			}
			value, err := dec.value(types[1])
			if err != nil {
				return nil, err
			}
			entries[key] = value
		}
		return entries, nil
	}
	items := []any{}
	for dec.position < end {
		item, err := dec.value(element)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func (dec *decoder) uint32() (uint32, error) {
	dec.align(4)
	if err := dec.need(4); err != nil {
		return 0, err
	}
	number := dec.order.Uint32(dec.data[dec.position:])
	dec.position += 4
	return number, nil
}

func (dec *decoder) signature() (Signature, error) {
	if err := dec.need(1); err != nil {
		return "", err
	}
	length := int(dec.data[dec.position])
	dec.position++
	text, err := dec.text(length)
	return Signature(text), err
}

// text reads length bytes followed by a terminating zero.
func (dec *decoder) text(length int) (string, error) {
	if err := dec.need(length + 1); err != nil {
		return "", err
	}
	text := string(dec.data[dec.position : dec.position+length])
	if dec.data[dec.position+length] != 0 || !utf8.ValidString(text) {
		return "", dec.fail("invalid string")
	}
	dec.position += length + 1
	return text, nil
}

func (dec *decoder) align(boundary int) {
	for dec.position%boundary != 0 {
		dec.position++
	}
}

func (dec *decoder) need(count int) error {
	if dec.position+count > len(dec.data) {
		return dec.fail("unexpected end of the message")
	}
	return nil
}

func (dec *decoder) fail(cause string) error {
	return fmt.Errorf("dbus: %s at offset %d", cause, dec.position)
}

// MakeVariant returns value as variant with its signature.
func MakeVariant(value any) (Variant, error) {
	signature, err := SignatureOf(value)
	return Variant{Signature: Signature(signature), Value: value}, err
}

// SignatureOf returns the signature of value, which must be one of the types
// this package marshals.
func SignatureOf(value any) (string, error) {
	switch typed := value.(type) {
	case byte:
		return "y", nil
	case bool:
		return "b", nil
	case int32:
		return "i", nil
	case uint32:
		return "u", nil
	case uint64:
		return "t", nil
	case string:
		return "s", nil
	case ObjectPath:
		return "o", nil
	case Signature:
		return "g", nil
	case Variant:
		return "v", nil
	case []byte:
		return "ay", nil
	case []string:
		return "as", nil
	case []ObjectPath:
		return "ao", nil
	case map[string]string:
		return "a{ss}", nil
	case map[string]Variant:
		return "a{sv}", nil
	case Struct:
		signature := "("
		for _, field := range typed {
			inner, err := SignatureOf(field)
			if err != nil {
				return "", err
			}
			signature += inner
		}
		return signature + ")", nil
	}
	return "", fmt.Errorf("%w: value of type %T", errSignature, value)
}

// splitSignature splits a signature into its single complete types.
func splitSignature(signature string) ([]string, error) {
	var types []string
	for signature != "" {
		length, err := completeType(signature)
		if err != nil {
			return nil, err
		}
		types = append(types, signature[:length])
		signature = signature[length:]
	}
	return types, nil
}

// completeType returns the length of the single complete type at the start
// of signature.
func completeType(signature string) (int, error) {
	if signature == "" {
		return 0, fmt.Errorf("%w: incomplete", errSignature)
	}
	switch signature[0] {
	case 'y', 'b', 'i', 'u', 't', 's', 'o', 'g', 'v':
		return 1, nil
	case 'a':
		length, err := completeType(signature[1:])
		return length + 1, err
	case '(', '{':
		closing := byte(')')
		if signature[0] == '{' {
			closing = '}'
		}
		position := 1
		for position < len(signature) && signature[position] != closing {
			length, err := completeType(signature[position:])
			if err != nil {
				return 0, err
			}
			position += length
		}
		if position >= len(signature) || position == 1 {
			return 0, fmt.Errorf("%w: unbalanced %q", errSignature, signature)
		}
		return position + 1, nil
	}
	return 0, fmt.Errorf("%w: %q", errSignature, signature)
}

func alignment(signature string) int {
	switch signature[0] {
	case 'y', 'g', 'v':
		return 1
	case 't', '(', '{':
		return 8
	}
	return 4
}

func stringValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case ObjectPath:
		return string(typed), true
	}
	return "", false
}

func mismatch(signature string, value any) error {
	return fmt.Errorf("%w: value of type %T for %q", errSignature, value, signature)
}
