package ui

import (
	"encoding/json"
	"errors"
	"net/http/cookiejar"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
	"nightwulf.org/alviss/resolve"
	"nightwulf.org/alviss/secret"
	"nightwulf.org/alviss/store"
)

const (
	// watchInterval is how often the workspace file is checked for external
	// modifications (WS-015).
	watchInterval = 2 * time.Second
	newFileMode   = 0o644
)

// command is a command of the user as sent by the bridge, see
// bridge_show_main_window in bridge.h.
type command struct {
	Command     string          `json:"command"`
	ID          string          `json:"id"`
	Parent      string          `json:"parent"`
	Name        string          `json:"name"`
	Path        string          `json:"path"`
	Position    int             `json:"position"`
	IDs         []string        `json:"ids"`
	Environment string          `json:"environment"`
	Target      string          `json:"target"`
	Value       string          `json:"value"`
	Line        int             `json:"line"`
	Action      string          `json:"action"`
	Column      int             `json:"column"`
	Key         int64           `json:"key"`
	State       json.RawMessage `json:"state"`
}

// saver performs file operations one after the other in its own goroutine,
// so that saves reach the disk in the order they were made.
type saver struct {
	jobs chan func()
	done chan struct{}
}

func newSaver() *saver {
	saves := &saver{jobs: make(chan func(), 1024), done: make(chan struct{})}
	go func() {
		defer close(saves.done)
		for job := range saves.jobs {
			job()
		}
	}()
	return saves
}

// Command performs a command of the user, given as JSON.
func (presenter *Presenter) Command(text string) {
	var received command
	if err := json.Unmarshal([]byte(text), &received); err != nil {
		presenter.screen.ShowMessage(err.Error())
		return
	}
	id := model.ULID(received.ID)
	switch received.Command {
	case "new_workspace":
		presenter.newWorkspace(received.Path)
	case "open_workspace":
		presenter.openWorkspace(received.Path)
	case "close_workspace":
		presenter.closeWorkspace()
	case "save":
		presenter.save()
	case "new_api", "new_chain", "new_request":
		presenter.create(received.Command, id, received.Name)
	case "rename":
		// A request below a chain is changed only in its API (CHN-015).
		if _, _, reference := splitReference(received.ID); !reference {
			presenter.structural(func() (model.ULID, error) { return id, presenter.workspace.Rename(id, received.Name) })
		}
	case "duplicate":
		if _, _, reference := splitReference(received.ID); !reference {
			presenter.structural(func() (model.ULID, error) { return presenter.workspace.Duplicate(id, copyName) })
		}
	case "delete":
		if chain, request, reference := splitReference(received.ID); reference {
			presenter.structural(func() (model.ULID, error) { return chain, presenter.workspace.RemoveFromChain(chain, request) })
			return
		}
		presenter.delete(id)
	case "move":
		presenter.moveElement(received.ID, model.ULID(received.Parent), received.Position)
	case "select":
		presenter.selected, presenter.selectedChain = id, ""
		if chain, request, reference := splitReference(received.ID); reference {
			presenter.selected, presenter.selectedChain = request, chain
		}
		presenter.showSelected()
	case "new_variable":
		presenter.createVariable(id, received.Name)
	case "new_secret":
		presenter.structural(func() (model.ULID, error) {
			_, err := presenter.workspace.AddSecret(id, received.Name)
			return "", err
		})
	case "delete_secret":
		presenter.deleteSecret(id)
	case "set_secret":
		presenter.setSecret(id, model.ULID(received.Environment), received.Value, false)
	case "clear_secret":
		presenter.setSecret(id, model.ULID(received.Environment), "", true)
	case "reveal_secret":
		presenter.revealSecret(id, model.ULID(received.Environment))
	case "rename_variable", "rename_secret":
		presenter.structural(func() (model.ULID, error) { return "", presenter.workspace.RenameDeclaration(id, received.Name) })
	case "delete_variable":
		presenter.deleteVariable(id)
	case "new_environment":
		presenter.structural(func() (model.ULID, error) {
			_, err := presenter.workspace.AddEnvironment(id, received.Name)
			return "", err
		})
	case "rename_environment":
		presenter.structural(func() (model.ULID, error) { return "", presenter.workspace.RenameEnvironment(id, received.Name) })
	case "delete_environment":
		presenter.deleteEnvironment(id)
	case "activate_environment":
		presenter.activateEnvironment(id, model.ULID(received.Environment))
	case "edit_environment":
		presenter.editEnvironment(id, received.State)
	case "leave_base_url":
		presenter.leaveBaseURL(id)
	case "edit_api":
		presenter.editAPI(id, received.State)
	case "set_action":
		presenter.setAction(id, model.ULID(received.Action), received.State)
	case "delete_action":
		presenter.deleteAction(id, model.ULID(received.Action))
	case "clear_cookies":
		presenter.clearCookies(id)
	case "run_chain":
		presenter.runChain(id)
	case "restart_chain":
		presenter.restartChain(id)
	case "select_run_entry":
		presenter.selectRunEntry(received.Position)
	case "action_source":
		presenter.useAsActionSource(received.Line, received.Column)
	case "action_target":
		presenter.useAsActionTarget(received.Value, received.Position)
	case "save_body":
		presenter.saveBody(received.Path)
	case "response_discarded":
		presenter.responseDiscarded(received.Key)
	case "response_path":
		presenter.responsePath(received.Line, received.Column)
	case "discard_token":
		presenter.discardToken(id)
	case "show_preferences":
		presenter.screen.ShowPreferences(encodeJSON(presenter.settings))
	case "import":
		presenter.startImport(received.Target, received.Path)
	case "import_accept":
		presenter.acceptImport(received.State)
	case "import_workspace":
		presenter.importIntoNewWorkspace(received.Path)
	case "import_cancel":
		presenter.cancelImport()
	case "search":
		presenter.search(received.State)
	case "preferences":
		presenter.applySettings(received.State)
	case "choose_file":
		presenter.chooseFile(received.Target, received.Position, received.Path)
	case "expansion":
		presenter.expanded = received.IDs
		if presenter.path != "" {
			presenter.state.ExpandedNodes[presenter.path] = received.IDs
		}
	}
}

