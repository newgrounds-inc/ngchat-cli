# `internal/ui` — Bubble Tea

`waitEvent` pumps one `client.Event` into the tea loop and reschedules
itself, which is how the network goroutine and the UI loop stay
decoupled.

## Transcript

The transcript is `internal/transcript` (`transcript.md`): the model
classifies wire messages into rows (`pushMessage`, `pushEvent`,
`pushError`, `pushWho`) and forwards the keys that read it. It never
touches the viewport: `ctrl+s`/`ctrl+t` set options, `pgup`/`pgdown`
page, `up`/`down` move a line, and `end`, typing a character, or
sending call `Follow`, as on the web. The mouse wheel arrives as
`up`/`down` only where the terminal's alternate scroll mode (DECSET
1007) is on: Ghostty's default, xterm's not, and nothing here requests
it. The UI never turns on mouse reporting instead, because that would
take text selection and cmd+click on OSC 8 links away from the
terminal. An open completion list takes the arrows first. The
transcript's `Resize` takes the height `viewportHeight` computes from
the chrome and the open completion list.

The web's "more messages below" control is the help row while the
reader is not following (`helpLine`), rather than a row of its own or
an overlay: neither resizes the viewport under the reader nor covers a
line they paged to.

## Splash

While `Model.splash` is non-nil the view is the splash (centered frame,
state label, skip hint) and the chat layout is kept current underneath.
`frameMsg` ticks it at 30 fps. It ends when the effect is done and the
client is online, at `maxSplash` (4 s) regardless, on any key
(consumed; `ctrl+c` still quits), or at once when the terminal is too
small to fit the wordmark. A stop that leaves (signed out, access
denied) quits through the splash like it does through the chat screen.
The art and effect themselves are `internal/splash` (`splash.md`).

## Completion list

`Model.completion` holds the open completion list (nil when closed).
While it is open, `tab`, `shift+tab` and the up/down arrows cycle and
`enter`/`esc` accept or dismiss without recomputing, so the candidate
set cannot change out from under the highlighted index mid-navigation.
One exception: `enter` on a line that already ends in the highlighted
candidate (`spanComplete`) closes the list and sends, so `/who` runs on
one press. It writes the candidate's spelling first (`/HELP` sends as
`/help`), and never fires after a no-list preview, which put the
candidate there without the user typing it.
Every other key falls through to the input and recomputes after
(left/right move the cursor as usual).

Below 3 spare viewport rows the list does not draw at all (no-list
mode): cycling instead previews the highlighted candidate directly in
the line, trailing space trimmed, and accept adds it back.

A resize reclamps the completion window (`clampWindow`) so a stale
scroll position from before the resize cannot walk the list's row draw
past the end of its candidates. Opening or closing the list resizes
the transcript by height only (`relayout`), which it handles without
re-wrapping or losing the reader's place.

`completionSources` builds the real source list fresh from the current
`*Model` on every call rather than once in `New`, because `Model` is a
value type Bubble Tea copies on every `Update`: a slice closed over the
model as it stood in `New` would keep reading that copy's `self` *and*
its `users` map forever. `Subscribed` replaces `users` wholesale with a
new map, so the captured copy would stay stuck on the empty one `New`
made. The engine itself is `internal/complete` (`complete.md`).

## Reconnects

The status bar never shows why a session ended: that is a raw dial
error, and the client already writes it to the debug log. It counts
down to the next dial instead, from `Event.RetryIn` (the tick redraws
it each second). The next subscribe after a reconnect marks the break:
the gap divider when messages were lost, else a faint `Reconnected`
divider, so a blip is never invisible. The MOTD is pushed after a
backfill only when it differs from the one last shown (`motdShown`).
The splash says `joining #channel…` once online, since the handover
has not happened yet.

## Release notice

`Options.UpdateNotice` is run once off the loop at `Init`; its line
waits for the first backfill and lands under the MOTD. The check
itself is `internal/update` (`update.md`).
