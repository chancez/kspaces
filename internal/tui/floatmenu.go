package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/state"
	"github.com/chancez/kspaces/internal/term"
	"github.com/chancez/kspaces/internal/tui/look"
)

// With [sidebar] menu = "float" a sidebar shows its menus in a kitty window floating over its OS window, at
// the click, rather than over its own rows, so a menu can be wider than the sidebar. The window is started
// hidden with the sidebar, running `kspaces menu-host`, and kept: starting one per menu would be slower. The
// sidebar draws each menu's rows, plain and under the cursor, and sends them over a unix socket; the host
// shows them where it is told, and answers with the item chosen, or none, once the menu closes. All a menu's
// items do stays in the sidebar. The host ends when the sidebar does, which closes its window. A kitty
// before floats refuses the window, and the sidebar draws its menus over its rows as before.

// menuRequest is a menu for the host to show: its rows, where, in cells of the OS window, and how wide.
// Clicked is when it was asked for, in Unix nanoseconds, so the host can log how long showing it took.
type menuRequest struct {
	Seq     int       `json:"seq"`
	Rows    []menuRow `json:"rows"`
	X       int       `json:"x"`
	Y       int       `json:"y"`
	Width   int       `json:"width"`
	Clicked int64     `json:"clicked"`
}

// menuRow is a row of a menu: drawn plain and, for an item, under the cursor, with the index of the item
// and the key that runs it; Item is -1 for a rule.
type menuRow struct {
	Plain    string `json:"plain"`
	Selected string `json:"selected,omitempty"`
	Item     int    `json:"item"`
	Key      string `json:"key,omitempty"`
}

// menuReply is the item chosen in the menu Seq, -1 for none.
type menuReply struct {
	Seq    int `json:"seq"`
	Chosen int `json:"chosen"`
}

// floatMenus is a sidebar's end of its menu host.
type floatMenus struct {
	conn net.Conn
	enc  *json.Encoder
	seq  int
}

// floatMenusMsg is the menu host started, its connection ready.
type floatMenusMsg struct{ f *floatMenus }

// floatChoiceMsg is the host's answer to a menu.
type floatChoiceMsg struct{ menuReply }

// floatMenusGoneMsg is the host gone, after which menus are drawn over the rows again.
type floatMenusGoneMsg struct{}

// menuSocket is the socket the sidebar self listens on for its menu host.
func menuSocket(self term.ID) string {
	return filepath.Join(state.RuntimeDir(), "menu-"+self+".sock")
}

// startFloatMenus starts the menu host of the sidebar self in the background and sends floatMenusMsg once it
// has connected, floatChoiceMsg for each answer, and floatMenusGoneMsg when it goes. stop ends it.
func startFloatMenus(self term.ID, send func(tea.Msg)) (stop func()) {
	path := menuSocket(self)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		logs.Error("starting the menu float", err)
		return func() {}
	}
	// A sidebar that did not exit cleanly leaves its socket behind.
	os.Remove(path)
	ln, err := net.Listen("unix", path)
	if err != nil {
		logs.Error("starting the menu float", err)
		return func() {}
	}
	done := make(chan struct{})
	var conn net.Conn
	go func() {
		start := time.Now()
		if _, err := kitty.LaunchMenuFloat(self, "menu-host", "--socket", path); err != nil {
			logs.Error("starting the menu float, menus stay in the sidebar", err)
			ln.Close()
			return
		}
		ln.(*net.UnixListener).SetDeadline(time.Now().Add(5 * time.Second))
		c, err := ln.Accept()
		ln.Close()
		os.Remove(path)
		if err != nil {
			logs.Error("waiting for the menu float, menus stay in the sidebar", err)
			return
		}
		conn = c
		logs.Took("started the menu float", start)
		send(floatMenusMsg{&floatMenus{conn: c, enc: json.NewEncoder(c)}})
		dec := json.NewDecoder(c)
		for {
			var r menuReply
			if err := dec.Decode(&r); err != nil {
				select {
				case <-done:
				default:
					send(floatMenusGoneMsg{})
				}
				return
			}
			send(floatChoiceMsg{r})
		}
	}()
	return func() {
		close(done)
		ln.Close()
		if conn != nil {
			conn.Close()
		}
		os.Remove(path)
	}
}

