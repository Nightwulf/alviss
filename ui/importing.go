package ui

import (
	"context"
	"encoding/json"
	"os"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/importer"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/secret"
)

// importers convert the content of a file of a foreign format.
var importers = map[string]func(data []byte, secrets importer.Secrets) (*importer.Result, error){
	"insomnia": importer.Insomnia,
	"bruno":    importer.Bruno,
	"openapi":  importer.OpenAPI,
}

// importJob is an import shown in the preview: the content of the file, its
// converter and the result of the conversion.
type importJob struct {
	data    []byte
	convert func(data []byte, secrets importer.Secrets) (*importer.Result, error)
	result  *importer.Result
}

// importPreview describes the elements an import adds to the workspace and
// the elements it could not convert, see bridge_show_import_preview in
// bridge.h (XCH-003, XCH-008).
type importPreview struct {
	APIs     []importedAPI     `json:"apis"`
	Problems []importedProblem `json:"problems"`
}

// importedAPI is an API to import. Conflict reports a name that is empty or
// already in use (XCH-005).
type importedAPI struct {
	Name         string         `json:"name"`
	Conflict     bool           `json:"conflict,omitempty"`
	Items        []importedItem `json:"items"`
	Environments []string       `json:"environments"`
	Variables    []string       `json:"variables"`
}

// importedItem is a group or request to import.
type importedItem struct {
	Kind   string         `json:"kind"`
	Name   string         `json:"name"`
	Method string         `json:"method,omitempty"`
	Items  []importedItem `json:"items,omitempty"`
}

type importedProblem struct {
	Element string `json:"element"`
	Reason  string `json:"reason"`
}

// importAnswer is the answer to the preview: the names of the imported APIs,
// possibly changed by the user, and the variables to turn into secrets.
type importAnswer struct {
	Names   []string         `json:"names"`
	Secrets []importedSecret `json:"secrets"`
}

// importedSecret names a variable of the API at position API of the preview
// that becomes a secret (XCH-009).
type importedSecret struct {
	API  int    `json:"api"`
	Name string `json:"name"`
}

// startImport reads and converts the file at path of the format in a
// goroutine and shows the preview.
func (presenter *Presenter) startImport(format, path string) {
	convert := importers[format]
	if convert == nil || path == "" || !presenter.writable() {
		return
	}
	go func() {
		data, err := os.ReadFile(path)
		var result *importer.Result
		if err == nil {
			result, err = convert(data, nil)
		}
		presenter.screen.Dispatch(func() {
			if err != nil {
				presenter.screen.ShowMessage(i18n.Tr("The file %1 cannot be imported: %2", path, err))
				return
			}
			presenter.previewImport(&importJob{data: data, convert: convert, result: result})
		})
	}()
}

// previewImport shows the result of an import for confirmation (XCH-003).
func (presenter *Presenter) previewImport(job *importJob) {
	if !presenter.writable() {
		return
	}
	presenter.pendingImport = job
	presenter.screen.ShowImportPreview(encodeJSON(presenter.importPreview()))
}

// importPreview describes the pending import.
func (presenter *Presenter) importPreview() importPreview {
	preview := importPreview{APIs: []importedAPI{}, Problems: []importedProblem{}}
	conflicts := presenter.importConflicts()
	for idx, api := range presenter.pendingImport.result.APIs {
		entry := importedAPI{Name: api.Name, Conflict: conflicts[idx], Items: importedItems(api.Items), Environments: []string{}, Variables: []string{}}
		for _, environment := range api.AllEnvironments() {
			entry.Environments = append(entry.Environments, selectorLabel(api, environment))
		}
		for _, variable := range api.Variables {
			entry.Variables = append(entry.Variables, variable.Name)
		}
		preview.APIs = append(preview.APIs, entry)
	}
	for _, problem := range presenter.pendingImport.result.Problems {
		preview.Problems = append(preview.Problems, importedProblem{Element: problem.Element, Reason: problem.Reason})
	}
	return preview
}

