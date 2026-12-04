package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
	"github.com/chancez/kspaces/internal/tui/look"
)

// contextMenu is the menu a right click, or `m`, opens on a row of the spaces list: the actions of the
// row's entry that apply, from the registry, grouped by their sections, each with the key that runs it. It
// is drawn over the rows below the one it was opened on, or above when it would run off the bottom. Its
// actions are bound to the entry as it was, rather than to the row's index, as a refresh can rebuild the
// rows while it is open.
type contextMenu[M any] struct {
	items []interact.Bound[M]
	// keys are the keys that run items, by index, empty for an item with none.
	keys []string
	// own is the target of the menu's own keys, and of the targets of what its items act on, whose keys
	// run them from the menu when own does not take them.
	own interact.Target[M]
	of  []interact.Target[M]
	// rules are the rules drawn above items, by the item's index, each with the section it starts: the
	// first item's always, and one between sections. The section is empty when the menu has only one.
	rules map[int]string
	sel   int
	// The screen row of the rule above the items.
	top int
	// chosen are the items marked as chosen now, by index, as the sort mode in its menu; nil for a menu
	// of actions rather than choices, which has no column of marks.
	chosen map[int]bool
	// ofError is a menu of the last line's error, which acting in leaves the error there, see keepsError.
	ofError bool
	// ofCursor is a menu of the entry under the cursor, which is drawn as the cursor while it is open.
	ofCursor bool
	// names are what the sections act on, by section, drawn after their heads.
	names map[string]string
}

// height is how many rows the menu takes: its items, the rules above them and the one below.
func (c *contextMenu[M]) height() int {
	return len(c.items) + len(c.rules) + 1
}

// newMenu is the menu of what applies to m of ts, each section's items together, the sections in the
// order their first items come, with own's keys; nil when nothing does.
func newMenu[M any](m M, own interact.Target[M], ts ...interact.Target[M]) *contextMenu[M] {
	var order []string
	by := map[string][]interact.Bound[M]{}
	var groups []interact.Group[M]
	for _, t := range ts {
		groups = append(groups, t.Groups(m)...)
	}
	for _, g := range groups {
		for _, it := range g.Actions {
			if _, ok := by[it.Section]; !ok {
				order = append(order, it.Section)
			}
			by[it.Section] = append(by[it.Section], it)
		}
	}
	if len(order) == 0 {
		return nil
	}
	menu := &contextMenu[M]{rules: map[int]string{}, own: own, of: ts}
	for _, s := range order {
		head := s
		if len(order) == 1 {
			head = ""
		}
		menu.rules[len(menu.items)] = head
		menu.items = append(menu.items, by[s]...)
	}
	keys := interact.Keys(m, append([]interact.Target[M]{own}, ts...)...)
	for _, it := range menu.items {
		menu.keys = append(menu.keys, keyOf(keys, it))
	}
	return menu
}

// name has each section of the menu that names has a name for name it after its head, a menu of one
// section too.
func (c *contextMenu[M]) name(names map[string]string) {
	c.names = names
	for i := range c.rules {
		if s := c.items[i].Section; names[s] != "" {
			c.rules[i] = s
		}
	}
}

// keyOf is the first of keys that runs b, empty for none.
func keyOf[M any](keys []interact.Key[M], b interact.Bound[M]) string {
	for _, k := range keys {
		if k.Action.Same(b) {
			return k.Keys()[0]
		}
	}
	return ""
}

// lookup is what msg runs while the menu is open: one of its own keys, else an item's, item true for one
// of those, which closes the menu as choosing it does.
func (c *contextMenu[M]) lookup(m M, msg tea.KeyPressMsg) (a interact.Bound[M], item, ok bool) {
	if a, ok := interact.Lookup(m, msg, c.own); ok {
		return a, false, true
	}
	a, ok = interact.Lookup(m, msg, c.of...)
	return a, ok, ok
}