// EditorChanged stores the editor state, given as JSON, as working values of
// the selected request. The request is marked as modified without being
// saved (WS-005).
func (presenter *Presenter) EditorChanged(editorJSON string) {
	// A request below a chain is read-only (CHN-015).
	if presenter.workspace == nil || presenter.selectedChain != "" {
		return
	}
	request := presenter.workspace.Request(presenter.selected)
	if request == nil {
		return
	}
	var state editorState
	if err := json.Unmarshal([]byte(editorJSON), &state); err != nil {
		return
	}
	wasModified := request.Modified()
	values := request.Values.Working()
	refs := presenter.selectionReferences()
	applyEditor(&values, state, refs)
	request.Values.SetWorking(values)
	presenter.screen.SetComposedURL(resolve.ComposedURL(request, refs, presenter.path))
	if request.Modified() != wasModified {
		presenter.showTitle()
		presenter.showWorkspace()
	}
}

// chooseFile sets the file chosen by the user for the body or a part of the
// selected request. The path is stored relative to the directory of the
// workspace file (HTTP-005).
func (presenter *Presenter) chooseFile(target string, position int, path string) {
	if presenter.workspace == nil || path == "" {
		return
	}
	request := presenter.workspace.Request(presenter.selected)
	if request == nil {
		return
	}
	values := request.Values.Working()
	relative := resolve.RelativePath(presenter.path, path)
	switch {
	case target == "binary" && values.Body.Type == model.BodyBinary:
		values.Body.Path = relative
	case target == "part" && values.Body.Type == model.BodyMultipart && position >= 0 && position < len(values.Body.Parts):
		values.Body.Parts[position].Kind = model.PartFile
		values.Body.Parts[position].Value = ""
		values.Body.Parts[position].Path = relative
	default:
		return
	}
	request.Values.SetWorking(values)
	presenter.showSelected()
	presenter.showWorkspace()
}

func (presenter *Presenter) newWorkspace(path string) {
	presenter.closeWorkspace()
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	workspace, err := model.NewWorkspace(name)
	if err != nil {
		// not testable: model.NewWorkspace fails only if no ULID can be
		// generated, which cannot be caused from this package.
		presenter.screen.ShowMessage(err.Error())
		return
	}
	presenter.attach(workspace, path, false)
	data := store.Encode(workspace)
	generation := presenter.generation
	presenter.saves.run(func() {
		err := store.WriteFile(path, data, newFileMode)
		var lock *store.Lock
		if err == nil {
			lock, err = store.AcquireLock(path)
		}
		presenter.screen.Dispatch(func() {
			if generation != presenter.generation {
				releaseLater(presenter.saves, lock, nil)
				return
			}
			if err != nil {
				presenter.screen.ShowMessage(i18n.Tr("The workspace %1 cannot be created: %2", path, err))
				presenter.closeWorkspace()
				return
			}
			presenter.lock = lock
			presenter.watch(data)
		})
	})
}

