package look

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/chancez/kspaces/internal/gh"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/status"
)

// Constructors for each kind of value kspaces draws. Each takes the value itself, so the element and the
// format come from its type.

// A marker is the icon at the start of a row. kitty draws a Nerd Font symbol over two cells when a space
// follows it, so each is followed by two spaces: one it draws over and one to keep it off the text.
func marker(el element, g Glyph) []Span {
	return []Span{glyph(el, g, false), sp(el, "  ")}
}

// NoMarker is as wide as a marker, for a row without one.
func NoMarker() Span { return sp(elDefault, "   ") }

// StateMarker is the marker of a program status state.
func StateMarker(state string) []Span {
	el, g := stateLook(state)
	return marker(el, g)
}

func stateLook(state string) (element, Glyph) {
	switch state {
	case "blocked":
		return elStateBlocked, GlyphBlocked
	case "error":
		return elStateError, GlyphError
	case "done":
		return elStateDone, GlyphDone
	case "idle":
		return elStateIdle, GlyphIdle
	}
	return elStateWorking, GlyphWorking
}

// CurrentMarker marks the session of the sidebar's own tab.
func CurrentMarker() []Span { return marker(elSession, GlyphCurrent) }

// SessionMarker marks a session with windows open.
func SessionMarker() []Span { return marker(elSession, GlyphSession) }

// BrokenMarker marks a space whose worktrees could not be listed.
func BrokenMarker() []Span { return marker(elBroken, GlyphBroken) }

// GoneMarker marks a missing worktree, one whose directory is gone: in the attention color while its
// session still has windows, so it does not read as finished, else muted, as the rest of its row.
func GoneMarker(open bool) []Span {
	if open {
		return marker(elGone, GlyphGone)
	}
	return marker(elMuted, GlyphGone)
}

// SuspendedMarker marks a suspended session, muted as the rest of its row, which has no windows.
func SuspendedMarker() []Span { return marker(elMuted, GlyphSuspended) }

// ElsewhereMarker marks a session the other terminal has, muted as a row with no windows here.
func ElsewhereMarker() []Span { return marker(elMuted, GlyphElsewhere) }

// RunningMarker marks a session with no windows whose provider sessions still run: closed here, its work
// going on.
func RunningMarker() []Span { return marker(elMuted, GlyphRunning) }

// KeepingMarker marks a session being suspended, the suspended marker dimmed, or with suspending false,
// being closed, the working marker dimmed: its windows may still be open, and what ran in them is on its
// way to being kept.
func KeepingMarker(suspending bool) []Span {
	if suspending {
		return DimIf(true, SuspendedMarker()...)
	}
	return DimIf(true, marker(elMuted, GlyphWorking)...)
}

// OpeningMarker marks a session the sidebar is opening, in the busy color, until its windows are listed.
func OpeningMarker() []Span { return marker(elBusy, GlyphWorking) }

// PendingMarker marks a worktree being created, or with removing, removed, in the busy color: it cannot be
// opened until it is done.
func PendingMarker(removing bool) []Span {
	if removing {
		return marker(elBusy, GlyphRemoving)
	}
	return marker(elBusy, GlyphCreating)
}

// Caret heads a space with linked worktrees: pointing down while they are shown, right when folded.
func Caret(folded bool) []Span {
	g := GlyphOpen
	if folded {
		g = GlyphFolded
	}
	return []Span{glyph(elCaret, g, false), sp(elCaret, " ")}
}

// NoCaret is as wide as a caret, for a row without one, and indents linked worktrees under their space.
func NoCaret() Span { return sp(elCaret, "  ") }

// CurrentEdge marks the sidebar's own session's row in its first cell, where a caret goes, as wide as one
// with the space after it.
func CurrentEdge() []Span { return []Span{glyph(elCurrent, GlyphCurrentEdge, false), sp(elCaret, " ")} }

// CurrentCaret is Caret on the sidebar's own session's row, in the accent as CurrentEdge, which the caret
// is in the place of.
func CurrentCaret(folded bool) []Span {
	c := Caret(folded)
	c[0].el = elCurrent
	return c
}

// Tick is how far a row of the spaces list is ticked in the select mode: a space's row and a group's
// header stand for several rows, and are partly ticked when only some of them are.
type Tick int

const (
	Unticked Tick = iota
	PartlyTicked
	Ticked
)

