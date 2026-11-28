package ui

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"nightwulf.org/alviss/i18n"
	"nightwulf.org/alviss/model"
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
	Command  string   `json:"command"`
	ID       string   `json:"id"`
	Parent   string   `json:"parent"`
	Name     string   `json:"name"`
	Path     string   `json:"path"`
	Position int      `json:"position"`
	IDs      []string `json:"ids"`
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
	case "new_api", "new_group", "new_request":
		presenter.create(received.Command, id, received.Name)
	case "rename":
		presenter.structural(func() (model.ULID, error) { return id, presenter.workspace.Rename(id, received.Name) })
	case "duplicate":
		presenter.structural(func() (model.ULID, error) { return presenter.workspace.Duplicate(id, copyName) })
	case "delete":
		presenter.delete(id)
	case "move":
		presenter.move(id, model.ULID(received.Parent), received.Position)
	case "select":
		presenter.selected = id
		presenter.showSelected()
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
	if presenter.workspace == nil {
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
	applyEditor(&values, state)
	request.Values.SetWorking(values)
	if request.Modified() != wasModified {
		presenter.screen.SetRequestTitle(request.Name, request.Modified())
		presenter.showWorkspace()
	}
}

func (presenter *Presenter) newWorkspace(path string) {
	presenter.closeWorkspace()
	name := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	workspace, err := model.NewWorkspace(name)
	if err != nil {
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

// attach makes workspace the open workspace.
func (presenter *Presenter) attach(workspace *model.Workspace, path string, readOnly bool) {
	presenter.workspace = workspace
	presenter.path = path
	presenter.readOnly = readOnly
	presenter.selected = ""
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
	presenter.readOnly = false
	presenter.selected = ""
	presenter.expanded = nil
	presenter.showSelected()
	presenter.showWorkspace()
}

// releaseWorkspace stops watching and releases the lock after all pending
// saves.
func (presenter *Presenter) releaseWorkspace() {
	releaseLater(presenter.saves, presenter.lock, presenter.watcher)
	presenter.lock = nil
	presenter.watcher = nil
}

// save saves all modified elements (WS-007).
func (presenter *Presenter) save() {
	if !presenter.writable() {
		return
	}
	presenter.workspace.Commit()
	presenter.write()
	presenter.showSelected()
	presenter.showWorkspace()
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
		presenter.selected = selected
	}
	if presenter.workspace.Kind(presenter.selected) == "" {
		presenter.selected = ""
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
		if kind == "new_group" {
			group, err := presenter.workspace.AddGroup(parent, name)
			if err != nil {
				return "", err
			}
			return group.ID, nil
		}
		request, err := presenter.workspace.AddRequest(parent, name)
		if err != nil {
			return "", err
		}
		return request.ID, nil
	})
}

// containerFor returns the API or group in which new elements are created
// for the selected element: the element itself, or the parent of a request.
// Without selection, the last API is used.
func (presenter *Presenter) containerFor(selection model.ULID) (model.ULID, bool) {
	switch presenter.workspace.Kind(selection) {
	case model.KindAPI, model.KindGroup:
		return selection, true
	case model.KindRequest:
		return presenter.workspace.Parent(selection)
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
	workspace := presenter.workspace
	presenter.screen.Confirm(question, func(accepted bool) {
		if !accepted || workspace != presenter.workspace {
			return
		}
		presenter.structural(func() (model.ULID, error) { return "", presenter.workspace.Delete(id) })
	})
}

// move moves an element. Moving into another API reports the inherited
// settings that change (ORG-008).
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

// showSelected loads the selected request into the editor, or clears it.
func (presenter *Presenter) showSelected() {
	view := requestEditorView{}
	if presenter.workspace != nil {
		if request := presenter.workspace.Request(presenter.selected); request != nil {
			view = editorView(request)
		}
	}
	encoded, _ := json.Marshal(view)
	presenter.screen.ShowRequest(string(encoded))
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
	if !reflect.DeepEqual(before.Headers, after.Headers) {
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
	}
	return err.Error()
}