func (presenter *Presenter) openWorkspace(path string) {
	presenter.closeWorkspace()
	presenter.generation++
	generation := presenter.generation
	go func() {
		// The lock comes first, so that only the instance holding it migrates
		// and writes the file (WS-019).
		lock, lockErr := store.AcquireLock(path)
		loaded, err := store.ReadFile(path, lockErr == nil)
		if err != nil && lock != nil {
			lock.Release()
			lock = nil
		}
		presenter.screen.Dispatch(func() {
			if generation != presenter.generation {
				releaseLater(presenter.saves, lock, nil)
				return
			}
			if err != nil {
				presenter.screen.ShowMessage(i18n.Tr("The workspace %1 cannot be opened: %2", path, err))
				return
			}
			readOnly := lockErr != nil
			presenter.expanded = presenter.state.ExpandedNodes[path]
			presenter.attach(loaded.Workspace, path, readOnly)
			presenter.lock = lock
			presenter.watch(loaded.Content)
			switch {
			case errors.Is(lockErr, store.ErrLocked):
				presenter.screen.ShowMessage(i18n.Tr("The workspace is open in another instance. It is opened read-only."))
			case lockErr != nil:
				presenter.screen.ShowMessage(i18n.Tr("The workspace cannot be locked and is opened read-only: %1", lockErr))
			}
			// not testable: schema version 1 is the first, so no migration
			// exists yet that could convert a workspace.
			switch {
			case loaded.Migrated && loaded.Backup != "":
				presenter.screen.ShowMessage(i18n.Tr("The workspace was converted from schema version %1 to version %2. The original file is kept as %3.",
					loaded.MigratedFrom, model.SchemaVersion, loaded.Backup))
			case loaded.Migrated:
				presenter.screen.ShowMessage(i18n.Tr("The workspace uses the older schema version %1 and is converted in memory only, because it is open read-only.",
					loaded.MigratedFrom))
			}
		})
	}()
}

// attach makes workspace the open workspace and records it for the next
// start (WS-022).
func (presenter *Presenter) attach(workspace *model.Workspace, path string, readOnly bool) {
	presenter.workspace = workspace
	presenter.path = path
	presenter.state.LastWorkspace = path
	presenter.openStore()
	presenter.readOnly = readOnly
	presenter.selected = ""
	presenter.runs = map[model.ULID]*chainRun{}
	presenter.jars = map[jarKey]*cookiejar.Jar{}
	presenter.picked = nil
	presenter.forgetDisplays()
	presenter.showSelected()
	presenter.showWorkspace()
}

func (presenter *Presenter) watch(content []byte) {
	generation := presenter.generation
	presenter.watcher = store.NewWatcher(presenter.path, content, watchInterval, func() {
		presenter.screen.Dispatch(func() { presenter.externalChange(generation) })
	})
}

// closeWorkspace closes the open workspace. Unsaved values are discarded; the
// bridge has asked the user before (WS-010).
func (presenter *Presenter) closeWorkspace() {
	presenter.releaseWorkspace()
	presenter.generation++
	presenter.workspace = nil
	presenter.path = ""
	presenter.state.LastWorkspace = ""
	presenter.releaseStore()
	presenter.readOnly = false
	presenter.selected = ""
	presenter.expanded = nil
	presenter.forgetDisplays()
	presenter.showSelected()
	presenter.showWorkspace()
}

// forgetDisplays forgets how the user left the responses of the workspace
// closed (RSP-033).
func (presenter *Presenter) forgetDisplays() {
	presenter.display = nil
	presenter.displays = map[model.ULID]*responseDisplay{}
	// The bridge discards the documents of all responses (RSP-037).
	presenter.kept = map[int64]*responseDisplay{}
	presenter.screen.ForgetResponses(nil, true)
}

// releaseWorkspace stops watching and releases the lock after all pending
// saves.
func (presenter *Presenter) releaseWorkspace() {
	releaseLater(presenter.saves, presenter.lock, presenter.watcher)
	presenter.lock = nil
	presenter.watcher = nil
}

