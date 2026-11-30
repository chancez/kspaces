package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/tui/interact"
	"github.com/chancez/kspaces/internal/tui/look"
)

// The forms for another host's copy of a space, see docs/stories.md: creating a worktree there and removing
// one, which the host's server does, with its git and gh. Each is meant for a kitty popup, like the new
// worktree form, and smaller: the copy opens as the host's copies do, with no layout or command offered.

// copyNewForm creates a worktree in host's copy of a space and opens it, a tab each, as the new worktree
// form does here: on a branch to create or check out, from the main worktree's branch or another of the
// host's; on a PR to check out; or on a branch for an issue. The host lists its branches, PRs and issues,
// and looks one up.
type copyNewForm struct {
	th *look.Theme
	// cfg is the config as the space sees it, which is the host's.
	cfg  config.Config
	host string
	// space is the host's copy, its worktrees' sessions named after the host.
	space spaces.Space
	// h is the host's server, which lists, looks up and creates.
	h   spaces.Host
	tab int
	// The branch tab's branch. Typing #N or a PR's URL in it goes to the PR tab, an issue's URL to the
	// Issue tab.
	branch lineField
	// branches are the space's local branches on the host, as it listed them when the form opened, and
	// bases the choice among them of what a new branch starts from, on the branch and Issue tabs.
	branches []string
	bases    choiceFields[string]
	// The PR tab's PR, and the Issue tab's issue and the branch it creates for it, filled in from the issue
	// until typed in: issueFilled is what it was last filled in with.
	prs         *ghPicker[gh.PRView, spaces.PR]
	issues      *ghPicker[gh.IssueView, gh.IssueView]
	issueBranch lineField
	issueFilled string
	// seen is the choice of the tab shown as follow last saw it, so a new one clears the error.
	seen spaces.Ref
	// focus is the index in fields of the field that has focus.
	focus int
	// typed is the branch field as follow last saw it, so it works out what it names only when it changes.
	typed   string
	busy    bool
	err     error
	width   int
	height  int
	zones   map[string][]look.Zone
	buttons controls[*copyNewForm]
	// open opens the copy made, kitty's but in tests.
	open func(wt spaces.Worktree) error
}

type copyCreatedMsg struct{ err error }

// newCopyNewForm is the form for a worktree in space, host's, whose server is h and whose local branches
// there are branches, on the branch tab, the branch filled in with the host's branch prefix.
func newCopyNewForm(cfg config.Config, host string, h spaces.Host, space spaces.Space, branches []string) *copyNewForm {
	th := look.New(true)
	cfg = space.ConfigOf(cfg)
	start := spaces.BranchStart(cfg)
	f := &copyNewForm{th: th, cfg: cfg, host: host, space: space, h: h, branches: branches,
		branch: newLineField(th, "the new branch"), bases: newBaseFieldsOf(th, space, branches),
		prs: newGHPicker(th, hostPRKind(h), space), issues: newGHPicker(th, hostIssueKind(h), space),
		issueBranch: newLineField(th, ""), issueFilled: start, focus: 1}
	f.branch.fill(start)
	f.issueBranch.fill(start)
	f.refocus()
	f.follow()
	return f
}

// hostPRKind is what the PR tab of a copy chooses among: the open PRs as h, the copy's host, lists them,
// each checked out as the host works it out.
func hostPRKind(h spaces.Host) *ghKind[gh.PRView, spaces.PR] {
	k := *prKind
	k.list = h.OpenPRs
	k.open = func(s spaces.Space, v gh.PRView) (spaces.PR, error) {
		return h.LookUpPR(s.Root, spaces.Ref{Arg: strconv.Itoa(v.Number), Number: v.Number}, &v)
	}
	k.resolve = func(s spaces.Space, ref spaces.Ref) (spaces.PR, error) { return h.LookUpPR(s.Root, ref, nil) }
	return &k
}

// hostIssueKind is what the Issue tab of a copy chooses among: the open issues as h, the copy's host,
// lists them.
func hostIssueKind(h spaces.Host) *ghKind[gh.IssueView, gh.IssueView] {
	k := *issueKind
	k.list = h.OpenIssues
	k.resolve = func(s spaces.Space, ref spaces.Ref) (gh.IssueView, error) { return h.LookUpIssue(s.Root, ref) }
	return &k
}

// Init lists the open ones when the form starts on a tab that picks among them, and looks up the one its
// field names.
func (f *copyNewForm) Init() tea.Cmd {
	p := f.shownPicker()
	if p == nil {
		return textinput.Blink
	}
	return tea.Batch(textinput.Blink, p.listOpen(), p.lookUp())
}

// shownPicker is the field of the tab shown that picks a PR or an issue, nil for the branch tab.
func (f *copyNewForm) shownPicker() tabPicker {
	switch f.tab {
	case tabPR:
		return f.prs
	case tabIssue:
		return f.issues
	}
	return nil
}

