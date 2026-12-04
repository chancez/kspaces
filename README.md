# kspaces

A sidebar for kitty that lists your repositories ("spaces") and their git worktrees, with each worktree in
its own kitty session, and the state of the programs running in them.

```
SPACES

  default

v gr main
    dev pr/me/dev
    fix fix

  kitty master

---------------------------
STATUS
Blocked 1
! dev                 5m
  claude - approve
```

- Click a worktree to switch to its session, created with a tab in the worktree the first time.
- Create, close and remove worktrees and sessions from a right-click menu.
- See each worktree's uncommitted changes, how far it is ahead of and behind its upstream, and its PR.
- See which programs are blocked, failed, done or working, from kitty's program status protocol (OSC 7501).
- With a session provider, such as one for [cm](https://github.com/chancez/cm), see each space's sessions
  that no window shows, open one in a tab of the space, and kill, shelve, remove or move them.
- Switch with a fuzzy picker, to the next and previous session, or back to the one used before.
- Filter the list as you type, and jump to the windows whose programs are blocked, failed or done.

## Install

### Via mise

```
mise use -g github:chancez/kspaces
```

### With go install

```
go install github.com/chancez/kspaces/cmd/kspaces@latest
```

It needs Go 1.27 or newer, which `go` fetches itself unless `GOTOOLCHAIN=local`.

### Manually

Download the archive for your OS and architecture from the
[releases](https://github.com/chancez/kspaces/releases), check it against `checksums.txt`, and put the
`kspaces` in it on your PATH. Or, for the latest release into `~/.local/bin`:

```
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed 's/x86_64/amd64/; s/aarch64/arm64/')
curl -fsSL "https://github.com/chancez/kspaces/releases/latest/download/kspaces_${os}_${arch}.tar.gz" |
  tar -xz -C ~/.local/bin kspaces
```

### From source

```
mise install
mise run install    # -> ~/.local/bin/kspaces
```

## Setup

kspaces needs kitty 0.51.0 or later. kitty needs a watcher that docks the sidebar in an OS window, which
kspaces carries and installs:

```
kspaces kitty install    # -> ~/.config/kitty/kspaces/
```

Include its `kspaces.conf` from kitty.conf, with remote control on and the tab bar filtered to the current
session, then restart kitty:

```conf
include kspaces/kspaces.conf
allow_remote_control socket-only
listen_on unix:/tmp/kitty
tab_bar_filter session:~ or session:^$
map f4 kspaces_toggle
```

[docs/kitty.md](docs/kitty.md) has the rest: the actions to map, keeping the files up to date, the session
saver, commands and layouts.

Then make your spaces with New space in the sidebar, or `kspaces new-space`: a directory in a repository
makes that repository's space, any other an ad hoc space starting there. This machine's kspaces server
keeps them, their order and their groups. Settings go in `~/.config/kspaces/kspaces.toml`:

```toml
# Where kitty session files are kept, as SESSION.kitty-session, to reopen a worktree's session from.
# Unset by default.
sessions = "~/.local/share/kitty/sessions"

# The kitty action every window kspaces opens goes through, its options appended: --type, --cwd and the
# like, then any command. To wrap every window, in a multiplexer session for one, use kitty's
# launch_wrapper.py, which wraps kspaces' windows too; change this only for what kspaces' windows alone
# go through, such as a kitten that passes the options on to launch.
launch = ["launch"]

# Where new worktrees go, under the space's root, and what new branch names start with. delete_branch
# starts the remove worktree and clean up forms with deleting branches ticked, for those that lose
# nothing; kspaces remove --yes follows its flags alone. Off by default.
[worktrees]
dir = ".worktrees"
branch_prefix = "pr/me"
delete_branch = false

# Commands to run in a worktree, from the new worktree form, a worktree's Run or kspaces run. run and
# env are templates: {prompt} is the input, {worktree}, {branch}, {pr} and the like are built in. With a
# ?, {prompt?}, a word of run is left out when the value is empty. {prompt@file} is the path of a file
# holding the value, as in run = ["claude", "Read {prompt@file} and do the task in it."].
[[commands]]
name = "claude"
run = ["claude", "{prompt?}"]
inputs = [{ name = "prompt", label = "Prompt", required = false }] # Inputs can be marked required, and default to false.

# Where it opens in a session with windows: tab, split, hsplit, vsplit, overlay or window.
[[commands]]
name = "gr"
run = ["gr"]
open = "split"

# Layouts: tabs split into panes, each running a command, a command line, or your shell. A pane splits one
# before it, right or below, at a size in percent of what that pane had. A session's Save as layout, or
# kspaces layout save, writes one from the tabs as they are.
[[layouts]]
name = "agent"
[[layouts.tabs]]
title = "{branch}"
panes = [
  { command = "claude" },
  { command = "gr", split = "right", size = 35 },
  { split = "below", of = 1, size = 30 },
]

# A pane's inputs are defaults for its command's inputs, templates as a command's are: here a prompt the
# new worktree form fills in with the PR's number, to edit before creating.
[[layouts]]
name = "review"
tabs = [{ panes = [{ command = "claude", inputs = { prompt = "Review PR #{pr}" } }] }]

# Per space, by name, its directory's, as well as or instead of in its spaces entry: the layout its
# linked worktrees' sessions open with afresh, when there is no saved session to restore, and the new
# worktree form's at first. `layout` is the main worktree's, and a top-level `layout`, before any table,
# the default for every space. A layout needing an input with no default, as claude's prompt, is opened
# afresh as one shell tab, and the sidebar says so. `pr_layout` and `issue_layout`, here or top-level, are
# the new worktree form's on its Pull request and Issue tabs.
[space.gr]
worktree_layout = "agent"
pr_layout = "review"

# The sidebar's width in columns, 12 to 120, and where its forms and the picker open: "overlay", over the
# window they are for, "panel", a centered OS window of a fixed size (macOS, Wayland with layer shell,
# X11), or "float", a modal window floating over the tab (kitty after 0.51), either of which needs kspaces
# kitty install again. Dragging the sidebar's border overrides the width until
# it is changed here.
# See docs/kitty.md.
[sidebar]
width = 28
popup = "overlay"
# Where the sidebar's menus open: "inline", over its rows, or "float", in a window floating over the OS
# window at the click, which can be wider than the sidebar (kitty after 0.51). Read when the sidebar starts.
menu = "inline"
# A file to log everything the sidebar writes to its terminal, for debugging how it draws. Read
# when the sidebar starts. Unset by default.
# trace = "/tmp/kspaces-tea.log"

# A panel's or a float's size, COLUMNSxLINES, each in cells or a percentage of the screen, a float's of
# its tab, such as "60%x70%", by what it shows: a form, a form that lists what it acts on, and the
# picker. An overlay is the size of the window it is over.
[sidebar.popup_size]
form = "90x24"
list = "100x32"
picker = "120x32"

# Rewrite the installed kitty files when another kspaces is installed, and install the session saver.
[kitty]
auto_install = true
save_sessions = true

# How long git may take to answer what kspaces asks, such as the sidebar's git status, before it is
# stopped, and how long a fetch may take, as when checking out a PR. 0 for no limit. Other commands that
# change a repository, such as adding a worktree, have none.
[git]
timeout = "30s"
fetch_timeout = "2m"

# Edit the forms' text boxes with vim's modes. A box starts in insert mode, its mode at its right; esc goes
# to normal mode, and esc again leaves the form. In normal mode j and k go on to the field below or above,
# in the same mode. Enter and tab are the form's in every mode.
[editor]
vim = true
```

Every key is optional. An unknown key is an error. The `.toml` files in `conf.d` beside kspaces.toml,
such as a `conf.d/work.toml` kept out of dotfiles, are read after it and add their commands
and layouts; a setting in two files is an error. Last, `kspaces.HOST.toml` beside it is read on that host
alone and `kspaces.local.toml` on every host, each taking the place of what it sets. See
[docs/kitty.md](docs/kitty.md#more-config-files).

A repository's own layouts and commands can live with it, rather than in your dotfiles, in `.kspaces.toml`
at the top of its main worktree, which its linked worktrees share. They are added to kspaces.toml's for that
space alone, a name it has taking kspaces.toml's one's place, and it can set the space's `layout`,
`worktree_layout`, `pr_layout`, `issue_layout` and `[worktrees]`:

```toml
layout = "tests"

[[commands]]
name = "test"
run = ["make", "test"]

[[layouts]]
name = "tests"
tabs = [{ panes = [{ command = "test" }, { command = "claude", split = "right" }] }]
```

A repository can bring one with a clone or a pull, so it is used only once trusted, and again after each
change: the space's row says `untrusted config` until **Trust space config** in its menu, or `kspaces
trust`, shows what it adds and you trust it. Save as layout saves to it at first, making it and adding it to
`.git/info/exclude`. See [Per-space config](docs/kitty.md#per-space-config).

## Usage

[docs/sidebar.md](docs/sidebar.md) covers the sidebar: its rows and their order, the menu and its forms,
the status list and the keys.

```
kspaces [sidebar]        the sidebar, run in a kitty dock
kspaces pick             a fuzzy picker over sessions, worktrees and status entries, with a preview
kspaces list             every space's worktrees, their sessions and the space's ID, and a space's own config not in use;
  --host HOST, --all     --host another host's, as HOST:SESSION; --all this machine's and every host's
kspaces current          the space of the window it runs in: its ID, name, kitty session and host;
  --field FIELD          one of them alone, as kspaces current --field id
kspaces open [PATH]      switch to the session of the worktree at PATH or the current directory;
  --no-layout            --no-layout opens one tab where the default layout would open
kspaces open HOST:[SESSION|PATH]  open another host's worktree, by its session or a path there
kspaces next, prev       switch to the next or previous session with windows open
  --attention            or to the next or previous window that is blocked, failed or done
kspaces recent           switch to the session used before this one, as alt-tab does: twice goes back
kspaces new [SPACE]      create a worktree, in a form; --from-pr on its Pull request tab, --pr N on PR N,
  --from-issue, --issue  --from-issue on its Issue tab, --issue N on issue N; --base B starts a new branch
  --base                 from local branch B
  --yes, --branch B      --yes without the form, on --branch B, --pr or --issue, printing its path;
  --layout, --command    --layout, --command or -- ARGS opens it with, --input fills in, --background
  --input, --background  without switching to it; --host HOST in that host's copy of SPACE, its root or
  --host                 name there, with --yes taking --branch, --base, --pr, --issue and --background
                         alone
kspaces run NAME [PATH...]  run a configured command in the worktrees at PATH or the current directory,
  --input K=V, --yes     in a form, with inputs filled in; --yes without asking, --background without
  --background           switching to the session
kspaces run [PATH...] -- ARGS...  run the command line ARGS the same way, without a form
kspaces layout NAME [PATH]  open a configured layout's tabs in the worktree's session, in a form, as run
kspaces layout save [NAME] [PATH]  save the session's tabs as a layout, choosing what each pane runs in a
  --tab, --host HOST     form; --tab saves only this tab; --host to HOST's copy of the space's own file,
                         PATH its worktree's path or session there
kspaces close [SESSION...]  close every window of the sessions, after confirming; with the session saver,
                         keeping them to open again
kspaces suspend [SESSION...]  stop what runs in the sessions and close them, keeping them, and with a
                         provider what ran in them, to resume, after confirming
kspaces forget SESSION...   delete the saved files of sessions with no windows, after confirming
kspaces resume SESSION   open a suspended session again, after confirming; HOST:SESSION another host's
kspaces sessions kill|remove ID...  kill or remove the session provider's sessions, after confirming;
kspaces sessions move ID...  move them to another space, in a form; cleanup SPACE: the ones of a space no window shows
kspaces trust [PATH]     trust the .kspaces.toml of the space PATH is in, after seeing what it adds in a
  --yes, --revoke        form; --yes without asking, --revoke to forget it; --host HOST that host's copy
  --host HOST            of the space PATH names there, its file trusted on the host
kspaces reply WINDOW_ID [TEXT]  type TEXT and Enter into a window without switching to it; no TEXT: a form
  --no-enter             showing its screen; --no-enter sends TEXT alone, as for a single key
kspaces remove-space [HOST:]NAME  take a space out of the config, or a topic space out of the provider,
                         closing its sessions, after confirming; HOST: another host's
kspaces remove PATH      close a linked worktree's session and remove the worktree, after confirming
  --delete-branch        and then its branch, if merged; --force-branch even if not, losing its commits;
  --host HOST            HOST:SESSION or --host HOST with its PATH or SESSION there: another host's
kspaces cleanup SPACE    remove the worktrees whose PR is merged, upstream gone or branch merged, and the
  --session SESSION      missing ones, in a form; --session, repeated, lists those sessions in place of SPACE,
  --host HOST            HOST:SESSION another host's; --host HOST in that host's copy of SPACE
kspaces add [PATH]       make a space of PATH, a repository's when it is in one, on this machine or
  --yes, --group NAME    --host HOST's, in the new space form; --yes without asking, --group in a group,
                         PATH with --host a path there; the same as new-space --dir PATH
  --host HOST
kspaces edit-space [HOST:]NAME  change a space's --name, with its sessions and layouts, once closed
  --name NEW, --dir DIR  here, or its --dir, a repository's space for one in a repository; without
                         either, in a form
kspaces hide [HOST:]NAME[@DIR]...  list spaces apart, under the sidebar's folded hidden spaces, or
                         with @DIR fold a worktree away, kept; kspaces unhide lists them as before
kspaces group new|rename|remove  make, rename or remove a group, with --host another host's; without the
                         name, in a form
kspaces kitty install    install the files kitty needs; kspaces kitty check says if they are current
```

### Log

Every kspaces process appends to `$XDG_STATE_HOME/kspaces/kspaces.log`, by default
`~/.local/state/kspaces/kspaces.log`: what you asked of it, such as creating or removing a worktree, with how
long it took; every git, gh, `kitten @` or session provider run that failed; and errors the sidebar showed. Each line has
the process's pid and role, the command it runs as. Past 5 MB the log moves to `kspaces.log.1`.
`KSPACES_LOG=debug` also logs every run and sidebar refresh with how long it took, to find what is slow. Set
it in the environment kitty starts kspaces with, such as `env KSPACES_LOG=debug` in kitty.conf.

## Development

```
mise run build    # bin/kspaces
mise run check    # go fmt, go vet, go test
mise run dist     # release archives for macOS and Linux in dist/
```

Pushing a `v*` tag runs `.github/workflows/release.yml`: check, `mise run dist`, and a GitHub release with
the archives and their checksums.