// save saves all modified elements (WS-007). Elements whose templates
// cannot be stored, because they contain syntax errors or undefined
// references, stay modified and are named to the user.
func (presenter *Presenter) save() {
	if !presenter.writable() {
		return
	}
	skipped := commitValid(presenter.workspace)
	presenter.write()
	presenter.showSelected()
	presenter.showWorkspace()
	if len(skipped) > 0 {
		presenter.screen.ShowMessage(i18n.Tr("These elements contain templates with syntax errors or undefined references and were not saved: %1",
			strings.Join(skipped, ", ")))
	}
}

// write writes the saved values of the workspace to its file. Unsaved values
// are never written (WS-008).
func (presenter *Presenter) write() {
	data := store.Encode(presenter.workspace)
	path := presenter.path
	watcher := presenter.watcher
	presenter.saves.run(func() {
		if watcher != nil {
			watcher.Expect(data)
		}
		if err := store.WriteFile(path, data, newFileMode); err != nil {
			presenter.screen.Dispatch(func() {
				presenter.screen.ShowMessage(i18n.Tr("The workspace cannot be saved: %1", err))
			})
		}
	})
}

// structural performs a structural change and saves the workspace (WS-004).
// change returns the element to select afterwards.
func (presenter *Presenter) structural(change func() (model.ULID, error)) {
	if !presenter.writable() {
		return
	}
	selected, err := change()
	if err != nil {
		presenter.screen.ShowMessage(describeError(err))
		presenter.showWorkspace()
		return
	}
	presenter.write()
	if selected != "" {
		presenter.selected, presenter.selectedChain = selected, ""
	}
	if presenter.workspace.Kind(presenter.selected) == "" {
		presenter.selected = ""
	}
	if chain, _ := presenter.workspace.Chain(presenter.selectedChain); chain == nil || !slices.Contains(chain.Requests, presenter.selected) {
		presenter.selectedChain = ""
	}
	presenter.showSelected()
	presenter.showWorkspace()
}

func (presenter *Presenter) create(kind string, selection model.ULID, name string) {
	if !presenter.writable() {
		return
	}
	presenter.structural(func() (model.ULID, error) {
		if kind == "new_api" {
			api, err := presenter.workspace.AddAPI(name)
			if err != nil {
				return "", err
			}
			return api.ID, nil
		}
		parent, ok := presenter.containerFor(selection)
		if !ok {
			return "", errors.New(i18n.Tr("Create an API first."))
		}
		if kind == "new_chain" {
			chain, err := presenter.workspace.AddChain(parent, name)
			if err != nil {
				return "", err
			}
			return chain.ID, nil
		}
		request, err := presenter.workspace.AddRequest(parent, name)
		if err != nil {
			return "", err
		}
		return request.ID, nil
	})
}

// containerFor returns the API in which new requests and chains are created
// for the selected element, given as identifier of the workspace tree: the
// API itself or the API of a request or chain, also below a chain
// (ORG-018). Without selection, the last API is used.
func (presenter *Presenter) containerFor(selection model.ULID) (model.ULID, bool) {
	if chain, _, reference := splitReference(string(selection)); reference {
		selection = chain
	}
	if presenter.workspace.API(selection) != nil {
		return selection, true
	}
	if _, api := presenter.workspace.Item(selection); api != nil {
		return api.ID, true
	}
	if count := len(presenter.workspace.APIs); count > 0 {
		return presenter.workspace.APIs[count-1].ID, true
	}
	return "", false
}

// delete deletes an element after confirmation. The confirmation lists the
// elements referencing it (ORG-011).
func (presenter *Presenter) delete(id model.ULID) {
	if !presenter.writable() {
		return
	}
	name := presenter.workspace.ElementName(id)
	var names []string
	for _, referencing := range presenter.workspace.Referencing(id) {
		names = append(names, presenter.workspace.ElementName(referencing))
	}
	question := i18n.Tr("Delete %1?", name)
	if len(names) > 0 {
		question = i18n.Tr("%1 is referenced by: %2. Delete it anyway?", name, strings.Join(names, ", "))
	}
	var addresses []secret.Address
	if api := presenter.workspace.API(id); api != nil {
		addresses = presenter.apiAddresses(api)
	}
	requests := presenter.requestsIn(id)
	workspace := presenter.workspace
	presenter.screen.Confirm(question, func(accepted bool) {
		if !accepted || workspace != presenter.workspace {
			return
		}
		presenter.structural(func() (model.ULID, error) { return "", presenter.workspace.Delete(id) })
		if presenter.workspace.Kind(id) == "" {
			presenter.deleteSecretValues(addresses)
			presenter.deleteRetained(requests)
		}
	})
}