// fields are the form's fields in order: the tab strip, nil; the branch, the PR, or the issue and the
// branch for it; the base, nil, when there is a choice of one.
func (f *copyNewForm) fields() []field {
	out := []field{nil}
	switch f.tab {
	case tabPR:
		return append(out, f.prs.input())
	case tabIssue:
		out = append(out, f.issues.input(), &f.issueBranch)
	default:
		out = append(out, &f.branch)
	}
	if f.bases.picks() {
		out = append(out, nil)
	}
	return out
}

// focused is the field typing goes to, nil for a choice.
func (f *copyNewForm) focused() field {
	fields := f.fields()
	return fields[min(f.focus, len(fields)-1)]
}

// onTabs, onPicker and onBase say whether the tab strip, the field of a tab that picks, or the choice of
// base has focus.
func (f *copyNewForm) onTabs() bool   { return f.focus == 0 }
func (f *copyNewForm) onPicker() bool { return f.shownPicker() != nil && f.focus == 1 }
func (f *copyNewForm) onBase() bool {
	return f.tab != tabPR && f.bases.picks() && f.focus == len(f.fields())-1
}

// refocus gives the field focus has the cursor, and takes it from every other, the other tabs' too.
func (f *copyNewForm) refocus() tea.Cmd {
	for _, in := range []*lineField{&f.branch, &f.prs.field, &f.issues.field, &f.issueBranch} {
		in.Blur()
	}
	return moveFocus(f.fields(), &f.focus, 0)
}

func (f *copyNewForm) nextField() tea.Cmd { return moveFocus(f.fields(), &f.focus, 1) }
func (f *copyNewForm) prevField() tea.Cmd { return moveFocus(f.fields(), &f.focus, -1) }

// showTab shows tab, focus on field at, and lists the open ones the first time it is a tab that picks.
func (f *copyNewForm) showTab(tab, at int) tea.Cmd {
	f.tab, f.focus, f.err = tab, at, nil
	cmd := tea.Batch(f.refocus(), f.follow())
	if p := f.shownPicker(); p != nil {
		return tea.Batch(cmd, p.listOpen())
	}
	return cmd
}

// cycleBase chooses the next base, or the one before, and focuses the choice.
func (f *copyNewForm) cycleBase(delta int) tea.Cmd {
	f.bases.cycle(delta)
	f.focus = len(f.fields()) - 1
	return tea.Batch(f.follow(), moveFocus(f.fields(), &f.focus, 0))
}

// cycleChoice changes the choice that has focus: the tab shown or the base.
func (f *copyNewForm) cycleChoice(delta int) tea.Cmd {
	if f.onTabs() {
		return f.showTab((f.tab+delta+len(tabNames))%len(tabNames), 0)
	}
	return f.cycleBase(delta)
}

// movePick highlights the open one delta rows from the one highlighted, and chooses it.
func (f *copyNewForm) movePick(delta int) tea.Cmd {
	return tea.Batch(f.shownPicker().move(delta), f.follow())
}

// confirmPick chooses the open one of row i below the picker's field and moves on to the field below.
func (f *copyNewForm) confirmPick(i int) tea.Cmd {
	cmd := f.shownPicker().confirm(i)
	f.focus = 2
	return tea.Batch(cmd, f.follow(), f.refocus())
}

// base is the branch a new branch starts from, empty for what the main worktree has checked out.
func (f *copyNewForm) base() string {
	if f.tab == tabPR {
		return ""
	}
	b, _ := f.bases.chosen()
	return b
}

// plan is the branch the form would create or check out now, empty for none yet: a PR's once looked up.
func (f *copyNewForm) plan() string {
	switch f.tab {
	case tabPR:
		if l, ok := f.prs.lookup(); ok && l.done && l.err == nil {
			return l.found.Branch
		}
		return ""
	case tabIssue:
		if f.issues.chosen.Number == 0 {
			return ""
		}
		return strings.TrimSpace(f.issueBranch.Value())
	}
	return strings.TrimSpace(f.branch.Value())
}

// ready says whether there is something to create: a branch's name, a PR chosen, or an issue chosen and a
// branch for it.
func (f *copyNewForm) ready() bool {
	switch f.tab {
	case tabPR:
		return f.prs.chosen.Number != 0
	case tabIssue:
		return f.issues.chosen.Number != 0 && named(f.plan())
	}
	return named(f.plan()) && f.plan() != spaces.BranchStart(f.cfg)
}

// named says whether branch is a branch's name, not empty nor a prefix alone.
func named(branch string) bool { return branch != "" && !strings.HasSuffix(branch, "/") }

