# Ten themes, tuned for the terminal's background, light picked by asking

ADR 0005 ported the site's two themes and kept the terminal's own
background, accepting that a light terminal would degrade. It degraded
badly (issue 22): on white, usernames measured 1.9:1, the status orange
2.1:1 and the mention gold 1.8:1. The fix needed light themes, and once
the theme set was being opened up we wanted more than one of each kind,
including a cyberpunk one. That broke ADR 0005's premise that a theme
is "a copy of the site's CSS": the site has no light theme and no neon.

## Considered Options

- **Five dark and five light themes, designed for the CLI** — chosen.
  `ngchat` and `classic` stay copies of the site's numbers. The other
  eight (`neon`, `fathom`, `phosphor`; `ngchat-light`, `inkwell`,
  `orchard`, `orchid`, `newsprint`) are original palettes in the same
  roles. Because the chat screen never paints its background, each is
  tuned for a *kind* of terminal (`Theme.Light`) and graded against a
  spread of real backgrounds of that kind, not against its own
  Base100. `TestRolesReadOnTerminal` holds every theme to a 3.0:1
  floor per role on each, 4.5:1 for bar text, and a bar that stands
  off the background; the designed eight clear 4.5:1 everywhere.
- **Paint the background in the theme's Base100** — still rejected,
  for ADR 0005's reasons: switching surfaces after the splash, or
  painting every cell every frame, and fighting a user who picked a
  light terminal on purpose.
- **Adjust the two site themes until they pass on white** — rejected.
  The site's gold and copper collapse into one brown at the weights
  white needs, so a readable light ngchat is a different palette:
  `ngchat-light` pushes names olive and mods chestnut, and moves
  Error to crimson so it cannot pass for a DM in brand red.
- **Detect the background before the TUI, with lipgloss's query** —
  rejected. Lip Gloss documents it as for standalone use and points
  Bubble Tea programs at `BackgroundColorMsg`; it also puts the
  terminal in raw mode on its own, before the program does. Instead
  the UI starts dark and asks with `tea.RequestBackgroundColor`; a
  light answer swaps every style once (`ui.Model.setTheme`,
  `Transcript.SetTheme`), normally before the splash's first frame.
- **Ask even when `NGCHAT_THEME` names a theme** — rejected. A named
  theme is a choice; second-guessing it from the background would
  make `NGCHAT_THEME=neon` on a light terminal impossible to want.

## Consequences

- An unset `NGCHAT_THEME` is `ngchat` on a dark terminal and
  `ngchat-light` on a light one. A terminal that does not answer the
  query (or an e2e emulator) keeps `ngchat`.
- ANSI-16 terminals get `ansi16Light` for light themes: names in the
  palette's gray, self and inline code sharing Blue (Green washes out
  on white), and a black status bar, so emote codes lose their color
  there. Its slot ratios are measured from published palettes, not
  read from each terminal; the hands-on pass is the check.
- A new theme is a literal in `internal/theme` with `Light` set
  honestly; the contrast test grades it. The site's two remain copies,
  so their weaker reds (Accent and Error near 3.6:1 on `#282c34`) are
  fixed upstream or not at all.
- The first rows can briefly draw dark before the swap. Chat rows are
  redrawn, since they keep their HTML, not its colors. Event rows the
  UI rendered before the answer (away lines, the "while you were away"
  notice) keep the dark link and emote colors; that needs a terminal
  slower to answer than the chat server, and was not worth carrying
  HTML on event rows for.