// move moves an element. Moving into another API reports the inherited
// settings that change (ORG-008).
// moveElement moves the element id, or the request below a chain given as
// reference identifier, to position within parent. A request moved onto a
// chain is added to it and stays in its API (CHN-014).
func (presenter *Presenter) moveElement(id string, parent model.ULID, position int) {
	chain, request, reference := splitReference(id)
	switch {
	case reference:
		presenter.structural(func() (model.ULID, error) {
			if parent != chain {
				return "", model.ErrInvalidMove
			}
			return "", presenter.workspace.MoveInChain(chain, request, position)
		})
	case presenter.workspace != nil && presenter.workspace.Kind(parent) == model.KindChain:
		presenter.structural(func() (model.ULID, error) {
			return "", presenter.workspace.AddToChain(parent, model.ULID(id), position)
		})
	default:
		presenter.move(model.ULID(id), parent, position)
	}
}

func (presenter *Presenter) move(id, parent model.ULID, position int) {
	if !presenter.writable() {
		return
	}
	if parent == "" {
		parent = presenter.workspace.ID
	}
	_, apiBefore := presenter.workspace.Item(id)
	before, isItem := presenter.workspace.Inherited(id)
	presenter.structural(func() (model.ULID, error) { return id, presenter.workspace.Move(id, parent, position) })
	if !isItem {
		return
	}
	_, apiAfter := presenter.workspace.Item(id)
	after, _ := presenter.workspace.Inherited(id)
	if apiAfter == nil || apiAfter == apiBefore {
		return
	}
	if changes := inheritanceChanges(before, after); len(changes) > 0 {
		presenter.screen.ShowMessage(i18n.Tr("%1 now inherits different %2 from the API %3.",
			presenter.workspace.ElementName(id), strings.Join(changes, ", "), apiAfter.Name))
	}
}

// externalChange handles a modification of the workspace file by another
// process: without unsaved changes the workspace is reloaded (WS-016),
// otherwise the user decides (WS-017).
func (presenter *Presenter) externalChange(generation int) {
	if generation != presenter.generation || presenter.workspace == nil {
		return
	}
	if !presenter.workspace.Modified() {
		presenter.reload()
		return
	}
	presenter.screen.Confirm(i18n.Tr("The workspace file was changed by another program. Reload it and discard your unsaved changes?"),
		func(accepted bool) {
			if accepted && generation == presenter.generation {
				presenter.reload()
			}
		})
}

func (presenter *Presenter) reload() {
	generation := presenter.generation
	path := presenter.path
	go func() {
		// A changed file of an older version is converted in memory only, so
		// that reloading never writes.
		loaded, err := store.ReadFile(path, false)
		workspace := loaded.Workspace
		presenter.screen.Dispatch(func() {
			if generation != presenter.generation {
				return
			}
			if err != nil {
				presenter.screen.ShowMessage(i18n.Tr("The changed workspace file cannot be read: %1", err))
				return
			}
			presenter.workspace = workspace
			if presenter.workspace.Kind(presenter.selected) == "" {
				presenter.selected = ""
			}
			presenter.showSelected()
			presenter.showWorkspace()
		})
	}()
}

// writable reports whether the workspace may be changed and informs the user
// if not.
func (presenter *Presenter) writable() bool {
	if presenter.workspace == nil {
		return false
	}
	if presenter.readOnly {
		presenter.screen.ShowMessage(i18n.Tr("The workspace is open read-only."))
		return false
	}
	return true
}