// create has the host create the worktree, then opens it, as the host names its session, after the host.
// A PR or an issue not looked up yet, or whose lookup failed, is looked up first.
func (f *copyNewForm) create() tea.Cmd {
	f.busy, f.err = true, nil
	h, open, host, root := f.h, f.open, f.host, f.space.Root
	opened := func(wt spaces.Worktree, err error) tea.Msg {
		if err != nil {
			return copyCreatedMsg{err}
		}
		wt.Host, wt.Session = host, spaces.CopyName(host, wt.Session)
		return copyCreatedMsg{open(wt)}
	}
	switch f.tab {
	case tabPR:
		l, _ := f.prs.lookup()
		ref := f.prs.chosen
		return func() tea.Msg {
			pr, err := l.found, l.err
			if !l.done || err != nil {
				pr, err = h.LookUpPR(root, ref, nil)
			}
			if err != nil {
				return copyCreatedMsg{err}
			}
			return opened(h.NewPRWorktree(root, pr))
		}
	case tabIssue:
		l, _ := f.issues.lookup()
		ref, branch, base := f.issues.chosen, f.plan(), f.base()
		return func() tea.Msg {
			// Recording an issue gh does not know would leave {issue} naming nothing.
			if !l.done || l.err != nil {
				if _, err := h.LookUpIssue(root, ref); err != nil {
					return copyCreatedMsg{err}
				}
			}
			return opened(h.NewIssueWorktree(root, ref.Number, branch, base))
		}
	}
	branch, base := f.plan(), f.base()
	return func() tea.Msg { return opened(h.NewWorktree(root, branch, base)) }
}

