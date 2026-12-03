# A first run logs in on a form inside the TUI

`run.Prepare` ran before the TUI, so a first run met bare stdin
prompts, and the splash played only after them. The one launch most
likely to decide whether someone keeps the tool opened on its plainest
screen. The roadmap listed inline re-login as out of scope for v1; this
revisits it for the first-run case only (issue #20).

## Considered Options

- **Start the TUI first and run `Prepare` inside it** — chosen. The
  program starts at once with the splash; `ui.Options.Start` runs
  `Prepare` and starts the client off the UI loop. `Prepare` keeps its
  order and its injected `Login` (ADR 0008): the chat URL is still
  checked before anything mints. The TUI's `Login` is `auth.Login`
  driven through a `ui.Door`, an `auth.Prompter` and `io.Writer` whose
  calls block on a channel the model pumps, so the login flow stays in
  `auth` untouched and the form only draws whichever field it asks for.
- **A static themed wordmark above the stdin prompts** — the cheap
  fallback the issue named. Rejected: it keeps the prompts outside the
  screen the rest of the session lives on, and the splash still plays
  after them.
- **Reimplement the login steps as a Bubble Tea state machine** —
  rejected. It would duplicate the retry rules `auth.Login` owns
  (back on an empty password, three wrong codes, an expired challenge)
  in a second place to drift.

## Consequences

- Anything `Prepare`, `Login` or `Store.Save` would print must not
  reach stderr under the alt screen. All of it goes to the door: lines
  written before a field show under it, the rest (`logged in as`, the
  file fallback's path) waits for the join and lands in the transcript,
  or is printed after the screen when the run ends before it.
  `auth.Store` gained a `Notices` writer for that one line.
- Quitting at the form exits 130, as an interrupted `ngchat login`
  does. A login the site refuses for good (lockout) leaves the screen
  and prints the site's message, as before.
- Errors `Prepare` finds (a bad `NGCHAT_WS_URL`) now flash the splash
  before they print. Theme and flag errors are still caught before the
  program starts.
- `ngchat login` stays on stdin, for pipes and screen readers.
- Still out of scope: re-login after a mid-session sign-out. That needs
  the client restarted over a fresh jar; the run exits with
  `run ngchat login` as before.