// lines draws the menu width cells wide, each item marked so the mouse finds it.
func (c *contextMenu[M]) lines(th *look.Theme, width int) []string {
	var drawn []string
	for i, it := range c.items {
		if head, ok := c.rules[i]; ok {
			drawn = append(drawn, drawMenuRule(th, head, c.names[head], width))
		}
		surface := look.Plain
		if i == c.sel {
			surface = look.Cursor
		}
		// A menu of choices marks the chosen ones before the labels, a space from them.
		lead := []look.Span{look.Text(" ")}
		if c.chosen != nil {
			lead = []look.Span{look.Chosen(c.chosen[i]), look.Text(" ")}
		}
		// The key goes at the right edge, a space in from it, while the label fits beside it: the label says
		// more of what the item does.
		var key []look.Span
		if k := c.keys[i]; k != "" && th.Width(lead...)+th.Width(look.Text(it.Title))+1+th.Width(look.Key(k))+1 <= width {
			key = []look.Span{look.Key(k), look.Text(" ")}
		}
		label := th.Cut(max(width-th.Width(lead...)-th.Width(key...), 0), look.Text(it.Title))
		pad := look.Text(strings.Repeat(" ", max(width-th.Width(lead...)-th.Width(label...)-th.Width(key...), 0)))
		spans := append(append(append(lead, label...), pad), key...)
		drawn = append(drawn, th.DrawZone(fmt.Sprintf(menuZone, i), surface, width, spans...))
	}
	return append(drawn, drawMenuRule(th, "", "", width))
}

// drawMenuRule is a rule width cells long with head, a section's name, muted on it, as ruleWith draws it,
// and after it name, what the section acts on.
func drawMenuRule(th *look.Theme, head, name string, width int) string {
	if head == "" {
		return th.Render(look.Plain, ruleWith(th, width)...)
	}
	// The name gives way before the head, which the section's items read by.
	room := width - 4 - th.Width(look.Muted(head+" "))
	if room < 1 {
		name = ""
	}
	spans := menuHead(head, name)
	if name != "" {
		spans = append(spans[:1], th.Cut(room, spans[1])...)
	}
	return th.Render(look.Plain, ruleWith(th, width, spans...)...)
}

// menuHead is a section's head, muted, and what it acts on after it, when there is that.
func menuHead(head, name string) []look.Span {
	if name == "" {
		return []look.Span{look.Muted(head)}
	}
	return []look.Span{look.Muted(head + " "), look.Text(name)}
}

// openMenu opens the menu of ts, drawn from screen row y.
func (m *sidebar) openMenu(y int, ts ...interact.Target[*sidebar]) {
	menu := newMenu(m, theMenu.Target(menuSubject{}), ts...)
	if menu == nil {
		return
	}
	m.menuY, m.menuAt = y, time.Now()
	menu.top = y + 1
	if menu.top+menu.height() > m.height-1 {
		menu.top = max(y-menu.height(), 0)
	}
	m.menu = menu
	m.unhover()
}

// menuAtCursor opens the menu of the entry under the cursor, when it is on screen: a spaces row, or a
// status entry under its first line as the last frame drew it.
func (m *sidebar) menuAtCursor() {
	switch {
	case m.cursor < len(m.rows):
		if m.cursor >= m.offset {
			m.openCursorMenu(headerRows + m.cursor - m.offset)
		}
	default:
		if zones := m.zones[fmt.Sprintf(entryZone, m.cursor)]; len(zones) > 0 {
			m.openCursorMenu(zones[0].Y)
		}
	}
}

// openCursorMenu opens the menu of the entry under the cursor, drawn from screen row y, its sections named
// after what of the entry they act on, see entryNames.
func (m *sidebar) openCursorMenu(y int) {
	t, ok := m.entryTarget(m.cursor)
	if !ok {
		return
	}
	m.openMenu(y, t)
	if m.menu != nil {
		m.menu.ofCursor = true
		m.menu.name(m.entryNames(m.cursor))
	}
}

// entryNames are what of entry i the menu's sections act on, by section: of a spaces row its space,
// worktree and session, of a group's header the group, and of a host's its host.
func (m *sidebar) entryNames(i int) map[string]string {
	if i < 0 || i >= len(m.rows) {
		return nil
	}
	r := m.rows[i]
	switch {
	case r.Group != nil && !r.Group.Hidden:
		return map[string]string{"Group": r.Group.Name}
	case r.HostHeader:
		return map[string]string{"Host": r.Host}
	case r.Group != nil || r.Space == nil:
		return nil
	case r.Other:
		return map[string]string{sectionSession: r.Space.Name}
	}
	names := map[string]string{sectionSpace: r.Space.Name}
	if r.Worktree != nil {
		names[sectionWorktree] = r.Dir()
		names[sectionSession] = r.Dir()
	}
	return names
}

// menuOnCursor is whether a menu of the entry under the cursor is open, over the rows or floating.
func (m *sidebar) menuOnCursor() bool {
	return m.menu != nil && m.menu.ofCursor || m.floating != nil && m.floating.ofCursor
}

// cursorShown is whether the entry under the cursor is drawn as the cursor: while keys move it, or while
// its menu is open, so what the menu acts on shows.
func (m *sidebar) cursorShown() bool {
	return m.navigating() || m.menuOnCursor()
}