func (f *copyNewForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// While the list of bases is open, keys and the mouse are its.
	if isInput(msg) && f.bases.listOpen() {
		cmd, picked := f.bases.updateList(msg, f.zones)
		if picked {
			return f, tea.Batch(cmd, f.cycleBase(0))
		}
		return f, cmd
	}
	for _, p := range []tabPicker{f.prs, f.issues} {
		if cmd, ok := p.update(msg); ok {
			return f, tea.Batch(cmd, f.follow())
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width, f.height = msg.Width, msg.Height
		for _, in := range []*lineField{&f.branch, &f.prs.field, &f.issues.field, &f.issueBranch} {
			in.SetWidth(max(f.width-4-labelWidth-1, 1))
		}
		return f, nil
	case copyCreatedMsg:
		f.busy, f.err = false, msg.err
		if msg.err == nil {
			return f, tea.Quit
		}
		return f, nil
	case tea.KeyPressMsg:
		on := f.focused()
		msg = formKey(f.th, on, msg)
		if keptBy(on, msg) {
			break
		}
		// up and down go through the open ones a picker's field matches, rather than the fields.
		if f.onPicker() && f.shownPicker().matched() > 1 {
			switch msg.Code {
			case tea.KeyUp:
				return f, f.movePick(-1)
			case tea.KeyDown:
				return f, f.movePick(1)
			}
		}
		if cmd, ok := runOn(f, msg, theCopyNewForm.Target(copyNewSubject{})); ok {
			return f, cmd
		}
	case tea.MouseClickMsg:
		if cmd, ok := f.buttons.click(f, f.zones, msg); ok {
			return f, cmd
		}
		for i := range tabNames {
			if clickedChoice(f.zones, fmt.Sprintf(tabZone, i), msg) {
				return f, f.showTab(i, 0)
			}
		}
		if f.onPicker() {
			for i := range f.shownPicker().matched() {
				if clickedChoice(f.zones, fmt.Sprintf(pickRowZone, i), msg) {
					return f, f.confirmPick(i)
				}
			}
		}
		if f.tab != tabPR && f.bases.picks() && clickedChoice(f.zones, baseZone, msg) {
			f.bases.openList()
			return f, f.cycleBase(0)
		}
		if i, ok := clickedField(f.fields(), f.zones, msg); ok {
			f.focus = i
			return f, moveFocus(f.fields(), &f.focus, 0)
		}
	}
	in := f.focused()
	if f.busy || in == nil {
		return f, nil
	}
	return f, tea.Batch(in.update(msg), f.follow())
}

// follow works out what the branch field names, going to the PR tab for a PR and the Issue tab for an
// issue, as the new worktree form does, and what the pickers' fields do, choosing what they name; and fills
// the issue's branch in again while left as it was.
func (f *copyNewForm) follow() tea.Cmd {
	var cmds []tea.Cmd
	if typed := f.branch.Value(); typed != f.typed {
		f.typed = typed
		start := spaces.BranchStart(f.cfg)
		rest := strings.TrimPrefix(strings.TrimSpace(typed), start)
		switch number, hash := strings.CutPrefix(rest, "#"); {
		case hash || spaces.IsPRURL(rest):
			if hash {
				rest = number
			}
			f.branch.fill(start)
			f.typed = f.branch.Value()
			f.prs.field.fill(rest)
			cmds = append(cmds, f.showTab(tabPR, 1))
		case spaces.IsIssueURL(rest):
			f.branch.fill(start)
			f.typed = f.branch.Value()
			f.issues.field.fill(rest)
			cmds = append(cmds, f.showTab(tabIssue, 1))
		}
	}
	cmds = append(cmds, f.prs.refollow(), f.issues.refollow())
	if p := f.shownPicker(); p != nil && p.choice() != f.seen {
		f.seen, f.err = p.choice(), nil
	}
	if f.issueBranch.Value() == f.issueFilled {
		want := spaces.BranchStart(f.cfg)
		if n := f.issues.chosen.Number; n != 0 {
			want = spaces.IssueBranch(f.cfg, n, f.issues.title())
		}
		f.issueBranch.fill(want)
		f.issueFilled = want
	}
	return tea.Batch(cmds...)
}

func (f *copyNewForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.Cursor = fieldCursor(f.focused(), zones)
	return v
}

func (f *copyNewForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	muted := func(s string) string { return line(th.Cut(width, look.Muted(s))...) }
	lines := []string{line(th.Cut(width, look.Heading("New worktree in "+f.space.Name+" on "+f.host))...), ""}
	lines = append(lines, drawTabStrip(th, f.tab, f.onTabs(), width), "")
	if p := f.shownPicker(); p != nil {
		lines = append(lines, p.lines(th, f.onPicker(), width)...)
	} else {
		lines = append(lines, fieldLines(th, "branch", &f.branch, width)...)
	}
	if f.tab == tabIssue {
		lines = append(lines, fieldLines(th, "branch", &f.issueBranch, width)...)
	}
	baseAt := len(lines)
	if f.tab != tabPR {
		lines = append(lines, f.bases.lines(f.onBase(), width)...)
	}
	lines = append(lines, "")
	failed := f.err
	branch := f.plan()
	if p := f.shownPicker(); p != nil {
		says, err := p.status(muted)
		lines = append(lines, says...)
		if failed == nil {
			failed = err
		}
	}
	switch l, ok := f.prs.lookup(); {
	case f.tab == tabPR && ok && l.done && l.err == nil:
		lines = append(lines, muted(prDoes(l.found)))
	case f.tab == tabBranch && !named(branch):
		lines = append(lines, muted("Name the branch to create or check out, or # for a PR"))
	case f.tab != tabPR && named(branch):
		lines = append(lines, muted(f.branchDoes(branch)))
	}
	if named(branch) && f.ready() {
		dir := spaces.WorktreeDir(f.cfg, f.space.Root, branch, "")
		lines = append(lines, muted("Puts it in "+dir+" on "+f.host+", and opens it"))
	}
	lines = append(lines, "")
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy("Creating on "+f.host+"...")), "")
	case failed != nil:
		for _, row := range look.Error(failed.Error()).Wrapped(width) {
			lines = append(lines, line(row))
		}
		lines = append(lines, "")
	}
	f.buttons = controls[*copyNewForm]{}
	if f.bases.listOpen() {
		lines = f.bases.drawList(lines, baseAt, width, f.height)
		return boxed(append(lines, line(listHints()...)))
	}
	buttons := f.buttons.draw(f, theCopyNewForm.Target(copyNewSubject{}),
		control{action: actCopyCreate, label: "Create", off: !f.ready()},
		control{action: actCopyNewCancel, label: "Cancel"})
	buttons = append(buttons, look.Text("  "), look.Key("tab"), look.KeyDesc(" next field"))
	switch {
	case f.onTabs():
		buttons = append(buttons, look.Text("  "), look.Key("left/right"), look.KeyDesc(" tab"))
	case f.onPicker() && f.shownPicker().matched() > 1:
		buttons = append(buttons, look.Text("  "), look.Key("up/down"), look.KeyDesc(" "+f.shownPicker().name()))
	case f.onBase():
		buttons = append(buttons, choiceHints("base")...)
	}
	return boxed(append(lines, line(buttons...)))
}

// branchDoes is what creating the worktree does with branch, a branch's name, on the host.
func (f *copyNewForm) branchDoes(branch string) string {
	switch base := f.base(); {
	case slices.Contains(f.branches, branch):
		return "Checks out the existing branch " + branch
	case base != "":
		return "Creates " + branch + " from " + base
	case len(f.space.Worktrees) > 0 && f.space.Worktrees[0].Branch != "":
		return "Creates " + branch + " from " + f.space.Worktrees[0].Branch
	}
	return "Creates " + branch
}

// startFrom starts the choice of base on base, one of the host's local branches, when not empty.
func (f *copyNewForm) startFrom(base string) error {
	if base == "" {
		return nil
	}
	f.bases.choose(base)
	if _, ok := f.bases.chosen(); !ok && base != f.bases.none.name {
		return fmt.Errorf("%s is not a local branch of %s on %s", base, f.space.Name, f.host)
	}
	f.follow()
	return nil
}