// Box is a box to tick, the select mode's on a row of the spaces list and a form's alike: muted while
// unticked, so the names stay what the eye goes to, and in the accent once ticked. One that cannot be
// ticked now, off, is greyed whatever it says.
func Box(t Tick, off bool) []Span {
	switch {
	case off:
		return []Span{glyph(elMuted, GlyphUntickable, false).With(Dim), sp(elMuted, " ")}
	case t == Ticked:
		return []Span{glyph(elTick, GlyphTicked, false), sp(elTick, " ")}
	case t == PartlyTicked:
		return []Span{glyph(elTick, GlyphPartlyTicked, false), sp(elTick, " ")}
	}
	return []Span{glyph(elMuted, GlyphUnticked, false), sp(elMuted, " ")}
}

// BoxOf is Box for a box that is ticked or not.
func BoxOf(ticked, off bool) []Span {
	if ticked {
		return Box(Ticked, off)
	}
	return Box(Unticked, off)
}

// Space is a space's name, on its own row.
func Space(s spaces.Space) Span { return sp(elSpace, s.Name) }

// OtherSession is a session that belongs to no space, by its name.
func OtherSession(s spaces.Space) Span { return sp(elOther, s.Name) }

// GroupHeader names a group of spaces on its header, in capitals as the list's title is.
func GroupHeader(name string) Span { return sp(elGroup, strings.ToUpper(name)) }

// HiddenHeader names the hidden spaces' header, muted, as what it heads is out of the way.
func HiddenHeader() Span { return sp(elMuted, "HIDDEN") }

// GroupFold follows a group's name on its header: an open folder while its spaces are shown, a closed one
// when folded. kitty draws a Nerd Font icon over the cell after it when that is a space, so it has two
// after it, as a marker does.
func GroupFold(folded bool) []Span {
	g := GlyphGroupOpen
	if folded {
		g = GlyphGroupFolded
	}
	return []Span{glyph(elGroup, g, false), sp(elGroup, "  ")}
}

// GroupRule runs a group's header to the right edge, width cells, so it reads as a divider between
// groups rather than as one more row.
func (t *Theme) GroupRule(width int) Span {
	return sp(elGroup, strings.Repeat(t.Glyph(GlyphFrameHorizontal), max(width, 0)))
}

// RowKind is what a row of the spaces list is, for its icon.
type RowKind int

const (
	RowSpace RowKind = iota
	RowWorktree
	// RowOther is a session that belongs to no space.
	RowOther
)

// RowIcon heads a row of the spaces list with what the row is: a space, a worktree, or a session in no
// space. A state replaces it with the state's icon, and a cross a space whose worktrees could not be
// listed. Otherwise it is drawn as a session with windows open is when open; a closed one is dimmed
// with the rest of the row. The current session needs no icon of its own, as its row is drawn as a bar.
// TabIcon heads a session's tab's row: the status of its window when it reports one, else what runs in it,
// a shell, an editor or another program, as marker draws it.
func TabIcon(program, state string) []Span {
	if state != "" {
		return StateMarker(state)
	}
	g := GlyphTabProgram
	switch program {
	case "", "zsh", "bash", "fish", "sh", "dash", "nu", "ksh":
		g = GlyphTabShell
	case "nvim", "vim", "vi", "hx", "helix", "emacs", "nano", "kak", "micro":
		g = GlyphTabEditor
	}
	return marker(elSession, g)
}

// TabTitle is a session's tab's title, its focused window's, bold for the sidebar's own tab.
func TabTitle(title string, current bool) Span {
	span := Default(title)
	if current {
		span = span.With(Strong)
	}
	return span
}

func RowIcon(kind RowKind, state string, open, broken bool) []Span {
	switch {
	case broken:
		return marker(elBroken, GlyphBroken)
	case state != "":
		return StateMarker(state)
	}
	el := elMuted
	if open {
		el = elSession
	}
	g := map[RowKind]Glyph{RowSpace: GlyphSpace, RowWorktree: GlyphWorktree, RowOther: GlyphOther}[kind]
	return marker(el, g)
}

// Worktree is a linked worktree, by its directory.
func Worktree(wt spaces.Worktree) Span { return sp(elWorktree, filepath.Base(wt.Path)) }

// WorktreeName is a worktree by a name of the caller's, such as its session where its directory would not
// tell it apart.
func WorktreeName(name string) Span { return sp(elWorktree, name) }

