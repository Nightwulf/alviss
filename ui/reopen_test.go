package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"nightwulf.org/alviss/state"
)

func TestReopenOnStart(test *testing.T) {
	test.Run("WS-022/the workspace open at the last close is reopened", func(test *testing.T) {
		presenter, _, path := newOpenPresenter(test)
		addRequest(test, presenter, "list")
		flush(test, presenter)
		saved := presenter.Shutdown()
		if saved.LastWorkspace != path {
			test.Fatalf("last workspace = %q, want %q", saved.LastWorkspace, path)
		}
		next, screen := newTestPresenter(test)
		next.state = saved
		next.Started()
		pump(test, screen, func() bool { return next.workspace != nil })
		if next.path != path || len(next.workspace.APIs) != 1 {
			test.Errorf("reopened %q with %d APIs", next.path, len(next.workspace.APIs))
		}
	})

	test.Run("WS-022/a workspace closed before quitting is not reopened", func(test *testing.T) {
		presenter, _, _ := newOpenPresenter(test)
		presenter.Command(`{"command":"close_workspace"}`)
		if saved := presenter.Shutdown(); saved.LastWorkspace != "" {
			test.Errorf("last workspace = %q, want none", saved.LastWorkspace)
		}
	})

	test.Run("WS-023/a workspace that cannot be opened leaves the client without workspace", func(test *testing.T) {
		missing := filepath.Join(test.TempDir(), "gone.json")
		presenter, screen := newTestPresenter(test)
		presenter.state = state.State{LastWorkspace: missing, ExpandedNodes: map[string][]string{}}
		presenter.Started()
		pump(test, screen, func() bool { return len(screen.messages) > 0 })
		if presenter.workspace != nil || !strings.Contains(screen.messages[0], missing) {
			test.Errorf("workspace open = %v, message = %q", presenter.workspace != nil, screen.messages[0])
		}
	})
}