// startCopyOn starts f on tab, whose field is p's, filled in with arg, a number or URL of what p picks,
// when not empty.
func startCopyOn[V, L any](f *copyNewForm, tab int, p *ghPicker[V, L], arg string) error {
	if arg != "" {
		if _, ok := p.kind.parse(arg); !ok {
			return fmt.Errorf("%s is not %s's number or URL", arg, p.kind.one)
		}
		p.field.fill(arg)
	}
	f.tab, f.focus = tab, 1
	f.refocus()
	f.follow()
	return nil
}

// RunNewCopyWorktree runs the form that creates a worktree in host's copy of the space query names, its
// root or name there, meant for a kitty popup, asking host's server for the space as it has it and its
// branches. The form starts on the tab from says, on arg, a PR's or an issue's number or URL, when not
// empty, and a new branch's base on base when not empty.
func RunNewCopyWorktree(ctx context.Context, cfg config.Config, host, query string, from spaces.From, arg, base string) error {
	h, hangUp, err := spaces.HostOf(cfg, host)
	if err != nil {
		return err
	}
	defer hangUp()
	space, err := copySpace(h, host, query)
	if err != nil {
		return err
	}
	// The form goes on without them, as the new worktree form does when git cannot list them.
	branches, err := h.Branches(space.Root)
	if err != nil {
		logs.Error("listing the branches of "+space.Name+" on "+host, err)
	}
	f := newCopyNewForm(cfg, host, h, space, branches)
	f.open = func(wt spaces.Worktree) error { return spaces.OpenFromOverlay(cfg, wt, spaces.OpenOptions{}) }
	err = f.startFrom(base)
	switch {
	case err != nil:
	case from == spaces.FromPR:
		err = startCopyOn(f, tabPR, f.prs, arg)
	case from == spaces.FromIssue:
		err = startCopyOn(f, tabIssue, f.issues, arg)
	}
	if err != nil {
		return err
	}
	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the new worktree form: %w", err)
	}
	return nil
}

// NewCopyWorktreeNow creates the worktree n says, its Branch, Base, PR and Issue alone, in host's copy of
// the space query names, its root or name there, without the form, and is it, its session named as the
// host's copies are. A branch is after the space's branch prefix unless it starts with it; with an issue, an
// empty one is the branch named after the issue.
func NewCopyWorktreeNow(cfg config.Config, host, query string, n NewWorktree) (spaces.Worktree, error) {
	branch := strings.TrimSpace(n.Branch)
	switch {
	case n.PR != "" && n.Issue != "":
		return spaces.Worktree{}, fmt.Errorf("give a PR or an issue, not both")
	case branch == "" && n.PR == "" && n.Issue == "":
		return spaces.Worktree{}, fmt.Errorf("give a branch, a PR or an issue")
	}
	h, hangUp, err := spaces.HostOf(cfg, host)
	if err != nil {
		return spaces.Worktree{}, err
	}
	defer hangUp()
	space, err := copySpace(h, host, query)
	if err != nil {
		return spaces.Worktree{}, err
	}
	cfg = space.ConfigOf(cfg)
	prefixed := func(branch string) string {
		if start := spaces.BranchStart(cfg); !strings.HasPrefix(branch, start) {
			return start + branch
		}
		return branch
	}
	var wt spaces.Worktree
	switch {
	case n.PR != "":
		ref, ok := spaces.ParsePRRef(n.PR)
		if !ok {
			return spaces.Worktree{}, fmt.Errorf("%q is not a PR's number or URL", n.PR)
		}
		pr, err := h.LookUpPR(space.Root, ref, nil)
		if err != nil {
			return spaces.Worktree{}, err
		}
		if wt, err = h.NewPRWorktree(space.Root, pr); err != nil {
			return spaces.Worktree{}, err
		}
	case n.Issue != "":
		ref, ok := spaces.ParseIssueRef(n.Issue)
		if !ok {
			return spaces.Worktree{}, fmt.Errorf("%q is not an issue's number or URL", n.Issue)
		}
		issue, err := h.LookUpIssue(space.Root, ref)
		if err != nil {
			return spaces.Worktree{}, err
		}
		if branch == "" {
			branch = spaces.IssueBranch(cfg, issue.Number, issue.Title)
		}
		if wt, err = h.NewIssueWorktree(space.Root, issue.Number, prefixed(branch), n.Base); err != nil {
			return spaces.Worktree{}, err
		}
	default:
		wt, err = h.NewWorktree(space.Root, prefixed(branch), n.Base)
	}
	if err != nil {
		return spaces.Worktree{}, err
	}
	wt.Host, wt.Session = host, spaces.CopyName(host, wt.Session)
	return wt, nil
}