// floatMenu sends the menu just opened to the menu host, at the cell it opened at, and leaves the rows
// alone; if the host is gone, the menu stays over the rows.
func (m *sidebar) floatMenu() {
	if err := m.floatMenus.show(m.th, m.menu, m.menuX+1, m.menuY+1, m.menuAt); err != nil {
		logs.Error("showing a menu in its float, menus stay in the sidebar", err)
		m.floatMenus = nil
		return
	}
	m.floating, m.menu = m.menu, nil
}

func (m *sidebar) runMenuItem(i int) tea.Cmd {
	menu := m.menu
	m.menu = nil
	if menu == nil || i < 0 || i >= len(menu.items) || !menu.items[i].Applies(m) {
		return nil
	}
	return menu.items[i].Run(m)
}

// updateMenu handles input while the menu is open. It reports false for what should reach the sidebar as
// usual, such as a right click elsewhere, which opens that row's menu instead.
func (m *sidebar) updateMenu(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case tea.MouseMotionMsg:
		if i, ok := m.menuItemAt(msg.X, msg.Y); ok {
			m.menu.sel = i
		}
		return nil, true
	case tea.MouseClickMsg:
		if msg.Button == tea.MouseLeft {
			if i, ok := m.menuItemAt(msg.X, msg.Y); ok {
				return m.runMenuItem(i), true
			}
			// A click on a section's header or a rule is a near miss of an item, so the menu stays.
			if msg.Y < m.menu.top || msg.Y >= m.menu.top+m.menu.height() || msg.X >= m.contentWidth() {
				m.menu = nil
			}
			return nil, true
		}
		m.menu = nil
		return nil, false
	case tea.MouseWheelMsg:
		m.menu = nil
		return nil, false
	case tea.BlurMsg:
		// The sidebar lost focus, as to a click in another window.
		m.menu = nil
		return nil, false
	case tea.KeyPressMsg:
		// Keys neither the menu nor its items take do nothing while it is open.
		a, item, ok := m.menu.lookup(m, msg)
		if item {
			m.menu = nil
		}
		if !ok {
			return nil, true
		}
		return a.Run(m), true
	}
	return nil, false
}

// menuItemAt is the menu item drawn at x, y in the last frame.
func (m *sidebar) menuItemAt(x, y int) (int, bool) {
	for i := range m.menu.items {
		if m.inZone(fmt.Sprintf(menuZone, i), x, y) {
			return i, true
		}
	}
	return 0, false
}

// drawMenu draws the open menu over lines, each item marked so the mouse finds it.
func (m *sidebar) drawMenu(lines []string) {
	if m.menu == nil {
		return
	}
	for i, l := range m.menu.lines(m.th, m.contentWidth()) {
		if m.menu.top+i < len(lines) {
			lines[m.menu.top+i] = l
		}
	}
}

// toggleFold hides or shows the linked worktrees of the space at root, in every sidebar.
func (m *sidebar) toggleFold(host, root string) {
	key := spaces.FoldKey(host, root)
	m.folded[key] = !m.folded[key]
	if err := spaces.SaveFolded(m.folded); err != nil {
		m.failed = err
	}
	m.setRows()
	for i, r := range m.rows {
		if r.Main && r.Space != nil && r.Space.Root == root && r.Host == host {
			m.cursor = i
		}
	}
	m.scrollToCursor()
}

// toggleGroupFold hides or shows the spaces of the group called name, in every sidebar, as toggleFold
// does a space's worktrees.
func (m *sidebar) toggleGroupFold(host, name string) {
	key := spaces.FoldKey(host, spaces.GroupKey(name))
	m.folded[key] = !m.folded[key]
	if err := spaces.SaveFolded(m.folded); err != nil {
		m.failed = err
	}
	m.setRows()
	for i, r := range m.rows {
		if r.Group != nil && r.Group.Name == name && r.Host == host {
			m.cursor = i
		}
	}
	m.scrollToCursor()
}

// toggleHiddenFold shows or hides host's hidden spaces, in every sidebar, as toggleGroupFold does a
// group's spaces.
func (m *sidebar) toggleHiddenFold(host string) {
	key := spaces.FoldKey(host, spaces.HiddenKey)
	m.folded[key] = !m.folded[key]
	if err := spaces.SaveFolded(m.folded); err != nil {
		m.failed = err
	}
	m.setRows()
	for i, r := range m.rows {
		if r.Group != nil && r.Group.Hidden && r.Host == host {
			m.cursor = i
		}
	}
	m.scrollToCursor()
}