// Branch is the branch a worktree has checked out.
func Branch(wt spaces.Worktree) Span { return sp(elBranch, wt.Branch) }

// MissingWorktree is a missing worktree, by the directory its session is named after.
func MissingWorktree(r spaces.Row) Span { return sp(elWorktree, r.Dir()) }

// Gone stands for a missing worktree's branch, which went with its directory.
func Gone() Span { return sp(elMuted, "gone") }

// Unreachable marks another host whose server could not load, on its row of the hosts tab.
func Unreachable() Span { return sp(elMuted, "unreachable") }

// Connecting marks another host that has not answered yet, on its row of the hosts tab.
func Connecting() Span { return sp(elMuted, "connecting") }

// ConfigError follows the name of a host whose config does not load there.
func ConfigError() Span { return sp(elError, "config error") }

// Outdated follows the name of a host that answers but runs another kspaces than this one's.
func Outdated() Span { return sp(elMuted, "needs update") }

// stateGroups name the groups of status entries in a state, in the order the list sorts them.
var stateGroups = map[string]string{"blocked": "Blocked", "error": "Failed", "done": "Done", "working": "Working", "idle": "Idle"}

// StateGroup titles the group of status entries in state, with how many it has.
func StateGroup(state string, n int) []Span {
	el, _ := stateLook(state)
	return []Span{sp(el, stateGroups[state]), sp(elMuted, fmt.Sprintf(" %d", n))}
}

// StatusLabel names the window of a status entry: by its session, or its title for a window in no
// session. A linked worktree's session is SPACE@DIR; the worktree's name alone fits the narrow dock and is
// what its row in the spaces list shows.
func StatusLabel(s status.Status) Span {
	label := s.Session
	if _, dir, ok := strings.Cut(label, "@"); ok {
		label = dir
	}
	if label == "" {
		label = s.WindowTitle
	}
	return sp(elDefault, label)
}

// StatusAge is how many other records a status entry's window has and how long ago its record changed to
// its state, after a space, or nothing when neither is known.
func StatusAge(s status.Status, now time.Time) Span {
	right := status.Age(s.Since, now)
	if len(s.Others) > 0 {
		right = strings.TrimSpace(fmt.Sprintf("+%d %s", len(s.Others), right))
	}
	if right != "" {
		right = " " + right
	}
	return sp(elMuted, right)
}

// waitsFor says what a blocked program is waiting for, from the protocol's kind field.
var waitsFor = map[string]string{"permission": "wants permission", "question": "has a question", "auth": "needs you to sign in"}

// WaitsFor is what a blocked program waits for, empty for any other.
func WaitsFor(r status.Record) Span { return sp(elWaitsFor, waitsFor[r.Kind]) }

// Summary is the one line that best says what a program is up to, width cells at most before it is cut:
// its progress, its title, its message, or what it is blocked on, after the program's name.
func Summary(r status.Record, width int) Span {
	text := r.Title
	switch {
	case r.Progress != nil:
		text = ProgressBar(*r.Progress, max(width-len([]rune(r.App))-3, 6))
	case text == "" && r.Msg != "":
		text = r.Msg
	case text == "":
		text = waitsFor[r.Kind]
	}
	switch {
	case r.App == "":
	case text == "":
		text = r.App
	default:
		text = r.App + " \u00b7 " + text
	}
	return sp(elMuted, text)
}

// ProgressBar draws a percentage as a bar that fits width, followed by the number.
func ProgressBar(percent, width int) string {
	n := max(min(width-5, 16), 1)
	filled := n * min(max(percent, 0), 100) / 100
	return strings.Repeat("\u2588", filled) + strings.Repeat("\u2591", n-filled) + fmt.Sprintf(" %d%%", percent)
}

// Rule is a horizontal line width cells long, in the accent when active.
func Rule(width int, active bool) Span {
	return Border(strings.Repeat("\u2500", max(width, 0)), active)
}

// Match is text a query matched.
func Match(s string) Span { return sp(elMatch, s) }

// SearchPrompt prompts for a query, as a marker.
func (t *Theme) SearchPrompt() string { return t.Glyph(GlyphSearch) + "  " }

// Free text, styled by what it is for.

// Default is text in the terminal's own foreground.
func Default(s string) Span { return sp(elDefault, s) }

// Text is text in the theme's foreground.
func Text(s string) Span { return sp(elText, s) }

