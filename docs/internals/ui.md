# `internal/ui` — Bubble Tea

`waitEvent` pumps one `client.Event` into the tea loop and reschedules
itself, which is how the network goroutine and the UI loop stay
decoupled.

## Transcript

The transcript is `internal/transcript` (`transcript.md`): the model
classifies wire messages into rows (`pushMessage`, `pushEvent`,
`pushError`, `pushWho`) and forwards the keys that read it. It never
touches the viewport: `f1` and a local `/keys` append the key card (a
`Card` row) and follow, `ctrl+s`/`ctrl+t` set options, `pgup`/`pgdown`
page, `up`/`down` move a line, `home` on an empty draft calls
`Oldest`, and `end`, typing a character, or sending call `Follow`, as
on the web. `home` is gated on the draft rather than on the scroll
position because at the bottom `end` has nothing to do, but `home`
always does: with a line typed it stays the cursor key. The mouse wheel arrives as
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
line they paged to. It counts what arrived since they scrolled away
(see Away). Otherwise the row is the key hints (`fitHints`), each with
a rank: a narrow terminal drops whole hints, lowest rank first, so
`ctrl+c quit` outlasts the rest instead of being cut first from the
right, and `/keys` comes next, since the card names every key the
row dropped. The hint names `/keys` rather than `f1`, which GNOME
Terminal and others keep for their own help.

The card itself is `Keys` (`keys.go`), which `ngchat -help` prints
too, so the two cannot disagree; a key added to `update` belongs
there. The card goes to the transcript as `press\tdoes` lines and the
transcript aligns them, so a description that wraps in a narrow box
hangs under its own column. A card already at the bottom is not
appended again, so a held `f1` does not stack copies. The completion
list's keys are left out: its header names them while it is open.

## Composer

The draft is `composer` (`composer.go`): a bubbles textarea held to
one logical line, so a long message wraps over up to `composerRows`
rows instead of scrolling sideways, and scrolls inside them past
that. Nothing inserts a newline: enter is the model's send, the
textarea's newline binding is off, and a paste's line breaks fold to
spaces. With one line its column is a rune index, which `Position`
and `SetCursor` hand to completion as the textinput's did. `layout`
caps the rows so the transcript keeps 3; `Update` resizes the
transcript whenever the draft's height changed, from whatever path
set it (typing, a splice, recall, a send).

The textarea is not a value type: its rows and viewport are shared
between `Model` copies. Bubble Tea's loop never reuses an old copy,
but a test that branches from one model must not read it after.

Within 500 of the limit `helpLine` puts the counter at the right end
of the help row, over the hints or the banner, reversed at the limit.

`ctrl+z`/`ctrl+y` undo and redo the draft's own text (`draftHistory`).
`Update` records the draft after every key or paste (`track`), so
typing, a paste, `ctrl+u`, a completion and a recalled message all
become steps whichever path wrote them, and undo and redo set the last
state seen so they are not recorded themselves. Undo and redo restore
the position in sent-message recall along with the text and cursor.
Even a one-character paste is a separate step. A run of typed letters
(up to a space) or of backspaces is one step; a cursor move ends the
run; an edit after an undo drops redo; a send resets the history rather
than letting undo reach into a message that has gone out. It is the run's
only, like recall's.

`ctrl+p`/`ctrl+n` walk what was sent (`recall`), newest first, like a
shell; not up/down on an empty draft, which are the mouse wheel. The
walk edits a scratch copy with the draft at its end, so an edit to a
recalled message survives walking past it and the draft is always
there to come back to; a send ends the walk and records the line,
local `/who` and `/keys` included, unless it repeats the last one.
History is the run's only, never written to disk.

## Leaving

`ctrl+c`, `ctrl+d` on an empty draft, and a local `/quit` (`isQuit`)
all return `tea.Quit`. `/quit` is caught before the send because the
server has no such command and would post it as chat; `ctrl+d` with a
draft keeps its delete meaning so it never discards a message. Main
prints the exit line only for a run that ended this way, not for a
stop or a start error, which print their own.

## Away