// show sends menu, opened at x, y of the sidebar, to the host, drawn in th.
func (f *floatMenus) show(th *look.Theme, menu *contextMenu[*sidebar], x, y int, clicked time.Time) error {
	f.seq++
	width := menu.naturalWidth(th)
	req := menuRequest{Seq: f.seq, Rows: menu.floatRows(th, width), X: x, Y: y, Width: width, Clicked: clicked.UnixNano()}
	return f.enc.Encode(req)
}

// naturalWidth is how wide the menu draws with no label cut short, within reason.
func (c *contextMenu[M]) naturalWidth(th *look.Theme) int {
	w := 16
	for i, it := range c.items {
		lead := 1
		if c.chosen != nil {
			lead = th.Width(look.Chosen(true), look.Text(" "))
		}
		n := lead + th.Width(look.Text(it.Title)) + 1
		if k := c.keys[i]; k != "" {
			n += th.Width(look.Key(k)) + 1
		}
		w = max(w, n)
	}
	for _, head := range c.rules {
		if head != "" {
			w = max(w, th.Width(menuHead(head, c.names[head])...)+4)
		}
	}
	return min(w, 60)
}

// floatRows are the menu's rows width cells wide, as lines draws them, each item plain and under the cursor,
// but for the rules the float's border stands for: the one below the items, and the one above them of a menu
// of one section, which names none.
func (c *contextMenu[M]) floatRows(th *look.Theme, width int) []menuRow {
	sel := c.sel
	defer func() { c.sel = sel }()
	drawn := func(at int) []string {
		c.sel = at
		out, _ := look.Scan(strings.Join(c.lines(th, width), "\n"))
		return strings.Split(out, "\n")
	}
	plain := drawn(-1)
	var rows []menuRow
	line := 0
	for i := range c.items {
		if head, ok := c.rules[i]; ok {
			if i > 0 || head != "" {
				rows = append(rows, menuRow{Plain: plain[line], Item: -1})
			}
			line++
		}
		rows = append(rows, menuRow{Plain: plain[line], Selected: drawn(i)[line], Item: i, Key: c.keys[i]})
		line++
	}
	return rows
}

// menuHost is the program in a sidebar's menu float, see startFloatMenus.
type menuHost struct {
	self term.ID
	enc  *json.Encoder
	req  *menuRequest
	// sel is the row under the cursor.
	sel     int
	focused bool
}

// menuRequestMsg is a menu from the sidebar.
type menuRequestMsg struct{ menuRequest }

// RunMenuHost runs the menu host of the sidebar listening on socket, until the sidebar goes.
func RunMenuHost(ctx context.Context, socket string) error {
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return err
	}
	defer conn.Close()
	m := &menuHost{self: term.Current().Self(), enc: json.NewEncoder(conn)}
	prog := tea.NewProgram(m, tea.WithContext(ctx))
	go func() {
		dec := json.NewDecoder(conn)
		for {
			var r menuRequest
			if err := dec.Decode(&r); err != nil {
				prog.Quit()
				return
			}
			prog.Send(menuRequestMsg{r})
		}
	}()
	_, err = prog.Run()
	return err
}

func (m *menuHost) Init() tea.Cmd { return nil }

func (m *menuHost) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case menuRequestMsg:
		var cmd tea.Cmd
		if m.req != nil {
			// A menu still open is left for this one, unchosen.
			cmd = m.reply(m.req.Seq, -1)
		}
		r := msg.menuRequest
		m.req, m.focused = &r, false
		m.sel = m.next(-1, 1)
		return m, tea.Batch(cmd, m.showCmd(r))
	case tea.FocusMsg:
		m.focused = true
	case tea.BlurMsg:
		// Focus elsewhere, as a click outside the menu gives it, closes the menu.
		if m.req != nil && m.focused {
			return m, m.close(-1)
		}
	case tea.KeyPressMsg:
		if m.req == nil {
			if msg.String() == "esc" {
				return m, m.rehide()
			}
			return m, nil
		}
		switch msg.String() {
		case "esc", "q", "ctrl+c":
			return m, m.close(-1)
		case "up", "k", "ctrl+p":
			m.sel = m.next(m.sel, -1)
		case "down", "j", "ctrl+n", "tab":
			m.sel = m.next(m.sel, 1)
		case "enter", "space":
			return m, m.chooseRow(m.sel)
		default:
			for i, r := range m.req.Rows {
				if r.Item >= 0 && r.Key != "" && r.Key == msg.String() {
					return m, m.chooseRow(i)
				}
			}
		}
	case tea.MouseMotionMsg:
		if m.req != nil && msg.Y >= 0 && msg.Y < len(m.req.Rows) && m.req.Rows[msg.Y].Item >= 0 {
			m.sel = msg.Y
		}
	case tea.MouseClickMsg:
		if m.req == nil {
			return m, m.rehide()
		}
		if msg.Button != tea.MouseLeft {
			return m, m.close(-1)
		}
		if msg.Y >= 0 && msg.Y < len(m.req.Rows) && m.req.Rows[msg.Y].Item >= 0 {
			return m, m.chooseRow(msg.Y)
		}
	}
	return m, nil
}

