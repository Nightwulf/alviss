package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"nightwulf.org/alviss/model"
)

func TestDecodeEdges(t *testing.T) {
	complete := string(readGolden(t, "complete.json"))
	cases := map[string][2]string{
		"an API that is no object":                {`"apis": [`, `"apis": [1,`},
		"a name that is no string":                {`"name": "Shop API"`, `"name": 1`},
		"a timeout that is no integer":            {`"timeout_ms": 5000`, `"timeout_ms": "x"`},
		"a timeout that is no int":                {`"timeout_ms": 5000`, `"timeout_ms": 1.5`},
		"headers that are no array":               {`"suppress_headers": [`, `"suppress_headers": 1, "x": [`},
		"an empty method":                         {`"method": "PUT"`, `"method": ""`},
		"a text part with path":                   {`"kind": "text", "value": "a file"`, `"kind": "text", "value": "a", "path": "p"`},
		"a file part with value":                  {`"kind": "file",`, `"kind": "file", "value": "v",`},
		"a member of another body type":           {`"type": "binary", "path"`, `"type": "binary", "lines": [], "path"`},
		"a reference with an invalid id":          {`"user@01JDX3K7Q4N9V8R2T6W5Y1Z003"`, `"user@bad"`},
		"an action with an invalid request":       {`"from": "01JDX3K7Q4N9V8R2T6W5Y1Z009"`, `"from": "bad"`},
		"a body action without source expression": {`"source_expression": "$.orders[0].id",`, ``},
		"an action with an unknown target":        {`"target": "header",`, `"target": "cookie",`},
		"a chain referring to a request twice": {`"01JDX3K7Q4N9V8R2T6W5Y1Z009",
            "01JDX3K7Q4N9V8R2T6W5Y1Z008"`, `"01JDX3K7Q4N9V8R2T6W5Y1Z009",
            "01JDX3K7Q4N9V8R2T6W5Y1Z009"`},
		"a chain referring to no request of the API": {`"01JDX3K7Q4N9V8R2T6W5Y1Z009",
            "01JDX3K7Q4N9V8R2T6W5Y1Z008"`, `"01JDX3K7Q4N9V8R2T6W5Y1Z009",
            "01JDX3K7Q4N9V8R2T6W5Y1Z0C9"`},
		"a chain referring to an invalid identifier": {`"requests": [
            "01JDX3K7Q4N9V8R2T6W5Y1Z009"`, `"requests": [
            "bad"`},
		"a chain containing items":    {`"name": "Orders",`, `"name": "Orders", "items": [],`},
		"a group in schema version 2": {`"kind": "chain"`, `"kind": "group"`},
		"a duplicate chain name": {`"items": [
        {
          "kind": "request",`, `"items": [
        { "kind": "chain", "id": "01JDX3K7Q4N9V8R2T6W5Y1Z0C3", "name": "Orders", "requests": [] },
        {
          "kind": "request",`},
		"a warn before execute that is no boolean": {`"warn_before_execute": true`, `"warn_before_execute": 1`},
	}
	for name, change := range cases {
		t.Run("WS-021/"+name+" is rejected", func(t *testing.T) {
			text := strings.Replace(complete, change[0], change[1], 1)
			if text == complete {
				t.Fatalf("%q not found", change[0])
			}
			if _, err := Decode([]byte(text)); err == nil {
				t.Error("Decode() succeeded")
			}
		})
	}
	t.Run("WS-021/a document that is no object is rejected", func(t *testing.T) {
		if _, err := Decode([]byte(`[]`)); err == nil {
			t.Error("Decode() succeeded")
		}
	})
}

func TestDecodeDuplicates(t *testing.T) {
	complete := string(readGolden(t, "complete.json"))
	cases := map[string][2]string{
		"environments that are no array": {`"environments": [],`, `"environments": 1,`},
		"a duplicate environment name": {`"environments": [],`, `"environments": [{"id": "01JDX3K7Q4N9V8R2T6W5Y1Z0A1", "name": "x", "values": []},
			{"id": "01JDX3K7Q4N9V8R2T6W5Y1Z0A2", "name": "x", "values": []}],`},
		"a duplicate variable name":   {`"variables": [],`, `"variables": [{"id": "01JDX3K7Q4N9V8R2T6W5Y1Z0A3", "name": "v"}, {"id": "01JDX3K7Q4N9V8R2T6W5Y1Z0A4", "name": "v"}],`},
		"a duplicate extraction name": {`"name": "location",`, `"name": "status",`},
		"an auth that is no object": {`"auth": {
        "type": "basic",
        "username": "{{env.user@01JDX3K7Q4N9V8R2T6W5Y1Z003}}",
        "password": "fake"
      },`, `"auth": 1,`},
		"a status extraction with expression": {`"source": "status" }`, `"source": "status", "expression": "x" }`},
	}
	for name, change := range cases {
		t.Run("WS-021/"+name+" is rejected", func(t *testing.T) {
			text := strings.Replace(complete, change[0], change[1], 1)
			if text == complete {
				t.Fatalf("%q not found", change[0])
			}
			if _, err := Decode([]byte(text)); err == nil {
				t.Error("Decode() succeeded")
			}
		})
	}
}