// copySpace is host's copy of the space query names, its root or name there, as h, its server, has it.
func copySpace(h spaces.Host, host, query string) (spaces.Space, error) {
	hd, err := h.Load(false)
	if err != nil {
		return spaces.Space{}, fmt.Errorf("asking %s: %w", host, err)
	}
	views, _ := spaces.RemoteViewsOf(map[string]spaces.RemoteHost{host: {Data: &hd}})
	for _, s := range views[host].Spaces {
		if s.Root == query || s.Name == query {
			return s, nil
		}
	}
	return spaces.Space{}, fmt.Errorf("%s has no space %s", host, query)
}

// copyRemoveForm removes host's worktree, wt, a copy, once confirmed: its kitty session here first, with
// the provider's sessions its windows show, then the worktree, on the host, with the provider's sessions
// there tagged with it, and its branch if asked.
type copyRemoveForm struct {
	th   *look.Theme
	cfg  config.Config
	host string
	wt   spaces.Worktree
	// changes are the files the worktree has not committed, as the host last said, -1 for not known.
	changes int
	busy    bool
	err     error
	width   int
	zones   map[string][]look.Zone
	buttons controls[*copyRemoveForm]
	// end ends the copy's kitty session here, and remove removes the worktree on the host, kitty's and the
	// host's but in tests.
	end    func(session string) error
	remove func(path string, opts spaces.RemoveOptions) error
}

type copyRemovedMsg struct{ err error }

func (f *copyRemoveForm) Init() tea.Cmd { return nil }

// removeWith removes the worktree as opts says.
func (f *copyRemoveForm) removeWith(opts spaces.RemoveOptions) tea.Cmd {
	f.busy, f.err = true, nil
	end, remove, wt := f.end, f.remove, f.wt
	return func() tea.Msg {
		if err := end(wt.Session); err != nil {
			return copyRemovedMsg{err}
		}
		return copyRemovedMsg{remove(wt.Path, opts)}
	}
}

func (f *copyRemoveForm) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		f.width = msg.Width
	case copyRemovedMsg:
		f.busy, f.err = false, msg.err
		if msg.err == nil {
			return f, tea.Quit
		}
	case tea.KeyPressMsg:
		if cmd, ok := runOn(f, msg, theCopyRemoveForm.Target(copyRemoveSubject{})); ok {
			return f, cmd
		}
	case tea.MouseClickMsg:
		if cmd, ok := f.buttons.click(f, f.zones, msg); ok {
			return f, cmd
		}
	}
	return f, nil
}

func (f *copyRemoveForm) View() tea.View {
	frame, zones := look.Scan(f.render())
	f.zones = zones
	v := tea.NewView(frame)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}

func (f *copyRemoveForm) render() string {
	th, width := f.th, max(f.width-4, 20)
	line := func(spans ...look.Span) string { return th.Render(look.Plain, spans...) }
	_, session := spaces.SplitCopy(f.wt.Session)
	lines := []string{line(th.Cut(width, look.Heading("Remove "+session+" on "+f.host))...), ""}
	says := fmt.Sprintf("Closes %s here, then removes %s on %s, ending the sessions there tagged with it.", f.wt.Session, f.wt.Path, f.host)
	for _, row := range look.Text(says).Wrapped(width) {
		lines = append(lines, line(row))
	}
	if f.wt.Branch != "" {
		lines = append(lines, line(th.Cut(width, look.Muted("branch "+f.wt.Branch))...))
	}
	if f.changes > 0 {
		lines = append(lines, line(th.Cut(width, look.Error(fmt.Sprintf("%d files not committed, which only Force remove loses", f.changes)))...))
	}
	lines = append(lines, "")
	switch {
	case f.busy:
		lines = append(lines, line(look.Busy("Removing on "+f.host+"...")), "")
	case f.err != nil:
		for _, l := range strings.Split(f.err.Error(), "\n") {
			for _, row := range look.Error(l).Wrapped(width) {
				lines = append(lines, line(row))
			}
		}
		lines = append(lines, "")
	}
	f.buttons = controls[*copyRemoveForm]{}
	lines = append(lines, line(f.buttons.draw(f, theCopyRemoveForm.Target(copyRemoveSubject{}),
		control{action: actCopyRemove, label: "Remove", off: f.changes > 0},
		control{action: actCopyRemoveBranch, label: "Remove and delete branch", off: f.changes > 0},
		control{action: actCopyForceRemove, label: "Force remove", danger: true},
		control{action: actCopyRemoveCancel, label: "Cancel"})...))
	return boxed(lines)
}

// RunRemoveCopyWorktree runs the form that removes host's worktree query names, see copyWorktree, meant
// for a kitty popup.
func RunRemoveCopyWorktree(ctx context.Context, cfg config.Config, host, query string) error {
	h, hangUp, err := spaces.HostOf(cfg, host)
	if err != nil {
		return err
	}
	defer hangUp()
	wt, changes, err := copyWorktree(h, host, query)
	if err != nil {
		return err
	}
	f := &copyRemoveForm{th: look.New(true), cfg: cfg, host: host, wt: wt, changes: changes,
		end:    func(session string) error { return spaces.EndSession(cfg, session) },
		remove: h.RemoveWorktree}
	if err := runPopup(ctx, f); err != nil {
		return fmt.Errorf("running the remove worktree form: %w", err)
	}
	return nil
}