// next is the item row after row in dir, wrapping, row itself when there is none.
func (m *menuHost) next(row, dir int) int {
	n := len(m.req.Rows)
	for i := 1; i <= n; i++ {
		r := ((row+dir*i)%n + n) % n
		if m.req.Rows[r].Item >= 0 {
			return r
		}
	}
	return row
}

func (m *menuHost) chooseRow(row int) tea.Cmd {
	if row < 0 || row >= len(m.req.Rows) {
		return nil
	}
	return m.close(m.req.Rows[row].Item)
}

// close hides the float, then tells the sidebar what was chosen, so what the item does to the keyboard
// happens after the float has given it back.
func (m *menuHost) close(item int) tea.Cmd {
	seq, self := m.req.Seq, m.self
	m.req = nil
	return tea.Sequence(func() tea.Msg {
		if err := kitty.ShowFloat(self, "hidden=yes", false); err != nil {
			logs.Error("hiding the menu float", err)
		}
		return nil
	}, m.reply(seq, item), checkHidden(self))
}

// checkHidden hides the float self again, once, if kitty did not hide it.
func checkHidden(self term.ID) tea.Cmd {
	return func() tea.Msg {
		hidden, err := kitty.FloatHidden(self)
		if err != nil {
			logs.Error("checking the menu float hid", err)
		}
		if hidden || err != nil {
			return nil
		}
		logs.Error("hiding the menu float", errors.New("kitty still shows it, hiding it again"))
		if err := kitty.ShowFloat(self, "hidden=yes", false); err != nil {
			logs.Error("hiding the menu float again", err)
		}
		return nil
	}
}

// rehide hides the float shown with no menu in it, as kitty has been seen to leave it after hiding it. Showing
// it first makes kitty act on the hide, as it ignores one for a float it already has hidden.
func (m *menuHost) rehide() tea.Cmd {
	self := m.self
	return func() tea.Msg {
		err := kitty.ShowFloat(self, "hidden=no", false)
		if err == nil {
			err = kitty.ShowFloat(self, "hidden=yes", false)
		}
		if err != nil {
			logs.Error("hiding the empty menu float", err)
		}
		return nil
	}
}

func (m *menuHost) reply(seq, item int) tea.Cmd {
	enc := m.enc
	return func() tea.Msg {
		if err := enc.Encode(menuReply{Seq: seq, Chosen: item}); err != nil {
			return tea.QuitMsg{}
		}
		return nil
	}
}

// showCmd moves the float to r's place and size and gives it the keyboard, which shows it.
func (m *menuHost) showCmd(r menuRequest) tea.Cmd {
	self := m.self
	return func() tea.Msg {
		spec := fmt.Sprintf("offset=%d,%d size=%dx%d hidden=no", r.X, r.Y, r.Width, len(r.Rows))
		err := kitty.ShowFloat(self, spec, true)
		logs.Action("showing a menu in its float", time.Unix(0, r.Clicked), err, "rows", len(r.Rows))
		return nil
	}
}

func (m *menuHost) View() tea.View {
	var b strings.Builder
	if m.req != nil {
		for i, r := range m.req.Rows {
			if i > 0 {
				b.WriteByte('\n')
			}
			if i == m.sel && r.Selected != "" {
				b.WriteString(r.Selected)
			} else {
				b.WriteString(r.Plain)
			}
		}
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeAllMotion
	v.ReportFocus = true
	return v
}
