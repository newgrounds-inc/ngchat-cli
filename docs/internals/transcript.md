# `internal/transcript` — the chat log and the reader's place

The transcript owns its rows *and* the viewport they are read through
(ADR 0007). Callers append a row, resize, set the reveal and timestamp
options, page, and follow; where the reader is between those calls is
the package's business.

## Rows

A row arrives classified (`Kind`) and stamped (`At`); the transcript
never reads the clock or the network. `Username` and `HTML` are treated
as hostile and sanitized on every draw (`render.Line`, `render.Text`);
`Text` is trusted as the caller rendered it, so a caller building an
event row from a wire string sanitizes it first. HTML rows keep their
source and convert on draw, so revealing a spoiler shows what was
hidden rather than a placeholder that was rendered once.

`Roster` exists because the `/who` listing carries its own dimming for
away users and must not be wrapped in the event style on top.

`MOTD` keeps its HTML like a chat row but draws as a box titled
"message of the day" in the secondary role (the site's MOTD color),
body at full strength, with a blank line above and below. The borders
are what set it apart under `NO_COLOR`. It is the one row whose
drawing is lines rather than one wrapped string, so `wrap` handles it
before either layout; it starts after the bar column (and time) in
the wide layout and at column 0 in the narrow one. A viewport too
narrow to frame the title (under about 25 columns) drops the frame and
draws the bold title over the wrapped body, so no text is clipped.

`Card` is a local reference card (the key list): plain `Text`, one
`term\tdefinition` entry per line, drawn in the MOTD's box under the
row's `Title`, so it reads as something to look up rather than
something said. The transcript pads the terms to one column and wraps
each definition with a hanging indent at its start (`cardLines`), so
a narrow box never puts a definition's tail under the terms.

`Unread` is the divider the UI places where the reader stopped
reading. The transcript holds at most one: appending another deletes
the old one and rebuilds the line table around the anchor, once per
away spell rather than per message. Its `At` is when the reader looked
away, not when it arrived, so the churn look-back below skips it.

`Joined` and `Left` carry the user in `Username`, not as text, so a
`Left` within `ChurnWindow` (10 s) of the same user's `Joined` can
turn that row into `JoinedLeft` instead of adding one. The look-back
stops at the first row older than the window, so it is bounded by
how busy the channel is, and at any other row from the same user, so
a user who spoke in between is never shown leaving before they spoke.
Rows are in arrival order, not `At` order; a backfilled row between
the two only costs the collapse.

## Layout

At 60 columns or wider (`gutterBelow`) a speaker row is the accent
bar, the time, the name column and the body with a hanging indent:

```
▌13:05        alice │ the body, wrapped so every line
                    │ stays in its own column
```

The bar column is always reserved and is blank unless the row is a
mention (warning) or a DM (accent). The name column (`gutter`) is the
widest label held, capped at 16 with an ellipsis; it only grows on
`Append` (growing rebuilds every row) and is recomputed on rebuild,
so names trimmed off the cap stop counting at the next toggle or
resize. A row from the same speaker as the row above is grouped: name
blank, and time blank too in the same minute. A chat mention never
groups, because its reversed name is the cue that survives
`NO_COLOR`; DMs, which the UI always marks as mentions, do group, and
the DM bar wins over the mention bar. When
the cap drops a group's first row, `Append` re-draws the new oldest
row so it names its speaker. Rows without a speaker start where the
name column does; errors lead with `✕` for the same `NO_COLOR` reason.

A row on a different local date from the dated row before it is led
by a day divider, `── Wed 2 Dec ──` (the year added only when it
changed), so a backfill from yesterday does not read as today. The
divider is drawn as part of that row's lines, not held as a row, so it
costs the cap nothing and `Rows()` never shows it. The first row held
is compared with `SetToday`, the date the UI launched on, so a session
opening on a backfill that is all yesterday's says so; the transcript
still never reads the clock. A cap trim redraws through the new
first dated row, which then compares with that date too. `Unread`, `Gap`, `Reconnected`
and a zero `At` are skipped on both sides: they are stamped when
something happened to the reader, and a reconnect's divider arrives
stamped now ahead of a backfill that may reach back past midnight. A
divider also breaks grouping, so the row under it names its speaker.

Below 60 columns rows fall back to the inline `<name> body` layout,
wrapped to the full width with no grouping. Message HTML draws with
`render.FromTheme`, so links, code and emotes follow the theme.

## The anchor

A reveal, a timestamp toggle, or a new width changes how many screen
lines each row takes, so the reader's place is held as an `anchor`: the
bottom (following), or the row under the top of the screen plus lines
into it. Every mutation calls `locate` first and `show` restores the
anchor after; the cap trim shifts the anchored row by however many
rows fell off. `within` is clamped to the row's new height so a row
that shrank does not push the screen into the row after it.

`Append` renders only the new row and extends the line table; a toggle
or a new width rebuilds every row. A height-only `Resize` (the
completion list opening or closing) keeps the content and reclamps:
`viewport.SetHeight` (bubbles v2.2.1) does not, so a reader at the
bottom stays there and one left past the bottom by a shrink snaps
back.

The viewport keeps the line slice it is handed, so `show` gives it a
clone; later appends must not reach into its copy. `maxLineWidth`
inside `SetContentLines` walks every line, so a sized append is O(rows)
in the viewport even though the transcript's own work is one row. The
cap (`MaxRows`, 2000) bounds that.

## Testing

Tests drive the interface (`Append`, `Resize`, `SetOptions`, `PageUp`,
`Follow`, `View`) and read `Following()` and `Rows()`. The two internal
seams the tests do use are `locate` (which row is under the top) and
the viewport's offset, for the reclamp cases that need to stand one
line above the bottom. Styling is compared with ANSI stripped, as
everywhere else.
