package ui

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"nightwulf.org/alviss/importer"
	"nightwulf.org/alviss/model"
)

func TestImportPreview(t *testing.T) {
	t.Run("XCH-003/the preview lists the elements to import and those not converted", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.previewImport(&importJob{result: newImportResult(t, "Shop")})
		if len(screen.previews) != 1 {
			t.Fatalf("previews = %v", screen.previews)
		}
		want := importPreview{
			APIs: []importedAPI{{
				Name: "Shop",
				Items: []importedItem{
					{Kind: model.KindGroup, Name: "orders", Items: []importedItem{{Kind: model.KindRequest, Name: "list", Method: "GET"}}},
					{Kind: model.KindRequest, Name: "health", Method: "GET"},
				},
				Environments: []string{"Base environment", "staging"},
				Variables:    []string{"host"},
			}},
			Problems: []importedProblem{{Element: "script", Reason: "scripts are not supported"}},
		}
		if !reflect.DeepEqual(screen.previews[0], want) {
			t.Errorf("preview = %+v", screen.previews[0])
		}
	})

	t.Run("XCH-003/without workspace nothing is imported", func(t *testing.T) {
		presenter, screen := newTestPresenter(t)
		presenter.previewImport(&importJob{result: newImportResult(t, "Shop")})
		if len(screen.previews) != 0 || presenter.pendingImport != nil {
			t.Errorf("previews = %v", screen.previews)
		}
	})
}

func TestImportConflicts(t *testing.T) {
	t.Run("XCH-005/a name in use or empty is marked and must be changed before importing", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		addRequest(t, presenter, "request")
		existing := presenter.workspace.APIs[0].Name
		result := newImportResult(t, existing)
		result.APIs = append(result.APIs, newImportResult(t, "Other").APIs[0], newImportResult(t, "").APIs[0])
		presenter.previewImport(&importJob{result: result})
		conflicts := []bool{}
		for _, api := range screen.previews[0].APIs {
			conflicts = append(conflicts, api.Conflict)
		}
		if !reflect.DeepEqual(conflicts, []bool{true, false, true}) {
			t.Errorf("conflicts = %v", conflicts)
		}
		accept(presenter, existing, "Other", "Third")
		if len(screen.messages) != 1 || len(screen.previews) != 2 || len(presenter.workspace.APIs) != 1 {
			t.Errorf("messages = %v, previews = %d", screen.messages, len(screen.previews))
		}
		accept(presenter, "Other", "Other", "Third")
		if len(screen.previews) != 3 || !screen.previews[2].APIs[0].Conflict || !screen.previews[2].APIs[1].Conflict {
			t.Errorf("duplicate names: previews = %+v", screen.previews)
		}
	})

	t.Run("XCH-003/accepting adds the APIs, saves the workspace and selects the first", func(t *testing.T) {
		presenter, _, path := newOpenPresenter(t)
		result := newImportResult(t, "Shop")
		result.APIs = append(result.APIs, newImportResult(t, "Billing").APIs[0])
		presenter.previewImport(&importJob{result: result})
		accept(presenter, "Shop API", "Billing")
		flush(t, presenter)
		if len(presenter.workspace.APIs) != 2 || presenter.workspace.APIs[0].Name != "Shop API" || presenter.selected != presenter.workspace.APIs[0].ID {
			t.Fatalf("APIs = %v, selected %s", presenter.workspace.APIs, presenter.selected)
		}
		if content := readFile(t, path); !strings.Contains(content, `"name": "Shop API"`) || !strings.Contains(content, `"name": "health"`) {
			t.Errorf("workspace file:\n%s", content)
		}
		if presenter.workspace.Modified() || presenter.pendingImport != nil {
			t.Error("the imported elements are unsaved or still pending")
		}
	})

	t.Run("XCH-003/cancelling and invalid answers import nothing", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		accept(presenter, "Shop")
		presenter.previewImport(&importJob{result: newImportResult(t, "Shop")})
		accept(presenter, "Shop", "Second")
		presenter.Command(`{"command":"import_accept","state":"invalid"}`)
		presenter.Command(`{"command":"import_cancel"}`)
		accept(presenter, "Shop")
		if len(presenter.workspace.APIs) != 0 || presenter.pendingImport != nil {
			t.Errorf("APIs = %v", presenter.workspace.APIs)
		}
	})
}

// accept answers the preview with names.
func accept(presenter *Presenter, names ...string) {
	state, _ := json.Marshal(importAnswer{Names: names})
	presenter.Command(`{"command":"import_accept","state":` + string(state) + `}`)
}

// newImportResult returns the result of an import of one API named name with
// a group "orders" holding the request "list", the request "health", the
// environment "staging" and the variable "host", and one problem.
func newImportResult(t *testing.T, name string) *importer.Result {
	t.Helper()
	scratch, err := model.NewWorkspace("scratch")
	if err != nil {
		t.Fatal(err)
	}
	api, err := model.NewAPI(name)
	if err != nil {
		t.Fatal(err)
	}
	scratch.APIs = append(scratch.APIs, api)
	group, _ := scratch.AddGroup(api.ID, "orders")
	scratch.AddRequest(group.ID, "list")
	scratch.AddRequest(api.ID, "health")
	scratch.AddEnvironment(api.ID, "staging")
	scratch.AddVariable(api.ID, "host")
	scratch.Commit()
	return &importer.Result{APIs: []*model.API{api}, Problems: []importer.Problem{{Element: "script", Reason: "scripts are not supported"}}}
}

