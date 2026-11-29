package dbus

import (
	"encoding/binary"
	"reflect"
	"testing"
)

func TestEncodeEdges(t *testing.T) {
	t.Run("integers of every width are encoded and decoded", func(t *testing.T) {
		for signature, value := range map[string]any{"i": int32(-5), "t": uint64(1) << 40, "y": byte(7)} {
			enc := &encoder{order: binary.LittleEndian}
			if err := enc.value(signature, value); err != nil {
				t.Fatalf("%s: encode error = %v", signature, err)
			}
			dec := &decoder{order: binary.LittleEndian, data: enc.data}
			if got, err := dec.value(signature); err != nil || got != value {
				t.Errorf("%s: decoded %v, %v", signature, got, err)
			}
		}
	})

	t.Run("dictionaries are encoded in a fixed order", func(t *testing.T) {
		enc := &encoder{order: binary.LittleEndian}
		if err := enc.value("a{ss}", map[string]string{"b": "2", "a": "1"}); err != nil {
			t.Fatal(err)
		}
		dec := &decoder{order: binary.LittleEndian, data: enc.data}
		if got, err := dec.value("a{ss}"); err != nil || !reflect.DeepEqual(got, map[any]any{"a": "1", "b": "2"}) {
			t.Errorf("decoded %v, %v", got, err)
		}
	})

	t.Run("values that do not match their signature are refused", func(t *testing.T) {
		long := make([]byte, 256)
		for idx := range long {
			long[idx] = 'y'
		}
		cases := []struct {
			signature string
			value     any
		}{
			{"y", "x"}, {"b", "x"}, {"i", "x"}, {"u", "x"}, {"t", "x"}, {"s", 5}, {"g", "x"}, {"g", Signature(long)}, {"v", "x"},
			{"(s)", "x"}, {"(z)", Struct{1}}, {"(ss)", Struct{"a"}}, {"z", 1},
			{"ay", "x"}, {"a{s}", map[string]string{}}, {"a{ss}", "x"}, {"a{ss}", map[int]string{1: "x"}},
			{"a{ss}", map[string]int{"x": 1}}, {"as", "x"}, {"as", []int{1}},
		}
		for _, entry := range cases {
			if err := (&encoder{order: binary.LittleEndian}).value(entry.signature, entry.value); err == nil {
				t.Errorf("value(%q, %v) succeeded", entry.signature, entry.value)
			}
		}
	})
}

func TestDecodeEdges(t *testing.T) {
	t.Run("truncated and invalid data is refused", func(t *testing.T) {
		zeros := make([]byte, 8)
		cases := []struct {
			signature string
			data      []byte
		}{
			{"y", nil}, {"b", []byte{2, 0, 0, 0}}, {"t", []byte{1}}, {"s", nil}, {"g", nil}, {"v", nil},
			{"v", []byte{1, '(', 0}}, {"z", zeros}, {"a", nil}, {"as", nil}, {"as", []byte{9, 0, 0, 0}},
			{"a{s}", zeros}, {"a{ss}", []byte{8, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 'a', 1, 0, 0}},
			{"a{ss}", []byte{16, 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, 0, 'a', 0, 0, 0, 1, 0, 0, 0, 'b', 1, 0, 0}},
			{"s", []byte{1, 0, 0, 0, 'a', 1}}, {"(z)", zeros}, {"as", []byte{4, 0, 0, 0, 9, 0, 0, 0}},
		}
		for _, entry := range cases {
			if value, err := (&decoder{order: binary.LittleEndian, data: entry.data}).value(entry.signature); err == nil {
				t.Errorf("value(%q) from %v = %v", entry.signature, entry.data, value)
			}
		}
	})
}

func TestSignatures(t *testing.T) {
	t.Run("signatures are derived from values", func(t *testing.T) {
		cases := map[string]any{"y": byte(1), "i": int32(1), "t": uint64(1), "ao": []ObjectPath{"/"}, "(sy)": Struct{"a", byte(1)}}
		for want, value := range cases {
			if got, err := SignatureOf(value); err != nil || got != want {
				t.Errorf("SignatureOf(%v) = %q, %v", value, got, err)
			}
		}
		if _, err := SignatureOf(Struct{1.5}); err == nil {
			t.Error("a struct with an unsupported field was accepted")
		}
	})

	t.Run("variants carry the signature of their value", func(t *testing.T) {
		if variant, err := MakeVariant("x"); err != nil || variant.Signature != "s" {
			t.Errorf("MakeVariant() = %v, %v", variant, err)
		}
	})

	t.Run("dictionary and struct signatures are complete types", func(t *testing.T) {
		if types, err := splitSignature("a{sv}(us)"); err != nil || !reflect.DeepEqual(types, []string{"a{sv}", "(us)"}) {
			t.Errorf("splitSignature() = %v, %v", types, err)
		}
		for _, signature := range []string{"(z)", "(s", "()", "a"} {
			if _, err := splitSignature(signature); err == nil {
				t.Errorf("splitSignature(%q) succeeded", signature)
			}
		}
	})
}
