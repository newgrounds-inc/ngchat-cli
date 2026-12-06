# Roadmap

What `v1.0.0` deliberately leaves out, and what is planned after it.
Decisions with tradeoffs get an ADR when they land; this list is only
the intent.

## Not in v1.0.0

- Channel switching (there is one channel, `general`)
- Re-login after a mid-session sign-out (the run exits and says `run
  ngchat login`; a first run's login is in the TUI, ADR 0012)
- Images and emote sprites: NG emotes render as `:code:`, since the
  site marks them up as CSS sprite classes with no image URL. Unicode
  emoji are plain text and already render; `:shortname` completes
  them from an embedded catalog.
- Sound playback
- Embeds: the `messageEmbeds` frame and the `embeds` field on messages
  are not decoded; a link-preview line under the message is the
  plausible TUI shape
- Markdown composition (`isMarkdown` on outbound messages)

## After v1.0.0

- **Kitty graphics** for memes and emote sprites. The protocol supports
  frame-based animation (kitty 0.20+), so GIF and APNG play in kitty
  itself; Ghostty and WezTerm draw stills. Needs an emote code→image
  source from the site and a URL fetch path in the render layer.
- **Soundboard**: first the narrated `X played Y` line and `sfx`/`/sfx`
  completion (catalog in upstream `src/shared/soundboard.ts`, same
  generate-and-embed path as emotes and emoji); real audio investigated
  later with `CGO_ENABLED=0` as a hard constraint on the static binary.
  Until then the narrated line shows for a sound nobody heard: upstream
  tags it with `triggerId` so a client that drops
  `playSoundboardTrigger` can hide the row too, and this client decodes
  neither.
- **More completion sources**: bare-word nick completion at line start
  (irssi style, lowest priority); semantic emote search (`eme`, hitting
  the site's rate-limited search endpoint with a 250 ms debounce and
  429 handling, plus dimmed `conveys` descriptions in emote rows if
  ever exposed as static data); and giphy/youtube triggers once the
  terminal can preview them.
- **A `-plain` mode** for screen readers: no alternate screen and no
  redrawn status bar, each message printed once as a line, so the
  terminal's scrollback and a reader's speech queue both work. Today's
  view redraws the status bar on every typing event and the splash at
  30 fps (README, Accessibility).
- **A config file** (`$XDG_CONFIG_HOME/ngchat/config.toml`) for
  persistent settings (`NGCHAT_THEME`, `NGCHAT_SPLASH`,
  `NGCHAT_NO_SPLASH`, `NGCHAT_TIMES`); until then the environment is
  the config.
- **More splash art**: the NG tank on its sunburst as a second `Art`
  (rendered from the PWA icon in dual-color half-blocks), composed
  above the wordmark when the terminal has truecolor and room.
- Homebrew tap once Releases are steady.
- **Sign and notarize the macOS binaries** (Developer ID). Today
  Gatekeeper refuses a browser-downloaded binary until the user runs
  `xattr -d com.apple.quarantine`; found on the macOS pass for
  `v1.0.0-rc.9`. Needs an Apple Developer account and the signing
  identity in the release workflow.
- **Authenticode-sign the Windows binaries.** Today SmartScreen
  blocks a browser-downloaded `ngchat.exe` opened from Explorer
  ("prevented an unrecognized app from starting") until the user picks
  Run anyway; found on the Windows/arm64 pass for `v1.0.0-rc.10`.
  Needs a code-signing certificate and a signing step in the release
  workflow.

## Deepening candidates

From the September 2026 architecture review. Candidate 1, the
transcript package, landed as ADR 0007; candidate 2, the shared
"prepare a run" step (`internal/run`), as ADR 0008. The rest, in the
order worth taking them:

- **Fold the composer out of `Model`** (strong). Twenty methods and
  five fields exist only because the completion list's state is split
  between `completionState`, the draft and `Model.height`;
  `clampWindow`'s doc comment lists every caller that must reclamp.
  `composer` (the wrapping draft and its recall) is the start: once it
  also owns the engine and the open list, it takes a key and a
  spare-row count. ADR 0006's pure engine is untouched.
- **`client.Event` as a closed set** (worth exploring). Today it is
  `{Msg any, State, Gap, Backfill, Err}` with the co-occurrence rules
  in comments; `ui.handleEvent` and `cmd/smoke` each re-do the same
  14-way type switch and the UI holds 23 `protocol.*` references. If
  the client emitted classified, sanitized chat events, a protocol
  change (ADR 0002) would stop at `client`, and `Init`/`waitEvent`
  (0% covered) could be driven through `Update`.
- **Inject a clock into `client.session`** (speculative). The renewal
  budget and reconnect backoff read real time, so the suite spends
  ~5 s in sleeps and `quietFor(200ms)` silences. Shape is fine; only
  the clock needs a seam.
