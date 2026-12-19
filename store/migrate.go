package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"

	"nightwulf.org/alviss/model"
)

// migrations maps a schema version to its conversion into the next.
var migrations = map[int]func(document map[string]any) error{
	// Version 1 groups are dissolved when the document is read (ORG-016).
	1: func(map[string]any) error { return nil },
}

// Loaded is a workspace read from its file.
type Loaded struct {
	Workspace *model.Workspace
	// Content is the content of the file after reading.
	Content []byte
	// Migrated reports a migration from MigratedFrom; Backup is the kept original
	// or empty.
	Migrated     bool
	MigratedFrom int
	Backup       string
}

// ReadFile reads the workspace file at path, migrating an older schema version
// and, if writable, writing it with a backup (WS-019, WS-020).
func ReadFile(path string, writable bool) (Loaded, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Loaded{}, err
	}
	version, versionErr := schemaVersion(data)
	if versionErr != nil || version >= model.SchemaVersion {
		workspace, err := Decode(data)
		return Loaded{Workspace: workspace, Content: data}, err
	}
	migrated, err := Migrate(data)
	if err != nil {
		return Loaded{}, err
	}
	workspace, err := Decode(migrated)
	if err != nil {
		// not testable: Migrate returns a document it has decoded and
		// encoded itself, which always decodes.
		return Loaded{}, err
	}
	loaded := Loaded{Workspace: workspace, Content: migrated, Migrated: true, MigratedFrom: version}
	if !writable {
		return loaded, nil
	}
	info, err := os.Stat(path)
	if err != nil {
		// not testable: the file was read just before; it vanishes only if
		// another process removes it in between.
		return Loaded{}, err
	}
	backup := backupPath(path, version)
	if err := WriteFile(backup, data, info.Mode().Perm()); err != nil {
		return Loaded{}, fmt.Errorf("keeping the original as %s: %w", backup, err)
	}
	if err := WriteFile(path, migrated, info.Mode().Perm()); err != nil {
		// not testable: the backup was just written to the same directory,
		// so writing there fails only through outside interference.
		return Loaded{}, err
	}
	loaded.Backup = backup
	return loaded, nil
}

// Migrate converts a document of an older schema version to the current one.
func Migrate(data []byte) ([]byte, error) {
	version, err := schemaVersion(data)
	if err != nil {
		return nil, err
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var document map[string]any
	if err := decoder.Decode(&document); err != nil {
		// not testable: schemaVersion has parsed data as valid JSON already.
		return nil, err
	}
	original := version
	for ; version < model.SchemaVersion; version++ {
		migrate, ok := migrations[version]
		if !ok {
			return nil, &FormatError{Line: 1, Column: 1, Path: "$.schema_version", kind: ErrUnsupportedVersion,
				Cause: fmt.Sprintf("schema version %d cannot be migrated to version %d", version, model.SchemaVersion)}
		}
		if err := migrate(document); err != nil {
			return nil, fmt.Errorf("migrating schema version %d: %w", version, err)
		}
		document["schema_version"] = version + 1
	}
	migrated, err := json.Marshal(document)
	if err != nil {
		return nil, err
	}
	workspace, err := decodeDocument(migrated, original <= 1)
	if err != nil {
		return nil, err
	}
	return Encode(workspace), nil
}

// schemaVersion returns the schema version declared by a workspace document.
func schemaVersion(data []byte) (int, error) {
	root, err := parseDocument(data)
	if err != nil {
		return 0, err
	}
	if root.kind == kindObject {
		for _, entry := range root.members {
			if entry.key == "schema_version" && entry.value.kind == kindNumber {
				if version, err := strconv.Atoi(entry.value.text); err == nil {
					return version, nil
				}
			}
		}
	}
	return 0, errors.New("the schema version is missing")
}

// backupPath returns an unused backup path <file>.v<version>.bak.
func backupPath(path string, version int) string {
	candidate := fmt.Sprintf("%s.v%d.bak", path, version)
	for number := 2; ; number++ {
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
		candidate = fmt.Sprintf("%s.v%d.%d.bak", path, version, number)
	}
}