// hideable reports whether r is a row of a space its host keeps a place for, or can: a repository or an
// ad hoc space its host keeps, rather than a session in no space. A linked worktree's
// row, of a repository, hides the worktree, see spaces.KeptSpace.HiddenWorktrees; a missing one's has no
// directory to hide it by. Nothing is hidden on a host that does not answer, which keeps what is hidden.
func (m *sidebar) hideable(r spaces.Row) bool {
	switch {
	case r.Space == nil || r.Other && !r.AdHoc || r.Space.Key() == "" || r.HiddenWorktrees || !m.reaches(r.Host):
		return false
	case !r.Main:
		return r.Space.Root != "" && !r.Missing && r.Worktree != nil && r.Worktree.Path != ""
	case r.Space.Root != "":
		return true
	}
	kept := m.adHoc
	if r.Host != "" {
		kept = m.remotes[r.Host].AdHoc
	}
	return slices.ContainsFunc(kept, func(a spaces.KeptSpace) bool { return a.Root == "" && a.Name == r.Space.Name })
}

// hideSpace hides what r is, on its host, or shows it again, see spaces.EditHide: its space, from the
// space's own row, else its worktree. The rows show it at once, and a fresh load follows for what the
// server says.
func (m *sidebar) hideSpace(r spaces.Row, hidden bool) tea.Cmd {
	return m.hideSpaces([]spaces.Row{r}, hidden)
}

// hideSpaces is hideSpace for each of rows, once.
func (m *sidebar) hideSpaces(rows []spaces.Row, hidden bool) tea.Cmd {
	var cmds []tea.Cmd
	for _, r := range uniqueSpaces(rows) {
		k := hideKeyOf(r)
		e := spaces.SpaceEdit{Op: spaces.EditHide, Key: k.key, Worktree: k.worktree, Hidden: hidden}
		if m.hiding == nil {
			m.hiding = map[hideKey]bool{}
		}
		m.hiding[k] = hidden
		m.setHidden(k, hidden)
		cmds = append(cmds, m.editCmd(r.Host, e))
	}
	m.setRows()
	m.scrollToCursor()
	return tea.Batch(cmds...)
}

// hideKey is a space on a host, empty for this machine, by its key, or with worktree its linked worktree
// of that directory name.
type hideKey struct {
	host     string
	key      string
	worktree string
}

// hideKeyOf is what hiding r hides: its space from the space's own row, else its worktree.
func hideKeyOf(r spaces.Row) hideKey {
	k := hideKey{host: r.Host, key: r.Space.Key()}
	if !r.Main {
		k.worktree = filepath.Base(r.Worktree.Path)
	}
	return k
}

// setHidden has the sidebar's spaces show k hidden or not, and reports whether they did before.
func (m *sidebar) setHidden(k hideKey, hidden bool) (was bool) {
	list := m.spacesOn(k.host)
	i := slices.IndexFunc(list, func(s spaces.Space) bool { return s.Key() == k.key })
	if i < 0 {
		return hidden
	}
	s := list[i]
	if k.worktree == "" {
		was = s.Hidden
		s.Hidden = hidden
	} else {
		was = slices.Contains(s.HiddenWorktrees, k.worktree)
		s.HiddenWorktrees = slices.DeleteFunc(slices.Clone(s.HiddenWorktrees), func(w string) bool { return w == k.worktree })
		if hidden {
			s.HiddenWorktrees = append(s.HiddenWorktrees, k.worktree)
		}
	}
	if was != hidden {
		list = slices.Clone(list)
		list[i] = s
		m.setSpacesOn(k.host, list)
	}
	return was
}

// keepHiding has what was hidden or shown here, that a load has not yet seen so, as it was asked to be,
// and forgets what a load has.
func (m *sidebar) keepHiding() {
	for k, hidden := range m.hiding {
		if m.setHidden(k, hidden) == hidden {
			delete(m.hiding, k)
		}
	}
}

// hasTabs reports whether r is a worktree's row whose session has tabs to list, see spaces.WithTabs.
func (m *sidebar) hasTabs(r spaces.Row) bool {
	if r.Worktree == nil || r.Tab != nil || r.Folded || r.Missing || m.filtering {
		return false
	}
	if len(m.kitty.Tabs[r.Worktree.Session]) > 0 {
		return true
	}
	kept := m.keptTabs(r.Worktree.Host)
	return kept != nil && len(kept(r.Worktree.Session)) > 0
}