// RemoveCopyWorktreeNow removes host's worktree query names, see copyWorktree, without the form, as the
// form does: its kitty session here first, then the worktree on the host, as opts says.
func RemoveCopyWorktreeNow(cfg config.Config, host, query string, opts spaces.RemoveOptions) error {
	h, hangUp, err := spaces.HostOf(cfg, host)
	if err != nil {
		return err
	}
	defer hangUp()
	wt, _, err := copyWorktree(h, host, query)
	if err != nil {
		return err
	}
	if err := spaces.EndSession(cfg, wt.Session); err != nil {
		return err
	}
	return h.RemoveWorktree(wt.Path, opts)
}

// copyWorktree is the linked worktree of host, h, at the path query there, or whose session there query
// is, and the files it has not committed, as the host last said, -1 for not known.
func copyWorktree(h spaces.Host, host, query string) (spaces.Worktree, int, error) {
	hd, err := h.Load(false)
	if err != nil {
		return spaces.Worktree{}, 0, fmt.Errorf("asking %s: %w", host, err)
	}
	views, git := spaces.RemoteViewsOf(map[string]spaces.RemoteHost{host: {Data: &hd}})
	s, wt, err := copyIn(views[host], host, query)
	if err != nil {
		return spaces.Worktree{}, 0, err
	}
	if wt.Path == s.Worktrees[0].Path {
		return spaces.Worktree{}, 0, fmt.Errorf("%s is the main worktree of %s on %s, which cannot be removed", wt.Path, s.Name, host)
	}
	changes := -1
	if st := git[spaces.GitKey(wt)].Status; st != nil {
		changes = st.Changes
	}
	return wt, changes, nil
}

// findCopy is the worktree of host, h, at the path query there, or whose session there query is, the main
// one too, and its space.
func findCopy(h spaces.Host, host, query string) (spaces.Space, spaces.Worktree, error) {
	hd, err := h.Load(false)
	if err != nil {
		return spaces.Space{}, spaces.Worktree{}, fmt.Errorf("asking %s: %w", host, err)
	}
	views, _ := spaces.RemoteViewsOf(map[string]spaces.RemoteHost{host: {Data: &hd}})
	return copyIn(views[host], host, query)
}

// copyIn is the worktree of v, host's view, at the path query there, or whose session there query is, and
// its space.
func copyIn(v spaces.RemoteView, host, query string) (spaces.Space, spaces.Worktree, error) {
	for _, s := range v.Spaces {
		for _, wt := range s.Worktrees {
			if wt.Path == query || wt.Session == spaces.CopyName(host, query) {
				return s, wt, nil
			}
		}
	}
	return spaces.Space{}, spaces.Worktree{}, fmt.Errorf("%s has no worktree %s", host, query)
}

// copyNewSubject is the new worktree form of another host's copy, and copyRemoveSubject its remove form.
type copyNewSubject struct{}

type copyRemoveSubject struct{}

