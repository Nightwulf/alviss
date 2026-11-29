package secret

import (
	"context"
	"testing"
)

var testAddress = Address{
	Workspace:   "01JDX3K7Q4N9V8R2T6W5Y1Z0AB",
	API:         "01JDX3K7Q4N9V8R2T6W5Y1Z0AC",
	Environment: "01JDX3K7Q4N9V8R2T6W5Y1Z0AF",
	Secret:      "01JDX3K7Q4N9V8R2T6W5Y1Z0AE",
}

func TestAddress(t *testing.T) {
	t.Run("SEC-003/the textual address joins the four identifiers", func(t *testing.T) {
		text := testAddress.String()
		if text != "01JDX3K7Q4N9V8R2T6W5Y1Z0AB/01JDX3K7Q4N9V8R2T6W5Y1Z0AC/01JDX3K7Q4N9V8R2T6W5Y1Z0AF/01JDX3K7Q4N9V8R2T6W5Y1Z0AE" {
			t.Errorf("String() = %q", text)
		}
		parsed, err := ParseAddress(text)
		if err != nil || parsed != testAddress {
			t.Errorf("ParseAddress() = %+v, %v", parsed, err)
		}
		for _, invalid := range []string{"", "a/b/c", text + "/x", "01JDX3K7Q4N9V8R2T6W5Y1Z0AB/x/y/z"} {
			if _, err := ParseAddress(invalid); err == nil {
				t.Errorf("ParseAddress(%q) error = nil", invalid)
			}
		}
	})

	t.Run("the label names workspace, API, environment and secret", func(t *testing.T) {
		label := Label{Workspace: "Work", API: "Shop", Environment: "staging", Secret: "password"}
		if label.String() != "Alviss: Work/Shop/staging/password" {
			t.Errorf("String() = %q", label.String())
		}
	})
}

func TestMemory(t *testing.T) {
	memory := NewMemory()
	ctx := context.Background()
	if _, found, _ := memory.Get(ctx, testAddress); found {
		t.Error("an empty store has a value")
	}
	memory.Set(ctx, testAddress, Label{}, "value")
	if value, found, _ := memory.Get(ctx, testAddress); !found || value != "value" {
		t.Errorf("Get() = %q, %v", value, found)
	}
	memory.Delete(ctx, testAddress)
	if memory.Len() != 0 {
		t.Error("Delete() kept the value")
	}
}