func TestEncodeEdges(t *testing.T) {
	t.Run("WS-018/an API without base environment is written with an empty one", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "complete.json"))
		workspace.APIs[1].BaseEnvironment = nil
		if encoded := string(Encode(workspace)); !strings.Contains(encoded, `"base_environment": {}`) {
			t.Errorf("encoded:\n%s", encoded)
		}
	})

	t.Run("WS-018/a body of unknown type is written with its type only", func(t *testing.T) {
		workspace := mustDecode(t, readGolden(t, "complete.json"))
		request := workspace.Request("01JDX3K7Q4N9V8R2T6W5Y1Z014")
		values := request.Values.Saved()
		values.Body = model.Body{Type: "custom", Path: "ignored"}
		request.Values = model.NewTracked(values)
		if encoded := string(Encode(workspace)); !strings.Contains(encoded, `"body": { "type": "custom" }`) {
			t.Errorf("encoded:\n%s", encoded)
		}
	})

	t.Run("an unsupported scalar is a defect", func(t *testing.T) {
		defer func() {
			if recover() == nil {
				t.Error("scalar() did not panic")
			}
		}()
		scalar(1.5)
	})

	t.Run("WS-018/control characters are escaped", func(t *testing.T) {
		if got := quote("\b\f\n\r\x01"); got != `"\b\f\n\r\u0001"` {
			t.Errorf("quote() = %s", got)
		}
	})

	t.Run("WS-021/an error without path names line and column only", func(t *testing.T) {
		_, err := parseDocument([]byte("x"))
		if err == nil || err.Error() != "line 1, column 1: expected a value" {
			t.Errorf("error = %v", err)
		}
	})
}

func TestMigrationErrors(t *testing.T) {
	t.Run("WS-019/a missing file, a missing version and a missing migration are reported", func(t *testing.T) {
		directory := t.TempDir()
		if _, err := ReadFile(filepath.Join(directory, "missing.json"), true); err == nil {
			t.Error("ReadFile() of a missing file succeeded")
		}
		old := filepath.Join(directory, "old.json")
		writeTestFile(t, old, versionZero, 0o600)
		if _, err := ReadFile(old, true); !errors.Is(err, ErrUnsupportedVersion) {
			t.Errorf("ReadFile() without migration error = %v", err)
		}
		for _, text := range []string{"{", "{}", "[]", `{"schema_version": "1"}`} {
			if _, err := Migrate([]byte(text)); err == nil {
				t.Errorf("Migrate(%s) succeeded", text)
			}
		}
	})

	t.Run("WS-019/failing migrations are reported", func(t *testing.T) {
		cases := map[string]func(map[string]any) error{
			"an error":        func(map[string]any) error { return errors.New("broken") },
			"no plain data":   func(document map[string]any) error { document["name"] = func() {}; return nil },
			"no valid result": func(document map[string]any) error { delete(document, "title"); return nil },
		}
		for name, migration := range cases {
			migrations[0] = migration
			if _, err := Migrate([]byte(versionZero)); err == nil {
				t.Errorf("%s: Migrate() succeeded", name)
			}
			delete(migrations, 0)
		}
	})

	t.Run("WS-019/a backup that cannot be written stops the migration", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root may write into read-only directories")
		}
		withSyntheticMigration(t)
		directory := t.TempDir()
		path := filepath.Join(directory, "workspace.json")
		writeTestFile(t, path, versionZero, 0o600)
		os.Chmod(directory, 0o500)
		t.Cleanup(func() { os.Chmod(directory, 0o700) })
		if _, err := ReadFile(path, true); err == nil || !strings.HasPrefix(err.Error(), "keeping the original as ") {
			t.Errorf("ReadFile() error = %v", err)
		}
	})
}

func TestFileErrors(t *testing.T) {
	t.Run("WS-011/a file in a missing directory cannot be written or locked", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing", "workspace.json")
		if err := WriteFile(path, []byte("x"), 0o600); err == nil {
			t.Error("WriteFile() succeeded")
		}
		if _, err := AcquireLock(path); err == nil {
			t.Error("AcquireLock() succeeded")
		}
	})

	t.Run("WS-011/a directory cannot be replaced by a file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := WriteFile(path, []byte("x"), 0o600); err == nil {
			t.Error("WriteFile() succeeded")
		}
	})

	t.Run("WS-011/a temporary file whose mode cannot be set is removed", func(t *testing.T) {
		original := writeData
		t.Cleanup(func() { writeData = original })
		writeData = func(file *os.File, data []byte) error { return file.Close() }
		directory := t.TempDir()
		if err := WriteFile(filepath.Join(directory, "workspace.json"), []byte("x"), 0o600); err == nil {
			t.Error("WriteFile() succeeded")
		}
		if entries, _ := os.ReadDir(directory); len(entries) != 0 {
			t.Errorf("left behind: %v", entries)
		}
	})
}

func TestWatcherEdges(t *testing.T) {
	t.Run("WS-015/a file that cannot be read or vanished is no change", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "workspace.json")
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		watcher := &Watcher{path: path}
		if watcher.check() {
			t.Error("an unreadable file was reported as changed")
		}
		if stamp := stampOf(filepath.Join(path, "missing")); stamp != (fileStamp{}) {
			t.Errorf("stamp = %+v", stamp)
		}
	})
}
