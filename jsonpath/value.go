package jsonpath

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
)

// Object is a JSON object that keeps the order of its members, so that
// wildcard and descendant selectors return nodes in document order.
type Object struct {
	Members []Member
}

// Member is a member of an object.
type Member struct {
	Name  string
	Value any
}

// Decode decodes a JSON text into a value for Select: objects become
// *Object, arrays []any, numbers json.Number, and strings, booleans and null
// the values encoding/json uses. Of duplicate member names, the last one is
// kept at the position of the first.
func Decode(text []byte) (any, error) {
	decoder := json.NewDecoder(bytes.NewReader(text))
	decoder.UseNumber()
	value, err := decodeValue(decoder)
	if err != nil {
		return nil, err
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the JSON value")
	}
	return value, nil
}

// Get returns the value of the member name.
func (object *Object) Get(name string) (any, bool) {
	for _, member := range object.Members {
		if member.Name == name {
			return member.Value, true
		}
	}
	return nil, false
}

func decodeValue(decoder *json.Decoder) (any, error) {
	token, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		object := &Object{}
		positions := map[string]int{}
		for decoder.More() {
			nameToken, err := decoder.Token()
			if err != nil {
				return nil, err
			}
			name, _ := nameToken.(string)
			value, err := decodeValue(decoder)
			if err != nil {
				return nil, err
			}
			if idx, ok := positions[name]; ok {
				object.Members[idx].Value = value
				continue
			}
			positions[name] = len(object.Members)
			object.Members = append(object.Members, Member{Name: name, Value: value})
		}
		_, err := decoder.Token()
		return object, err
	case json.Delim('['):
		array := []any{}
		for decoder.More() {
			value, err := decodeValue(decoder)
			if err != nil {
				return nil, err
			}
			array = append(array, value)
		}
		_, err := decoder.Token()
		return array, err
	}
	return token, nil
}
