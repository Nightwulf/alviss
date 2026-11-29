package ui

import (
	"path/filepath"
	"strings"
	"testing"

	"nightwulf.org/alviss/state"
)

func TestReopenOnStart(t *testing.T) {
	t.Run("WS-022/the workspace open at the last close is reopened", func(t *testing.T) {
		presenter, _, path := newOpenPresenter(t)
		addRequest(t, presenter, "list")
		flush(t, presenter)
		saved := presenter.Shutdown()
		if saved.LastWorkspace != path {
			t.Fatalf("last workspace = %q, want %q", saved.LastWorkspace, path)
		}
		next, screen := newTestPresenter(t)
		next.state = saved
		next.Started()
		pump(t, screen, func() bool { return next.workspace != nil })
		if next.path != path || len(next.workspace.APIs) != 1 {
			t.Errorf("reopened %q with %d APIs", next.path, len(next.workspace.APIs))
		}
	})

	t.Run("WS-022/a workspace closed before quitting is not reopened", func(t *testing.T) {
		presenter, _, _ := newOpenPresenter(t)
		presenter.Command(`{"command":"close_workspace"}`)
		if saved := presenter.Shutdown(); saved.LastWorkspace != "" {
			t.Errorf("last workspace = %q, want none", saved.LastWorkspace)
		}
	})

	t.Run("WS-023/a workspace that cannot be opened leaves the client without workspace", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "gone.json")
		presenter, screen := newTestPresenter(t)
		presenter.state = state.State{LastWorkspace: missing, ExpandedNodes: map[string][]string{}}
		presenter.Started()
		pump(t, screen, func() bool { return len(screen.messages) > 0 })
		if presenter.workspace != nil || !strings.Contains(screen.messages[0], missing) {
			t.Errorf("workspace open = %v, message = %q", presenter.workspace != nil, screen.messages[0])
		}
	})
}
