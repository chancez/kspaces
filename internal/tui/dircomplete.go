package tui

import (
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/look"
)

// dirCompletion completes a directory field on a host: the directories what it has completes to, as the
// host says, see spaces.CompleteDir, listed under it, and tab completing it as far as they agree.
type dirCompletion struct {
	// complete asks the host, nil for no completion; dirs are its answer for asked.
	complete func(prefix string) ([]string, error)
	dirs     []string
	asked    string
}

// dirsMsg are the directories the path typed, prefix, can be completed to.
type dirsMsg struct {
	prefix string
	dirs   []string
}

// ask asks the host about value, the field's, when it has not been asked about it yet: in the
// background, as another host's server is over ssh.
func (c *dirCompletion) ask(value string) tea.Cmd {
	if c.complete == nil || value == c.asked {
		return nil
	}
	c.asked = value
	complete := c.complete
	return func() tea.Msg {
		dirs, _ := complete(value)
		return dirsMsg{prefix: value, dirs: dirs}
	}
}

// heard takes msg, the host's answer, when it is about what field has now.
func (c *dirCompletion) heard(msg dirsMsg, field *lineField) {
	if msg.prefix == field.Value() {
		c.dirs = msg.dirs
	}
}

// fill completes field as far as its directories agree, and is false when that adds nothing, as tab
// then goes on to the next field.
func (c *dirCompletion) fill(field *lineField) (tea.Cmd, bool) {
	value := field.Value()
	if len(c.dirs) == 0 || c.asked != value {
		return nil, false
	}
	done := spaces.CompletedDir(value, c.dirs)
	if done == value {
		return nil, false
	}
	field.fill(done)
	return c.ask(done), true
}

// lines are the directories listed under field, indented as its box is, none while they are not of what
// it has.
func (c *dirCompletion) lines(th *look.Theme, width int, field *lineField) []string {
	if len(c.dirs) == 0 || c.asked != field.Value() {
		return nil
	}
	var names []string
	for _, d := range c.dirs {
		names = append(names, filepath.Base(d)+"/")
	}
	return []string{strings.Repeat(" ", labelWidth) + th.Render(look.Plain, th.Cut(max(width-labelWidth, 1), look.Muted(strings.Join(names, "  ")))...)}
}