// toggleTabs folds the tabs of session away, or lists them again, in every sidebar, the cursor going to the
// session's row.
func (m *sidebar) toggleTabs(session string) {
	key := spaces.TabsKey(session)
	m.folded[key] = !m.folded[key]
	if !m.folded[key] {
		delete(m.folded, key)
	}
	if err := spaces.SaveFolded(m.folded); err != nil {
		m.failed = err
	}
	m.setRows()
	for i, r := range m.rows {
		if r.Worktree != nil && r.Tab == nil && r.Worktree.Session == session {
			m.cursor = i
		}
	}
	m.scrollToCursor()
}

// toggleHiddenWorktrees shows or folds the hidden worktrees of host's space at root, in every sidebar,
// the cursor staying on their row.
func (m *sidebar) toggleHiddenWorktrees(host, root string) {
	key := spaces.FoldKey(host, spaces.HiddenWorktreesKey(root))
	m.folded[key] = !m.folded[key]
	if err := spaces.SaveFolded(m.folded); err != nil {
		m.failed = err
	}
	m.setRows()
	for i, r := range m.rows {
		if r.HiddenWorktrees && r.Space.Root == root && r.Host == host {
			m.cursor = i
		}
	}
	m.scrollToCursor()
}

// uniqueSpaces are rows, one for each thing hiding them hides, see hideKeyOf, in their order.
func uniqueSpaces(rows []spaces.Row) []spaces.Row {
	var out []spaces.Row
	for _, r := range rows {
		if !slices.ContainsFunc(out, func(o spaces.Row) bool { return hideKeyOf(o) == hideKeyOf(r) }) {
			out = append(out, r)
		}
	}
	return out
}

// toggleHidden leaves host's group called name out of the list, or puts it back, in every sidebar. Its
// status entries go and come with it, see spaces.Shown.
func (m *sidebar) toggleHidden(host, name string) {
	if m.hidden == nil {
		m.hidden = map[string]bool{}
	}
	k := hiddenKey(host, name)
	m.hidden[k] = !m.hidden[k]
	if err := spaces.SaveHidden(m.hidden); err != nil {
		m.failed = err
	}
	at := m.cursorAt()
	m.kitty.Statuses = spaces.Shown(m.spaces, m.hidden, m.remotes, m.statuses)
	m.statusOffset = min(m.statusOffset, max(len(m.kitty.Statuses)-1, 0))
	m.rebuildRows(at)
	m.scrollToCursor()
}

// openPicker opens the picker in a popup for the window beside the sidebar, as `kspaces pick --from` does.
func (m *sidebar) openPicker() tea.Cmd {
	m.remote = false
	cfg, home := m.cfg, m.kitty.Home
	return func() tea.Msg {
		if err := spaces.LaunchPicker(cfg, home); err != nil {
			return failedMsg{err}
		}
		return nil
	}
}

// ask opens the form open opens, in a popup as newWorktree's; the next poll shows what it did.
func (m *sidebar) ask(open func(cfg config.Config, st kitty.State) error) tea.Cmd {
	m.remote = false
	cfg, st := m.cfg, m.kitty
	return func() tea.Msg {
		if err := open(cfg, st); err != nil {
			return failedMsg{err}
		}
		return nil
	}
}

// newTab adds a shell tab in wt to its session and switches to it, see spaces.OpenShell.
func (m *sidebar) newTab(wt spaces.Worktree) tea.Cmd {
	m.remote = false
	cfg, st, p, self := m.cfg, m.kitty, m.poller, m.self
	return func() tea.Msg {
		if err := spaces.OpenShell(cfg, st, wt); err != nil {
			return failedMsg{err}
		}
		return relistedMsg{p.Windows().View(self)}
	}
}

// editCmd has host's server do e, see spaces.EditOn, and polls, so the rows show it.
func (m *sidebar) editCmd(host string, e spaces.SpaceEdit) tea.Cmd {
	if host != "" {
		return m.remoteEdit(host, e)
	}
	cfg, self, p := m.cfg, m.self, m.poller
	return func() tea.Msg {
		if err := editOn(cfg, host, e); err != nil {
			return failedMsg{err}
		}
		return p.Poll().View(self)
	}
}

// newSpace opens the form that makes an ad hoc space on host, empty for this machine, in a popup as
// newWorktree's.
func (m *sidebar) newSpace(host, group string) tea.Cmd {
	cfg, st := m.cfg, m.kitty
	return func() tea.Msg {
		if err := spaces.AskNewSpace(cfg, st, host, group); err != nil {
			return failedMsg{err}
		}
		return nil
	}
}