// importConflicts reports for every pending API whether its name is empty,
// used by an API of the workspace or used by another pending API (XCH-005).
func (presenter *Presenter) importConflicts() []bool {
	taken := map[string]int{}
	for _, api := range presenter.workspace.APIs {
		taken[api.Name] += 2
	}
	for _, api := range presenter.pendingImport.result.APIs {
		taken[api.Name]++
	}
	conflicts := make([]bool, len(presenter.pendingImport.result.APIs))
	for idx, api := range presenter.pendingImport.result.APIs {
		conflicts[idx] = api.Name == "" || taken[api.Name] > 1
	}
	return conflicts
}

// acceptImport adds the pending APIs with the names of the answer to the
// workspace. While a name conflicts, the preview is shown again (XCH-005).
// Variables marked as secrets are converted again in a goroutine, because
// the file is converted once more (XCH-009).
func (presenter *Presenter) acceptImport(encoded json.RawMessage) {
	var answer importAnswer
	job := presenter.pendingImport
	if job == nil || json.Unmarshal(encoded, &answer) != nil || len(answer.Names) != len(job.result.APIs) {
		return
	}
	if len(answer.Secrets) == 0 {
		presenter.finishImport(job, job.result, answer.Names)
		return
	}
	if presenter.store == nil {
		presenter.screen.ShowMessage(i18n.Tr(textNoSecretStore))
		return
	}
	marked := map[importedSecret]bool{}
	for _, entry := range answer.Secrets {
		marked[entry] = true
	}
	go func() {
		result, err := job.convert(job.data, func(api int, name string) bool { return marked[importedSecret{API: api, Name: name}] })
		presenter.screen.Dispatch(func() {
			if presenter.pendingImport != job {
				return
			}
			if err != nil {
				// not testable: the same data was converted without error
				// before.
				presenter.screen.ShowMessage(i18n.Tr("The file cannot be imported: %1", err))
				return
			}
			presenter.finishImport(job, result, answer.Names)
		})
	}()
}

// finishImport adds the APIs of result with names to the workspace and
// stores the secret values, unless a name conflicts.
func (presenter *Presenter) finishImport(job *importJob, result *importer.Result, names []string) {
	job.result = result
	for idx, api := range result.APIs {
		api.Name = names[idx]
	}
	for _, conflict := range presenter.importConflicts() {
		if conflict {
			presenter.screen.ShowMessage(i18n.Tr("Rename the imported APIs whose names are empty or already in use."))
			presenter.screen.ShowImportPreview(encodeJSON(presenter.importPreview()))
			return
		}
	}
	presenter.pendingImport = nil
	presenter.structural(func() (model.ULID, error) {
		for _, api := range result.APIs {
			if err := presenter.workspace.InsertAPI(api); err != nil {
				// not testable: the names were checked just before.
				return "", err
			}
		}
		return result.APIs[0].ID, nil
	})
	presenter.storeImportedSecrets(result.SecretValues)
}

// storeImportedSecrets stores the values of imported secrets in a goroutine.
func (presenter *Presenter) storeImportedSecrets(values []importer.SecretValue) {
	store := presenter.store
	if store == nil || len(values) == 0 {
		return
	}
	type entry struct {
		address secret.Address
		label   secret.Label
		value   string
	}
	var entries []entry
	for _, value := range values {
		address, label, ok := presenter.secretAddress(value.Secret, value.Environment)
		if ok {
			entries = append(entries, entry{address: address, label: label, value: value.Value})
		}
	}
	go func() {
		var failed error
		for _, item := range entries {
			if err := store.Set(context.Background(), item.address, item.label, item.value); err != nil {
				failed = err
			}
		}
		if failed != nil {
			presenter.screen.Dispatch(func() {
				presenter.screen.ShowMessage(i18n.Tr("The secret value cannot be stored: %1", failed))
			})
		}
	}()
}

// cancelImport discards the pending import.
func (presenter *Presenter) cancelImport() {
	presenter.pendingImport = nil
}

func importedItems(items []model.Item) []importedItem {
	result := []importedItem{}
	for _, item := range items {
		switch typed := item.(type) {
		case *model.Group:
			result = append(result, importedItem{Kind: model.KindGroup, Name: typed.Name, Items: importedItems(typed.Items)})
		case *model.Request:
			result = append(result, importedItem{Kind: model.KindRequest, Name: typed.Name, Method: typed.Values.Saved().Method})
		}
	}
	return result
}
