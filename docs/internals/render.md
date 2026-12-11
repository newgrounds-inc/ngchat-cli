# `internal/render` — HTML to ANSI, and the terminal boundary

The server ships finished HTML for each message, so this translates
tags rather than reimplementing the site's formatter; unknown tags
degrade to their text content. Emote spans become `:code:` unless the
transcript supplies a marker for an embedded thumbnail. Notifications
and the smoke harness always use the textual rendering. ADR 0014
describes how markers survive wrapping and reach the terminal.

## Colors come from the caller's palette

`Palette.Text` takes its code, link and emote colors from a
`Palette`, which `FromTheme` maps from theme roles (success,
secondary, primary). The package-level `Text` keeps the old ANSI
slots 11/12/13 for callers with no theme, such as `cmd/smoke`; the UI
and the transcript use the themed one.

## Every network string is hostile to a terminal

The server escapes for a browser, not a terminal, so `Plain`/`Line`
strip C0/C1 controls and bidi overrides from every network string that
reaches the screen:

- `Text` applies it to text and attributes. Entities are decoded by
  then, so `&#27;` is a live ESC.
- hrefs must be http(s) to become OSC 8 links.
- The UI, `FailError.Message`, and `cmd/smoke` call it on usernames,
  close reasons and site messages that never pass through `Text`.

## Emoji width

The server converts a shortname to its Unicode sequence inside a
`joypixels` span (`:wave_tone2:` becomes U+1F44B U+1F3FC), and `Text`
emits that text unchanged; no shortname parsing happens here. A
skin-tone or ZWJ sequence that reaches the screen as base glyph plus
a separate color swatch is the terminal not shaping the modifier,
not a split on our side: `printf` of the same bytes shows the same
thing. VS Code's terminal (xterm.js without its graphemes addon) is
the known case; kitty, Ghostty, WezTerm, foot, Terminal.app and iTerm2
combine it. Stripping the modifier for such terminals was rejected
because the only signal available (DEC 2027 support, which Bubble Tea
queries to choose its width method) is absent on terminals that
combine fine, so the fallback would lose tones where nothing is wrong.

Terminal.app combines joined emoji but can leave a visible gap after
them in the transcript and completion list. Bubble Tea waits for a
DEC 2027 mode report before switching to grapheme widths. The macOS
pass found the expected spacing in Ghostty. A supported way to select
the width method is tracked in
[Bubble Tea #1931](https://github.com/charmbracelet/bubbletea/issues/1931).

On Windows without `WT_SESSION`, `TERM_PROGRAM` or `TERM`, message text
uses the base digit, `#` or `*` for keycap emoji. Classic conhost can
display the keycap components in separate cells, displacing the roster
divider once per keycap on a vote line. Substituting before wrapping
keeps the transcript and console in agreement on the digit's width.
