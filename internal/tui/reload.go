package tui

import (
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/look"
)

// reloadZone is the last line while it offers to reload the sidebar for a new kspaces.
const reloadZone = "reload"

// exeCheck is whether the kspaces binary the sidebar runs was replaced since it started, nil when it
// cannot tell.
func exeCheck() func() bool {
	exe, err := os.Executable()
	if err != nil {
		return nil
	}
	return spaces.ExeChanged(exe)
}

// reloadLine is the last line once kspaces was installed again: a click on it reloads the sidebar.
func (m *sidebar) reloadLine() string {
	th, width := m.th, m.contentWidth()
	return th.DrawZone(reloadZone, look.Plain, width, th.Cut(width, look.Busy("Updated: click to reload"))...)
}

// reload quits the sidebar for RunSidebar to start the kspaces now installed in its place.
func (m *sidebar) reload() tea.Cmd {
	m.reloading = true
	return tea.Quit
}