// The copies' forms' actions.
var (
	actCopyCreate = &interact.Action[*copyNewForm, copyNewSubject]{
		Title:   "create",
		Applies: func(f *copyNewForm, _ copyNewSubject) bool { return !f.busy && f.ready() },
		Run:     cmd[*copyNewForm, copyNewSubject]((*copyNewForm).create),
	}
	actCopyNewCancel = quit[*copyNewForm, copyNewSubject]()
	// On a choice, the tab strip or the base, only, so left and right move the cursor in a text field.
	actCopyNewNextChoice = &interact.Action[*copyNewForm, copyNewSubject]{
		Title:   "next choice",
		Applies: func(f *copyNewForm, _ copyNewSubject) bool { return !f.busy && (f.onTabs() || f.onBase()) },
		Run:     func(f *copyNewForm, _ copyNewSubject) tea.Cmd { return f.cycleChoice(1) },
	}
	actCopyNewPrevChoice = &interact.Action[*copyNewForm, copyNewSubject]{
		Title:   "previous choice",
		Applies: func(f *copyNewForm, _ copyNewSubject) bool { return !f.busy && (f.onTabs() || f.onBase()) },
		Run:     func(f *copyNewForm, _ copyNewSubject) tea.Cmd { return f.cycleChoice(-1) },
	}
	actCopyNewList = &interact.Action[*copyNewForm, copyNewSubject]{
		Title:   "list",
		Applies: func(f *copyNewForm, _ copyNewSubject) bool { return !f.busy && f.onBase() },
		Run:     do[*copyNewForm, copyNewSubject](func(f *copyNewForm) { f.bases.openList() }),
	}
	actCopyNewNextField = &interact.Action[*copyNewForm, copyNewSubject]{
		Title: "next field",
		Run:   cmd[*copyNewForm, copyNewSubject]((*copyNewForm).nextField),
	}
	actCopyNewPrevField = &interact.Action[*copyNewForm, copyNewSubject]{
		Title: "previous field",
		Run:   cmd[*copyNewForm, copyNewSubject]((*copyNewForm).prevField),
	}
	actCopyRemove = &interact.Action[*copyRemoveForm, copyRemoveSubject]{
		Title:   "remove",
		Applies: func(f *copyRemoveForm, _ copyRemoveSubject) bool { return !f.busy && f.changes <= 0 },
		Run: func(f *copyRemoveForm, _ copyRemoveSubject) tea.Cmd {
			return f.removeWith(spaces.RemoveOptions{})
		},
	}
	actCopyRemoveBranch = &interact.Action[*copyRemoveForm, copyRemoveSubject]{
		Title: "remove and delete branch",
		Applies: func(f *copyRemoveForm, _ copyRemoveSubject) bool {
			return !f.busy && f.changes <= 0 && f.wt.Branch != ""
		},
		Run: func(f *copyRemoveForm, _ copyRemoveSubject) tea.Cmd {
			return f.removeWith(spaces.RemoveOptions{DeleteBranch: true})
		},
	}
	actCopyForceRemove = &interact.Action[*copyRemoveForm, copyRemoveSubject]{
		Title:   "force remove",
		Applies: func(f *copyRemoveForm, _ copyRemoveSubject) bool { return !f.busy },
		Run: func(f *copyRemoveForm, _ copyRemoveSubject) tea.Cmd {
			return f.removeWith(spaces.RemoveOptions{Force: true})
		},
	}
	actCopyRemoveCancel = &interact.Action[*copyRemoveForm, copyRemoveSubject]{
		Title:   "cancel",
		Applies: func(f *copyRemoveForm, _ copyRemoveSubject) bool { return !f.busy },
		Run:     func(*copyRemoveForm, copyRemoveSubject) tea.Cmd { return tea.Quit },
	}
	actCopyRemoveQuit = quit[*copyRemoveForm, copyRemoveSubject]()
)

var (
	theCopyNewForm    *interact.Place[*copyNewForm, copyNewSubject]
	theCopyRemoveForm *interact.Place[*copyRemoveForm, copyRemoveSubject]
)

func init() {
	newKind := interact.NewKind(func(copyNewSubject) string { return "New worktree" },
		actCopyNewNextField, actCopyNewPrevField, actCopyNewNextChoice, actCopyNewPrevChoice, actCopyNewList, actCopyCreate, actCopyNewCancel)
	newKind.Bind(actCopyNewNextField, "tab", "next field", "tab", "down")
	newKind.Bind(actCopyNewPrevField, "shift+tab", "previous field", "shift+tab", "up")
	newKind.Bind(actCopyNewNextChoice, "left/right", "choose", "right", "l")
	newKind.Bind(actCopyNewPrevChoice, "", "", "left", "h")
	newKind.Bind(actCopyNewList, "space", "list", "space")
	newKind.Bind(actCopyCreate, "enter", "create", "enter")
	newKind.Bind(actCopyNewCancel, "esc", "cancel", "esc", "ctrl+c")
	theCopyNewForm = interact.List(newKind)

	removeKind := interact.NewKind(func(copyRemoveSubject) string { return "Remove worktree" },
		actCopyRemove, actCopyRemoveBranch, actCopyForceRemove, actCopyRemoveCancel, actCopyRemoveQuit)
	removeKind.Bind(actCopyRemove, "y/enter", "remove", "y", "enter")
	removeKind.Bind(actCopyRemoveBranch, "d", "remove and delete the branch", "d")
	removeKind.Bind(actCopyForceRemove, "f", "remove, losing changes", "f")
	removeKind.Bind(actCopyRemoveCancel, "n/esc", "cancel", "n", "esc")
	removeKind.Bind(actCopyRemoveQuit, "ctrl+c", "quit", "ctrl+c")
	theCopyRemoveForm = interact.List(removeKind)
}

func (f *copyNewForm) theme() *look.Theme    { return f.th }
func (f *copyRemoveForm) theme() *look.Theme { return f.th }
func (f *copyNewForm) working() bool         { return f.busy }
func (f *copyRemoveForm) working() bool      { return f.busy }
func (f *copyNewForm) failed() bool          { return f.err != nil }
func (f *copyRemoveForm) failed() bool       { return f.err != nil }

func (f *copyNewForm) keys() ([]interact.Section, bool) {
	return interact.Help(f, theCopyNewForm.Target(copyNewSubject{})), f.focused() != nil || f.bases.listOpen()
}

func (f *copyRemoveForm) keys() ([]interact.Section, bool) {
	return interact.Help(f, theCopyRemoveForm.Target(copyRemoveSubject{})), false
}