func TestImportFiles(t *testing.T) {
	fixture := "../importer/testdata/insomnia.json"
	start := func(t *testing.T, presenter *Presenter, screen *fakeScreen, format, path string) {
		t.Helper()
		before := len(screen.previews) + len(screen.messages)
		presenter.Command(`{"command":"import","target":"` + format + `","path":"` + path + `"}`)
		pump(t, screen, func() bool { return len(screen.previews)+len(screen.messages) > before })
	}

	t.Run("XCH-010/an Insomnia export is read in the background and previewed", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "insomnia", fixture)
		if len(screen.previews) != 1 || len(screen.previews[0].APIs) != 3 || len(screen.previews[0].Problems) == 0 {
			t.Errorf("previews = %+v", screen.previews)
		}
	})

	t.Run("XCH-011/a Bruno collection is read in the background and previewed", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "bruno", "../importer/testdata/bruno.zip")
		if len(screen.previews) != 1 || screen.previews[0].APIs[0].Name != "Tree Shop" {
			t.Errorf("previews = %+v", screen.previews)
		}
	})

	t.Run("XCH-012/a Bruno archive in the .bru format is refused with a message", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "bruno", "../importer/testdata/bruno-bru.zip")
		if len(screen.messages) != 1 || !strings.Contains(screen.messages[0], ".bru format") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("XCH-013/an OpenAPI document is read in the background and previewed", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "openapi", "../importer/testdata/openapi.yaml")
		if len(screen.previews) != 1 || screen.previews[0].APIs[0].Name != "Pet Shop" || len(screen.previews[0].APIs[0].Environments) != 3 {
			t.Errorf("previews = %+v", screen.previews)
		}
	})

	t.Run("XCH-020/a Swagger 2.0 document is refused with a message", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "openapi", "../importer/testdata/swagger-2.0.json")
		if len(screen.messages) != 1 || !strings.Contains(screen.messages[0], "Swagger 2.0") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("XCH-010/files that cannot be read or converted are reported", func(t *testing.T) {
		presenter, screen, path := newOpenPresenter(t)
		start(t, presenter, screen, "insomnia", path+".missing")
		start(t, presenter, screen, "insomnia", path)
		if len(screen.messages) != 2 || !strings.Contains(screen.messages[1], "not an Insomnia v4 JSON export") {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("XCH-003/unknown formats and missing paths start nothing", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"import","target":"postman","path":"x"}`)
		presenter.Command(`{"command":"import","target":"insomnia"}`)
		if len(screen.tasks) != 0 || presenter.pendingImport != nil {
			t.Error("an import was started")
		}
	})

	t.Run("XCH-009/marked variables are imported as secrets with their values in the secret store", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "insomnia", fixture)
		state, _ := json.Marshal(importAnswer{Names: []string{"Shop", "Billing", "Shop 2"}, Secrets: []importedSecret{{API: 0, Name: "token"}}})
		presenter.Command(`{"command":"import_accept","state":` + string(state) + `}`)
		pump(t, screen, func() bool { return len(presenter.workspace.APIs) == 3 })
		api := presenter.workspace.APIs[0]
		if len(api.Secrets) != 1 || api.Secrets[0].Name != "token" {
			t.Fatalf("secrets = %v", api.Secrets)
		}
		address, _, _ := presenter.secretAddress(api.Secrets[0].ID, api.BaseEnvironment.ID)
		waitFor(t, func() bool {
			value, found, _ := presenter.store.Get(context.Background(), address)
			return found && value == "fake-token"
		})
	})

	t.Run("XCH-009/without secret store no variable becomes a secret", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "insomnia", fixture)
		presenter.store = nil
		state, _ := json.Marshal(importAnswer{Names: []string{"Shop", "Billing", "Shop 2"}, Secrets: []importedSecret{{API: 0, Name: "token"}}})
		presenter.Command(`{"command":"import_accept","state":` + string(state) + `}`)
		if len(screen.messages) != 1 || !strings.Contains(screen.messages[0], "No secret store") || len(presenter.workspace.APIs) != 0 {
			t.Errorf("messages = %v", screen.messages)
		}
	})

	t.Run("XCH-009/a conversion for an import no longer pending is dropped", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "insomnia", fixture)
		state, _ := json.Marshal(importAnswer{Names: []string{"Shop", "Billing", "Shop 2"}, Secrets: []importedSecret{{API: 0, Name: "token"}}})
		presenter.Command(`{"command":"import_accept","state":` + string(state) + `}`)
		presenter.Command(`{"command":"import_cancel"}`)
		(<-screen.tasks)()
		if len(presenter.workspace.APIs) != 0 {
			t.Errorf("APIs = %v", presenter.workspace.APIs)
		}
	})

	t.Run("XCH-009/secret values that cannot be stored are reported", func(t *testing.T) {
		presenter, screen, _ := newOpenPresenter(t)
		start(t, presenter, screen, "insomnia", fixture)
		presenter.store = &failingStore{err: errors.New("locked")}
		state, _ := json.Marshal(importAnswer{Names: []string{"Shop", "Billing", "Shop 2"}, Secrets: []importedSecret{{API: 0, Name: "token"}}})
		presenter.Command(`{"command":"import_accept","state":` + string(state) + `}`)
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if !strings.HasPrefix(screen.messages[0], "The secret value cannot be stored: ") {
			t.Errorf("messages = %v", screen.messages)
		}
	})
}
