# `e2e` — the binary in a pseudo-terminal

ADR 0009 says why this exists. This page is for changing it.

```sh
go test -tags e2e ./e2e                 # the suite, ~15s
go test -tags e2e -run TestNoColor ./e2e
```

## Shape

- `TestMain` builds `cmd/ngchat` once into a temp directory.
- `newWorld` gives a test its own fake site, fake chat server and home
  directory. `world.start` runs the binary in a pty sized by `opts`
  and returns a `term`.
- `term` feeds everything the binary writes into a `vt.Emulator` and
  keeps the raw bytes too. Tests read `screen()`, `row(y)` and
  `cells(y)` (style, link) and count `bells`; they type with `send`
  and the `key*` constants.
- `fakeSite` serves the CSRF prime, the password login and the
  service-token mint, checking the XSRF echo and the remember cookie.
  `signedOut` turns the mint into a 401. Every run seeds
  `NGCHAT_NG_COOKIE` unless the test empties it (`keyless`), which is
  how the login form tests reach the form.
- `chatServer` does the authenticate → channelID → subscribed handshake
  and hands each connection to the test through `waitConn`. `configure`
  sets the per-attempt backfill or an entry-gate refusal; `down` refuses
  upgrades, as a server that is gone does. `chatConn.drop` cuts a socket
  with no close frame; `closeWith` ends it cleanly with a reason.

Every secret a fake hands out contains `E2ESECRET`, so one search of
the debug log proves none leaked.

## Gotchas

- **Controlling terminal.** xpty starts the child without making the
  pty its controlling terminal. Without `Setsid`/`Setctty`
  (`ownTerminal`) a resize never arrives as SIGWINCH and the binary
  never repaints. Windows needs nothing: ConPTY sends resizes as
  console events.
- **The old frame survives a resize.** The emulator keeps the previous
  frame until the binary repaints, so a wait that matches text from
  before the resize passes too early. Wait for something only the new
  layout has, such as the input on the new bottom row.
- **Never close the emulator.** x/vt v0.1.0 reads and writes its
  `closed` flag without a lock, so `Close` races the goroutine pumping
  its replies back to the pty. That goroutine is left parked instead,
  one per test.
- **Unix parent copy of the slave end.** It is closed right after
  start, so the master reads EOF when the child exits. ConPTY keeps its
  pipe open until it is closed, so `settle` falls back to waiting for
  the output to go quiet.
- **stdout and stderr share the pty**, as in a real terminal. Exit
  assertions read the main screen once the alt screen is gone, and use
  a wide window so the debug log path never wraps.
- **The environment is filtered.** `isolatedVars` drops anything from
  the developer's shell that would change terminal detection or point
  the binary at a real site (`NGCHAT_*`, `TERM`, `NO_COLOR`, `TMUX`,
  HOME, XDG, AppData). A test adds back what it wants through
  `opts.env`.
- **Without the cookie the store reaches the real keyring.** `Prepare`
  runs `Migrate` (which deletes the unscoped v0.1 slot) and `Load`,
  and a completed login writes. The login form tests therefore run on
  Linux only, through `keyless`: `DBUS_SESSION_BUS_ADDRESS` points at
  nothing, the Secret Service cannot answer, and the store keeps to
  the world's file. macOS and Windows have no such switch and skip.
