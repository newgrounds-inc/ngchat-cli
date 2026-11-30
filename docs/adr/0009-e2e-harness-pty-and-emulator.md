# End-to-end tests run the binary in a pty, read back by an emulator

The unit tests stop at the Bubble Tea model and the client's event
stream. Everything past that, what `cmd/ngchat` does on exit, the
debug log on disk, a reconnect over a real socket, what bytes a
terminal receives under `NO_COLOR` or after a resize, was only checked
by hand, and many rows of `docs/manual-test-plan.md` say "each
platform", so each one cost a pass on four machines. Those rows needed
the real binary, a real terminal device, and a way to read the screen
back.

## Considered Options

- **teatest / driving the model in-process** — rejected. It is the
  layer the unit tests already cover; it never runs `main`, so the exit
  status, the stderr ordering and the alt-screen teardown stay unseen.
- **tmux plus `capture-pane`** — rejected. Unix only, a tool the CI
  images would have to install, and the capture is text: no cell
  styles, no hyperlinks, no bell.
- **`charmbracelet/x/xpty` plus `charmbracelet/x/vt`** — chosen. xpty
  is one interface over a Unix pty and Windows ConPTY, so the same
  tests run on all three CI platforms. vt is a terminal emulator that
  exposes each cell's style and OSC 8 link, reports bells, and answers
  the terminal queries Bubble Tea sends at startup.

The tests live in `e2e/` behind an `e2e` build tag, build the binary
once in `TestMain`, and run it against a fake site and chat server on
loopback. The credential comes from `NGCHAT_NG_COOKIE`, so no keyring
is read or written, and HOME, XDG and AppData point into a per-test
directory.

## Consequences

- Section 7 of the manual plan is fully automated, along with the
  failure half of section 6 (drop, outage, backoff, gap row, renewal
  in place) and the text checks of section 8 (`NO_COLOR`, `TERM=dumb`,
  256-color downsampling, resize reflow). The first run found the
  debug log line printed before, not after, the error on a signed-out
  or denied exit.
- What only a real terminal shows stays manual: whether the bell
  sounds, glyph widths in a given terminal's font, link clicks,
  Gatekeeper and SmartScreen, sleep and wake, real accounts.
- `go test ./...` is unchanged; CI runs `go test -tags e2e ./e2e` in
  its own job on all three platforms, Windows best-effort as for the
  unit tests. The suite takes about 15 seconds, most of it the
  backoff the outage test waits through.
- `x/xpty` and `x/vt` are experimental with no compatibility promise.
  They are test-only, so the binary does not link them, but a bump may
  need the harness adjusted. Their known gaps are worked around in the
  harness and listed in `docs/internals/e2e.md`.