// Muted is secondary text, such as notes and counts.
func Muted(s string) Span { return sp(elMuted, s) }

// Title heads a list.
func Title(s string) Span { return sp(elTitle, s) }

// Heading heads a screen.
func Heading(s string) Span { return sp(elHeading, s) }

// Label names a form's field.
func Label(s string) Span { return sp(elLabel, s) }

// Busy is something under way.
func Busy(s string) Span { return sp(elBusy, s) }

// Key is a key, as a hint shows it.
func Key(k string) Span { return sp(elKey, k) }

// KeyDesc is what a key does.
func KeyDesc(s string) Span { return sp(elKeyDesc, s) }

// Error is an error.
func Error(s string) Span { return sp(elError, s) }

// Border is a divider, in the accent when active.
func Border(s string, active bool) Span {
	if active {
		return sp(elBorderActive, s)
	}
	return sp(elBorder, s)
}

// chip draws spans on the Control surface, whatever they sit on.
func chip(spans ...Span) []Span {
	out := make([]Span, len(spans))
	for i, x := range spans {
		x.chip = true
		out[i] = x
	}
	return out
}

// Button is a control: its label, and the key that does the same, on a chip of its own.
func Button(label, key string) []Span {
	out := []Span{sp(elDefault, " "), sp(elButton, label)}
	if key != "" {
		out = append(out, sp(elDefault, " "), sp(elButtonKey, key))
	}
	return chip(append(out, sp(elDefault, " "))...)
}

// DisabledButton is a Button that cannot be clicked now: its chip kept, so it stays in place and visibly a
// button, its label greyed and no key.
func DisabledButton(label string) []Span {
	return chip(sp(elDefault, " "), sp(elButtonKey, label), sp(elDefault, " "))
}

// DangerButton is a Button for what loses work, such as closing what runs or removing a worktree, drawn
// to stand out from the button that cancels it.
func DangerButton(label, key string) []Span {
	out := Button(label, key)
	for i := range out {
		out[i].solid = true
	}
	return out
}

// More marks n entries of a list scrolled out of view, above or below.
func More(above bool, n int) []Span {
	g := GlyphMoreBelow
	if above {
		g = GlyphMoreAbove
	}
	return []Span{glyph(elMuted, g, false), sp(elMuted, fmt.Sprintf(" %d more", n))}
}

// AddButton is the icon button that adds a space: muted, as the list's other quiet controls are, and lit
// while the mouse is on it.
func AddButton(hot bool) Span {
	if hot {
		return glyph(elButton, GlyphAdd, false)
	}
	return glyph(elMuted, GlyphAdd, false)
}

// PickButton is the icon button that opens the picker, drawn as AddButton is.
func PickButton(hot bool) Span {
	if hot {
		return glyph(elButton, GlyphSearch, false)
	}
	return glyph(elMuted, GlyphSearch, false)
}

// ClearButton is the icon button that clears status entries, drawn as AddButton is.
func ClearButton(hot bool) Span {
	if hot {
		return glyph(elButton, GlyphClear, false)
	}
	return glyph(elMuted, GlyphClear, false)
}

// sortGlyphs are the sort button's icons, by mode.
var sortGlyphs = map[spaces.SortMode]Glyph{
	spaces.SortManual:   GlyphSortManual,
	spaces.SortActivity: GlyphSortActivity,
	spaces.SortStatus:   GlyphSortStatus,
}

// SortButton is the icon button that shows the sort mode and cycles it, drawn as AddButton is. The zero
// mode is manual.
func SortButton(mode spaces.SortMode, hot bool) Span {
	g, ok := sortGlyphs[mode]
	if !ok {
		g = GlyphSortManual
	}
	if hot {
		return glyph(elButton, g, false)
	}
	return glyph(elMuted, g, false)
}

// AttentionButton is the icon button that turns the attention filter on and off, drawn as AddButton is
// but lit in the attention color while the filter is on, so it says so with the mouse elsewhere.
func AttentionButton(on, hot bool) Span {
	switch {
	case on:
		return glyph(elButtonOn, GlyphFilter, false)
	case hot:
		return glyph(elButton, GlyphFilter, false)
	}
	return glyph(elMuted, GlyphFilter, false)
}

