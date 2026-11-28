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

func TestAddress(test *testing.T) {
	test.Run("SEC-003/the textual address joins the four identifiers", func(test *testing.T) {
		text := testAddress.String()
		if text != "01JDX3K7Q4N9V8R2T6W5Y1Z0AB/01JDX3K7Q4N9V8R2T6W5Y1Z0AC/01JDX3K7Q4N9V8R2T6W5Y1Z0AF/01JDX3K7Q4N9V8R2T6W5Y1Z0AE" {
			test.Errorf("String() = %q", text)
		}
		parsed, err := ParseAddress(text)
		if err != nil || parsed != testAddress {
			test.Errorf("ParseAddress() = %+v, %v", parsed, err)
		}
		for _, invalid := range []string{"", "a/b/c", text + "/x", "01JDX3K7Q4N9V8R2T6W5Y1Z0AB/x/y/z"} {
			if _, err := ParseAddress(invalid); err == nil {
				test.Errorf("ParseAddress(%q) error = nil", invalid)
			}
		}
	})

	test.Run("the label names workspace, API, environment and secret", func(test *testing.T) {
		label := Label{Workspace: "Work", API: "Shop", Environment: "staging", Secret: "password"}
		if label.String() != "Alviss: Work/Shop/staging/password" {
			test.Errorf("String() = %q", label.String())
		}
	})
}

func TestMemory(test *testing.T) {
	memory := NewMemory()
	ctx := context.Background()
	if _, found, _ := memory.Get(ctx, testAddress); found {
		test.Error("an empty store has a value")
	}
	memory.Set(ctx, testAddress, Label{}, "value")
	if value, found, _ := memory.Get(ctx, testAddress); !found || value != "value" {
		test.Errorf("Get() = %q, %v", value, found)
	}
	memory.Delete(ctx, testAddress)
	if memory.Len() != 0 {
		test.Error("Delete() kept the value")
	}
}
