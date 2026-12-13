# One sidebar across hosts

A session on another host's Rex server, as `open-session` opens one, docks that host's sidebar: its
kspaces, its config, its order. Switching from a session on dune to one on white turns the sidebar inside
out: white's spaces first, and dune's missing, as white cannot reach dune.

The sidebar a session on white shows should be the one dune shows: dune's, mirrored. White never connects
to dune. Every link starts at the machine you work from, as the app's to `ssh://white` and kspaces' server
proxy do.

## Transport

The front end's daemon (dune's) keeps one ssh to each host the config names, forwarding a socket there to
one of its own:

```sh
ssh -N -T -o BatchMode=yes -o ExitOnForwardFailure=yes -o StreamLocalBindUnlink=yes \
  -o ServerAliveInterval=10 -o ServerAliveCountMax=3 \
  -R $XDG_RUNTIME_DIR/kspaces/mirror/dune.sock:$TMPDIR/kspaces-mirror.sock white
```

The remote path is where the host's kspaces looks, the front end's name in it. The local one has to be
short: macOS caps a socket's path at 104 bytes. Checked: white's sshd allows streamlocal forwarding.

The ssh goes when dune sleeps or leaves, and the socket on white with it. The daemon starts it again.

## The two ends

On dune, `kspaces sidebar serve` listens on the local socket. Each connection is one docked sidebar: it
says the pty size and where it is shown (the host, its Rex block), and dune runs `kspaces sidebar` in a pty
of its own for it, relaying the screen one way and input and resizes the other.

On white, the dock runs `kspaces sidebar attach` in place of `kspaces sidebar`. It connects to a mirror
socket and relays its block's pty to it. With no socket, or once one hangs up, it runs white's own sidebar,
as now, and attaches again once a socket is back, as a sidebar already reloads in its pane when kspaces is
installed.

## What the mirrored sidebar needs to know

It runs on dune, so dune's Rex, spaces and servers are its own, but its block is on white. What it does
for its own block goes to white's Rex, as `rex -S white`, which dune reaches:

- The current session, marked in the list, is the white session its block is in, a copy on dune's list.
- Handing focus back to the tab's pane, and focusing the sidebar, are white's blocks.
- Opening a white space is `open-session`, as from dune's own sidebar. A dune space opens on dune, and the
  app switches to it.

## Forms

A form floats over the pane it is for, so in a white session it floats in white's Rex. What runs in it:

- For a white space, white's own form, as kspaces on white opens it now: it needs nothing of dune.
- For a dune space, dune's form, mirrored the same way: a float on white runs `kspaces sidebar attach` for
  a pty dune runs the form in.

## More than one front end

Two machines that both mirror to white each forward a socket. A docked sidebar attaches to the one of the
client that owns its block, the client that last showed it (Rex's block owner, its client's label), and
moves on `block_owner_changed`. A client that is no host, such as the phone, keeps the last.

## The front end's view of the hosts

The front end's ssh to a host forwards the host's Rex server here too, as rex's own ssh, made again for
each call, takes half a second. The front end's daemon reads each host's sessions through it, and they are
its copies here, by the names the host's kspaces server says it gives them: a label is what `rex session
rename` changes. So its sidebar marks them open and current, recent and next go among them, and what it
does to a block goes to the server that has it.

A key pressed in a host's session runs the host's `kspaces rex run`, which has the front end run the
action for the block, as a form is: there is no terminal, and its output comes back.

A host records each front end that prepares a socket on it, and does not reach it: its own sidebar, the
fallback, lists no front end.

## Not yet

- More than one front end: a docked sidebar attaches to the first socket.
- The app switched is the first connected to the host's server.