// Chosen marks the item chosen now in a list of choices, as the sort mode in its menu, and is a blank as
// wide for the others.
func Chosen(chosen bool) Span {
	if chosen {
		return glyph(elText, GlyphChosen, false)
	}
	return Text(" ")
}

// Changes is how many files a worktree has not committed, after its mark.
func Changes(n int) []Span {
	return []Span{glyph(elChanges, GlyphChanges, false), sp(elChanges, strconv.Itoa(n))}
}

// AheadBehind is how many commits a worktree is ahead of and behind its upstream, each left out at zero.
func AheadBehind(ahead, behind int) []Span {
	var out []Span
	if ahead > 0 {
		out = append(out, glyph(elMuted, GlyphAhead, false), sp(elMuted, strconv.Itoa(ahead)))
	}
	if behind > 0 {
		out = append(out, glyph(elMuted, GlyphBehind, false), sp(elMuted, strconv.Itoa(behind)))
	}
	return out
}

// The words a config marker says, the most first, for as much as there is room for.
var (
	UntrustedWords = []string{"untrusted config", "untrusted", ""}
	BrokenWords    = []string{"config error", ""}
)

// UntrustedConfig marks a space whose own config is not trusted, so not in use, where its git state goes:
// muted, a lock and words, one of UntrustedWords, two spaces after the lock, as after a marker.
func UntrustedConfig(words string) []Span {
	return configMark(elMuted, elMuted, GlyphUntrusted, words)
}

// BrokenConfig marks a space whose own config has an error, so is not in use, as UntrustedConfig does:
// the cross of a broken space and words, one of BrokenWords.
func BrokenConfig(words string) []Span {
	return configMark(elBroken, elError, GlyphBroken, words)
}

func configMark(mark, text element, g Glyph, words string) []Span {
	if words == "" {
		return []Span{glyph(mark, g, false)}
	}
	return []Span{glyph(mark, g, false), sp(text, "  "+words)}
}

// prStates are the elements of a pull request's states.
var prStates = map[string]element{"open": elPROpen, "draft": elPRDraft, "merged": elPRMerged, "closed": elPRClosed}

// PRNumber is a pull request by its number, in the color of its state.
func PRNumber(pr gh.PR) Span { return sp(prStates[pr.State], fmt.Sprintf("#%d", pr.Number)) }

// PRState is a pull request's state, in its color.
func PRState(pr gh.PR) Span { return sp(prStates[pr.State], pr.State) }

// prChecks are the element, glyph and words of what a PR's checks come to.
var prChecks = map[gh.Checks]struct {
	el    element
	g     Glyph
	words string
}{
	gh.ChecksPassing: {elChecksPassing, GlyphChecksPassing, "passing"},
	gh.ChecksFailing: {elChecksFailing, GlyphChecksFailing, "failing"},
	gh.ChecksPending: {elChecksPending, GlyphChecksPending, "pending"},
}

// PRChecks marks what a PR's checks come to, to follow its number; nil when it has none.
func PRChecks(pr gh.PR) []Span {
	c, ok := prChecks[pr.Checks]
	if !ok {
		return nil
	}
	return []Span{glyph(c.el, c.g, false)}
}

// PRChecksWords is what a PR's checks come to, in words.
func PRChecksWords(pr gh.PR) Span {
	if c, ok := prChecks[pr.Checks]; ok {
		return sp(c.el, c.words)
	}
	return Muted("none")
}

// prReviews are the element, glyph and words of a PR's review decisions. A review required has no glyph:
// it is what every PR waits on before its first review, so a row would carry it for nothing.
var prReviews = map[gh.Review]struct {
	el    element
	g     Glyph
	words string
}{
	gh.ReviewApproved:         {elReviewApproved, GlyphApproved, "approved"},
	gh.ReviewChangesRequested: {elReviewChangesRequested, GlyphChangesRequested, "changes requested"},
	gh.ReviewRequired:         {elText, GlyphNone, "review required"},
}

// PRReview marks a PR approved or with changes requested; nil for any other review decision.
func PRReview(pr gh.PR) []Span {
	r, ok := prReviews[pr.Review]
	if !ok || r.g == GlyphNone {
		return nil
	}
	return []Span{glyph(r.el, r.g, false)}
}

// PRReviewWords is a PR's review decision, in words.
func PRReviewWords(pr gh.PR) Span {
	if r, ok := prReviews[pr.Review]; ok {
		return sp(r.el, r.words)
	}
	return Muted("none")
}