`syncAway` runs after every `Update` and keeps `awaySince`: set when
the reader leaves (a `tea.BlurMsg`, or the transcript stops
following), cleared with the counts when they are back. Running it
after every message, instead of at each key that scrolls, is what lets
a resize or a completion list that changes `Following` count too.
`focused` starts true, so a terminal that never reports focus (or tmux
without `focus-events`) behaves as before: away only while scrolled
up, no notifications.

`pushMessage` does the rest for a live message from someone else
during a spell: the first one appends the `Unread` divider stamped
with `awaySince`, each bumps `unread` (and `mentions`), and a mention
while blurred queues a desktop notification unless `-quiet`. The
divider is not removed on return, since it is where a returning
reader looks; the transcript keeps one, so the next spell's moves it.
A spell in which nothing is said leaves none.

Notifications leave as `tea.Raw` OSC 9 from the `client.Event` case
(`flushAlerts`), so the renderer writes them between frames; the bell
still goes straight to `bell`. Their text is the speaker and the
message, ANSI stripped and passed through `render.Line`, since a
control character there could end the sequence early. The window
title and focus reporting are declared on the `tea.View`; Bubble Tea
clears the title on exit.

## Splash

While `Model.splash` is non-nil the view is the splash (centered frame,
state label, skip hint) and the chat layout is kept current underneath.
`frameMsg` ticks it at 30 fps. It ends when the effect is done and the
client is online, at `maxSplash` (4 s) regardless, on any key
(consumed; `ctrl+c` still quits), or at once when the terminal is too
small to fit the wordmark. A stop that leaves (signed out, access
denied) quits through the splash like it does through the chat screen.
The art and effect themselves are `internal/splash` (`splash.md`).

## Front door

`Options.Start` prepares the run and starts the client off the loop, so
the splash plays from the first frame (ADR 0012). Until it answers,
`chat` is nil, the splash cannot end by time (`splashOver`), and
`Abandoned` reports a quit. Its `startedMsg` either quits with
`StartErr` for main to print or hands over the client, and the splash's
`maxSplash` then counts from that moment (`waitFrom`), so a slow login
still gets the caption's walk to online.

The login form is `Door` (`door.go`). `auth.Login` runs on Start's
goroutine and blocks in `Line`/`Secret`; `waitDoor` pumps each prompt
into the loop as a `promptMsg` with a buffered reply channel, and every
line written to the door as a `noteMsg`. Notes collect until the next
prompt shows them under its field; the ones left at the handover wait
for the first backfill, like the release notice, and a run that ends
before it hands them to main (`Unshown`), which prints them: one may
be where the credential was stored. The form draws one field at a
time, as asked, with the username kept above the password. The
prompter only says visible or secret, so which visible field is the
username and which a code is inferred from the order `auth.Login`
asks in (`identityField`). Fields have no length cap: a long pasted
password cut short would be a wrong one the site counts. `esc` on a secret sends it empty, which is `auth.Login`'s
"back to the username"; on a visible field it only clears it. Keys
while the answer is out are dropped. Main closes the door when the
program returns, releasing a flow still waiting on it.

While a field is up, the form is the whole screen: the wordmark (the
live splash frame, or `splash.Static` when it is over or off) over the
form, dropped rather than clipped when both do not fit.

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

## Roster pane

On wide terminals (`rosterAutoWidth`, 110 columns) the live roster
opens beside the transcript in `roster.go` (`rosterWidth` 24 columns
plus a 1-column faint `│` divider, `rosterPaneWidth` 25). `ctrl+r`
flips a tri-state choice (`rosterAuto`, `rosterOn`, `rosterOff`):
`rosterAuto` opens at 110+ columns, `rosterOn` opens down to
`rosterMinWidth` (60 columns) and is a no-op below that so a narrow
press cannot arm the pane to pop open on a later resize, and
`rosterOff` keeps it closed at any width. Mouse capture stays off.

Status bar, composer and help row keep the full width; only the middle
band splits horizontally, with any open completion list narrowed into
the transcript column (`transcriptWidth`) so opening `@` or `/` never
disturbs or clips the roster. Users sort case-insensitively (tie-broken
on user ID) into `MODS · N`, `HERE · N` and `AWAY · N`, omitting empty
sections, with `✎` when typing, compact away reasons (`rosterAwayNote`
strips the server's live-away sentence prefix), and a `+N more` tail
with no dangling section header on overflow.