// showSelected loads the selected element into its editor, or clears the
// editor, and shows the environments of its API.
func (presenter *Presenter) showSelected() {
	defer presenter.showEnvironments()
	// The run list is shown only while a chain with a run is selected.
	if presenter.runShown && presenter.runs[presenter.selected] == nil {
		presenter.runShown = false
		presenter.screen.SetChainRun("{}")
	}
	if presenter.workspace != nil {
		refs := presenter.selectionReferences()
		switch item, _ := presenter.workspace.Item(presenter.selected); typed := item.(type) {
		case *model.Request:
			view := editorView(presenter.workspace, typed, refs)
			if chain, _ := presenter.workspace.Chain(presenter.selectedChain); chain != nil {
				view.Chain = chain.Name
			}
			address, complete := resolve.ComposedURL(typed, refs, presenter.path)
			view.ComposedURL, view.ComposedIncomplete = address, !complete
			presenter.screen.ShowRequest(encodeJSON(view))
			presenter.showRetained()
			return
		case *model.Chain:
			presenter.screen.ShowChain(encodeJSON(chainView(presenter.workspace, typed)))
			if run := presenter.runs[typed.ID]; run != nil {
				presenter.showRun(run)
			}
			return
		}
		if api := presenter.workspace.API(presenter.selected); api != nil {
			view := apiView(api, refs)
			view.SecretsAvailable = presenter.store != nil
			presenter.screen.ShowAPI(encodeJSON(view))
			presenter.showSecretStates(api)
			return
		}
	}
	presenter.screen.ShowRequest(encodeJSON(requestEditorView{}))
}

// showTitle shows the name of the edited element and whether it is
// modified (WS-006).
func (presenter *Presenter) showTitle() {
	if api := presenter.workspace.API(presenter.selected); api != nil {
		presenter.screen.SetEditorTitle(api.Name, apiModified(api))
	} else if item, _ := presenter.workspace.Item(presenter.selected); item != nil {
		presenter.screen.SetEditorTitle(item.ItemName(), item.Modified())
	}
}

// showWorkspace sends the workspace tree to the bridge, expanding the
// ancestors of the selection.
func (presenter *Presenter) showWorkspace() {
	snapshot := workspaceSnapshot{}
	if presenter.workspace != nil {
		snapshot = workspaceSnapshot{
			Open:           true,
			Title:          presenter.workspace.Name,
			ReadOnly:       presenter.readOnly,
			Modified:       presenter.workspace.Modified(),
			Nodes:          treeEntries(presenter.workspace),
			Expanded:       append(append([]string{}, presenter.expanded...), presenter.ancestors(presenter.selected)...),
			ResetExpansion: true,
			Selected:       string(presenter.selected),
		}
		if presenter.selectedChain != "" {
			snapshot.Expanded = append(snapshot.Expanded, string(presenter.selectedChain))
			snapshot.Selected = referenceID(presenter.selectedChain, presenter.selected)
		}
	}
	encoded, _ := json.Marshal(snapshot)
	presenter.screen.SetWorkspace(string(encoded))
}

func (presenter *Presenter) ancestors(id model.ULID) []string {
	var result []string
	for {
		parent, ok := presenter.workspace.Parent(id)
		if !ok || parent == presenter.workspace.ID {
			return result
		}
		result = append(result, string(parent))
		id = parent
	}
}

func (saves *saver) run(job func()) {
	saves.jobs <- job
}

// stop waits until all pending jobs are done.
func (saves *saver) stop() {
	close(saves.jobs)
	<-saves.done
}

// releaseLater stops watcher and releases lock after all pending saves.
func releaseLater(saves *saver, lock *store.Lock, watcher *store.Watcher) {
	if lock == nil && watcher == nil {
		return
	}
	saves.run(func() {
		if watcher != nil {
			watcher.Stop()
		}
		if lock != nil {
			lock.Release()
		}
	})
}

// copyName names copies: "<name> copy", "<name> copy 2" and so on.
func copyName(name string, attempt int) string {
	if attempt == 1 {
		return i18n.Tr("%1 copy", name)
	}
	return i18n.Tr("%1 copy %2", name, attempt)
}

func inheritanceChanges(before, after model.Inheritance) []string {
	var changes []string
	if !reflect.DeepEqual(before.Auth, after.Auth) {
		changes = append(changes, i18n.Tr("authentication"))
	}
	if !reflect.DeepEqual(model.EffectiveHeaders(before.Headers, nil, nil), model.EffectiveHeaders(after.Headers, nil, nil)) {
		changes = append(changes, i18n.Tr("headers"))
	}
	if before.Settings != after.Settings {
		changes = append(changes, i18n.Tr("settings"))
	}
	return changes
}

func describeError(err error) string {
	switch {
	case errors.Is(err, model.ErrDuplicateName):
		return i18n.Tr("The name is already in use: %1", err)
	case errors.Is(err, model.ErrEmptyName):
		return i18n.Tr("Enter a name.")
	case errors.Is(err, model.ErrInvalidMove):
		return i18n.Tr("The element cannot be moved there.")
	case errors.Is(err, model.ErrInChain):
		return i18n.Tr("The request is already in the chain.")
	}
	return err.Error()
}
