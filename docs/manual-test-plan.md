# Manual test plan for the public launch

Status: draft 2026-09-02
Owner: Brendon C.
Related: `docs/roadmap.md`, ADR 0001, ADR 0003

Automated tests cover the protocol, the login flow against fakes, and
the rendering. What they cannot cover is a real terminal on a real OS
with a real keyring, so this is the hands-on pass before the repo goes
public. Run the whole of section 1 on every platform; the rest is
"once anywhere" unless a row says otherwise.

Platforms in hand: Linux/amd64, macOS/arm64, Windows/amd64 (VM),
Windows/arm64 (VM). Tick a box per platform where it says (each).

Use the dev stack throughout so bans and kicks are harmless (it is
internal to NG staff; outside the company this plan runs against
production, where they are not):

```sh
export NGCHAT_WS_URL=wss://chat.newgrounds-d.com/ws
export NGCHAT_SITE_URL=https://www.newgrounds-d.com
export NGCHAT_ROUTING_COOKIE='serverid=<backend>'
```

`<backend>` is the dev backend your stack runs on; see `docs/smoke.md`.

On Windows (PowerShell) that is `$env:NGCHAT_WS_URL = '...'` and so on.

Run with `-debug` for anything involving renewal, reconnects, or
refusals; the log is the evidence when something looks wrong. It
redacts tokens and cookies but keeps chat text, so do not attach one
to a public issue without reading it.

## 1. Install and first run (each platform)

- [x] Download the platform archive from the CI snapshot artifact (or a
      draft release), verify it against `checksums.txt`
      (`sha256sum -c`, `shasum -a 256 -c` on macOS, `Get-FileHash` on
      Windows), and extract it. The archive holds the binary, LICENSE,
      README.md and CHANGELOG.md.
- [x] `ngchat -version` prints the version, not `dev`.
- [x] macOS only: extract with Finder (Archive Utility), not `tar`, and
      run the binary. Gatekeeper may refuse an unsigned, quarantined
      binary; note the exact wording. If it refuses, the README needs
      a `xattr -d com.apple.quarantine ngchat` line and signing goes on
      the roadmap.
      Refused on macOS/arm64, `v1.0.0-rc.9`, 2026-11-29: "“ngchat” Not
      Opened. Apple could not verify “ngchat” is free of malware that
      may harm your Mac or compromise your privacy." Archive Utility
      carries the quarantine flag onto the binary, and a shell run is
      killed too (exit 137); the binary is ad-hoc signed only. After
      `xattr -d` it runs from Finder and the shell, and logs in. README
      and roadmap updated.
- [x] `ngchat` with nothing stored plays the splash with a login form
      under the wordmark: identity, then password (masked, identity
      kept above it), then a code. After login the caption walks
      `signing in…` → `connecting…` → `joining #general…` and the chat
      opens; `logged in as` is in the transcript (ADR 0012).
- [x] Keyring took the credential: macOS Keychain Access shows an
      `ngchat` item; Windows Credential Manager shows one under Windows
      Credentials; Linux with a Secret Service shows it in Seahorse or
      KeePassXC. On a headless Linux box you get `no OS keyring
      available` once and `~/.config/ngchat/credentials.json` with mode
      `0600` instead.
      macOS/arm64, `v1.0.0-rc.9`, 2026-11-29: the login keychain holds
      service `ngchat`, account `ng_remember`, with no file fallback;
      `ngchat logout` removes it.
      Automated where a keyring is present:
      `go test -tags keyring -run TestKeyringRoundTrip ./internal/auth`
      does the same store, load and delete through `Store` on a
      throwaway slot (`docs/internals/auth.md`). It does not replace
      the headless-Linux fallback check above.
- [x] Second run: no prompt, straight into the channel.
- [x] `ngchat logout` prints `credentials cleared`, the keyring entry
      is gone, and the next run prompts again.
- [x] `ctrl+c` in the TUI exits, the shell prompt comes back with the
      screen restored (no alt-screen residue, cursor visible, colors
      reset, keyboard echo working). Type a command to confirm.

## 2. Login edge cases (once, any platform)

- [x] Email address at the identity prompt works the same as a
      username.
- [x] Wrong password re-asks the password with the site's message; the
      identity is not asked again.
- [x] Empty password returns to the identity prompt with the previous
      entry as the default (Enter keeps it). No request is sent (check
      the site's login limiter does not tick).
- [x] Account without an authenticator: the code arrives by email and
      is accepted.
- [x] Account with TOTP: the six-character code is accepted; a recovery
      code (longer) at the same prompt is accepted and consumed.
- [x] Three wrong codes restart from the password step.
- [ ] Let an emailed code go stale (or use one from an earlier
      attempt): the flow restarts from the password step, not a crash.
- [x] Lockout after repeated wrong passwords: ngchat exits with the
      site's message and a non-zero status.
- [x] `ctrl+c` at any prompt exits quietly with status 130 and no error
      text.
- [x] Same at the TUI form, and `esc` at the password goes back to the
      identity with the previous one as the default. A terminal too
      small for the wordmark still shows the form; `-no-splash` shows
      it over a still wordmark.
- [x] Log in, then change the password on the site (or log out every
      device): the next run says signed out and prints `run ngchat
      login`; no reconnect loop, no repeated mint attempts (the
      service-token limiter is 10/min and a loop would lock the
      browser out too).
- [x] Upgrade path: a v0.1.0 install with a stored cookie header. The
      new binary prints that the old cookie was removed and prompts for
      login once.

## 3. Entry gate and moderation (once, needs a second account and a mod)

Each refusal must show the server's notice on exit, never a blank
screen or a reconnect loop.

- [ ] Non-supporter account: notice on exit.
- [ ] Unvalidated e-mail: notice on exit.
- [ ] Under-18 account: notice on exit.
- [ ] Site-banned account: notice on exit.
- [ ] Channel-banned account (and an alt of one, if the server has the
      rule): notice on exit, no reconnect.
- [ ] Kicked while connected: transcript shows `disconnected:` with the
      mod's reason, TUI stops, exit is clean. The client side is
      automated (e2e `TestExitPaths/kicked`); this row is for a real
      mod's kick.
- [ ] Ban while connected, then reconnect: refused with the notice.
- [ ] Idle timeout: stay silent for the server's idle window; the stop
      reason is `idle timeout` and there is no reconnect.
- [ ] After the hourly renewal (section 6) revalidates with a changed
      rank, the `/` command list follows: a promotion shows the
      newly-available commands, a demotion hides them, with no
      reconnect needed.
- [x] `/k` as a mod shows `/kick (k)`. Automated: e2e
      `TestRenewalInPlace` (after a promotion).

## 4. Chat basics (each platform; this is the terminal-dependent part)

- [ ] Send a message; it appears with your name in the self color; the
      other client sees it.
- [ ] Receive bold, italic, a link, an emote (`:code:` text), a
      spoiler (hidden bar; `ctrl+s` reveals and hides all of them).
- [ ] A very long message wraps inside the viewport; no horizontal
      scroll, no status bar pushed off the bottom.
- [x] Emoji and CJK in a message: widths correct, no misaligned rows.
      On `v1.0.0-rc.9` paste inserted nothing (the UI dropped
      `tea.PasteMsg`), which blocked this row on macOS; fixed after rc.9
      and pinned by e2e `TestBracketedPaste`. Passes on macOS/arm64,
      `v1.0.0-rc.10`.
- [x] Send `:wave_tone2:`: one skin-toned hand. Hand plus a color
      swatch means the terminal does not shape modifiers (VS Code's
      terminal does this; `printf` of the bytes shows the same), not a
      client bug; see `docs/internals/render.md`.
- [x] Resize the terminal narrower and wider: the transcript reflows,
      the status bar stays one line, the input stays at the bottom.
      Automated: e2e `TestResizeReflows` (CI on all three OSes).
- [x] Links are clickable (OSC 8) in a terminal that supports it, and
      the visible URL is still readable in one that does not.
      Ghostty on macOS: cmd+click opens it (a plain click does not).
- [ ] `/me`, `/slap`, `/roll` render faint with `*` in the name
      column; a server message renders faint.
- [ ] At 60 columns or wider: names right-aligned in one column, long
      messages wrap under their own text, a second message from the
      same speaker leaves the name blank, mentions and DMs carry a `▌`
      bar on the left, and an error leads with `✕` (check under
      `NO_COLOR=1` too). Narrower than 60: `<name> text` as before.
- [ ] Someone joining and leaving within ten seconds shows one centered
      `── name joined · left ──` row, not two.
- [ ] A DM to you shows the `[DM]` prefix and rings the bell.
- [ ] Typing indicator: the other client typing shows `name typing…`
      in the status bar and clears.
- [ ] The mouse wheel and `↑`/`↓` scroll the transcript a line at a
      time; text selection and cmd+click on links still work (the app
      never captures the mouse). With the completion list open, the
      arrows move the highlight instead.
- [ ] `pgup`/`pgdn` scroll the transcript; new messages while scrolled
      up do not yank the view.
- [ ] Scrolled up, the help row reads `↓ more messages below · end to
      jump`, then `↓ 2 new · 1 mention · end to jump` as messages
      arrive; `end` returns to the bottom and the hints come back.
      Typing a character, or sending, also returns to the bottom.
- [ ] The window title reads `ngchat · #general`. Switch to another
      window, have the other client post twice: the title reads
      `(2) ngchat`, then `(@1) ngchat` after a mention, and a desktop
      notification shows the mention (iTerm2, WezTerm, Ghostty;
      `-quiet` sends none). Back in the window, the title resets and a
      `── new since HH:MM ──` divider sits above the first missed
      message.
- [ ] Scrolled up next to a spoiler, `ctrl+s` and `ctrl+t` keep the
      same row at the top of the screen (rows above grow or shrink; the
      view does not jump to the bottom).
- [ ] `ctrl+t` shows `HH:MM` local-time prefixes; toggles off again.
      `NGCHAT_TIMES=1 ngchat` opens with them on.
- [ ] Joining when the backfill spans midnight (or the clock passing
      midnight mid-session): a `── Ddd D Mon ──` divider sits above the
      first row of the new day, and that row names its speaker. A
      quiet room whose whole backfill is from an earlier day opens with
      that day's divider at the top.
- [ ] `esc` does nothing (it used to quit).
- [ ] `/quit` and `ctrl+d` on an empty line both leave, nothing posted
      to the room; `ctrl+d` mid-draft deletes forward instead. The
      shell shows `left #general · ngchat login/logout · -debug for a
      log`.
- [ ] `home` on an empty line jumps to the oldest message; with a draft
      it moves the cursor to the start of the line.
- [ ] A long draft wraps at word boundaries, growing to 5 rows and
      then scrolling inside them; the transcript shrinks to make room
      and grows back on send. A multi-line paste arrives as one line.
- [ ] Past 4500 characters the help row ends in a `4500/5000`
      counter, reversed at the limit.
- [ ] Send two messages, type a draft, then `ctrl+p` twice shows them
      newest first; `ctrl+n` walks back to the untouched draft.
- [ ] Type a long draft, clear it with `ctrl+u`, then `ctrl+z` brings
      it all back with the cursor where it was and `ctrl+y` clears it
      again. A typed word undoes as one step. After a send, `ctrl+z`
      does nothing, and it never suspends the process to the shell.
- [ ] At 60 columns the help row ends `/keys · ctrl+c quit` with no
      cut word,
      and the status bar names you after the connection state.
- [ ] MOTD renders once below the backfill on join, and is not
      repeated after a reconnect unless the server changed it.
- [ ] `/` alone lists every command you may use, `/help`, `/who`,
      `/me`, `/away`, `/back` first and the rest alphabetical, each
      with its description dimmed; the header's `+N more` counts all
      of them.
- [ ] `/who` + `enter` runs it on one press (the list closes and the
      roster prints); so does `/help`. `/hel` + `enter` only completes
      to `/help `.
- [ ] `/k` as a regular user shows only `/keys`; `/ki` shows nothing.
- [ ] `f1`, and `/keys` + `enter`, print the key card in a `keys` box
      (nothing posted to the room); pressed while scrolled up, the view
      comes down to it, and asking again adds no second card. At 60
      columns the descriptions that wrap stay in their column.
      `ngchat -help` lists the same keys.
- [ ] Accepting a candidate matched by an alias (e.g. `airhorn` for
      `/ah`) inserts the full canonical name, never the alias.
- [ ] `hi /k` (a `/` mid-line, not the first character) opens nothing.
- [ ] Move the cursor into the middle of a typed name (e.g. `/ki|ck`,
      cursor after "ki") and accept: only the span up to the cursor is
      replaced, and the "ck" typed after the cursor stays in place
      after the inserted text.
- [ ] Typing `ngaho` opens the emote list with `ngaHoldup` first;
      `enter` accepts it, leaving `ngaHoldup ` in the line with no
      other delimiter.
- [ ] `nga` opens the emote list at three characters; ordinary words
      like `ngl` and `tfw`, which no emote starts with, open nothing.
- [ ] `esc` on a word that opened the emote list keeps it quiet while
      you keep typing the same word, and it opens again on the next
      new word.
- [ ] Typing `:smi` opens the emoji list with `:smile:` first; `enter`
      accepts it, leaving `:smile: ` in the line.
- [ ] The glyph column lines up for emoji-presentation glyphs: eyeball
      `:woman_lifting_weights_tone1:` (a skin-tone glyph) and
      `:detective:` (one of a handful the terminal may render
      narrower than the column expects) against an ordinary row like
      `:smile:`.
- [ ] `:)`, `:D` and `:-)` open nothing.

- [x] The splash: the wordmark sweeps in over about 1.5 s, holds until
      online, then the chat screen replaces it with no residue. Any key
      skips it. `ngchat -no-splash` and `NGCHAT_NO_SPLASH=1` go straight
      to chat. A window narrower than 40 columns shows no splash.
- [x] Colors match the site: orange status bar with dark text, soft
      gold names, copper `@mods`, your own name blue, gold-on-dark
      mention highlight, red `[DM]`. `NGCHAT_THEME=classic` turns names
      NG gold and the bar the legacy orange; `NGCHAT_THEME=nope` exits
      at once naming the valid themes.
      macOS/arm64, Ghostty: default theme matches, and `nope` exits 1
      naming `classic, ngchat`. `classic` checked on rc.10.
- [ ] A light terminal profile with `NGCHAT_THEME` unset opens in
      `ngchat-light` (dark-orange bar, olive-gold names readable on
      white); a dark profile opens in `ngchat`. Each of the ten themes
      is readable on a terminal of its kind. With `TERM=xterm` and no
      `COLORTERM` on a light profile, names are gray, not yellow. The
      `> ` prompt and the cursor are dark and plain to see, in the
      message input and in the login form.

## 5. Roster and mentions (once, two clients)

- [ ] Status bar count matches the site's user list.
- [ ] Wide terminal (110+ columns): live roster pane opens beside the
      transcript (`MODS`, `HERE`, `AWAY`), shows `✎` while someone types,
      shows compact away reasons, and `ctrl+r` hides/reopens it (and
      toggles it down to 60 columns, doing nothing below 60); text
      selection and `cmd+click` on links still work.
- [ ] `/who` lists names, mods marked `@`, away users dimmed with their
      away message. It is handled locally and never sent.
- [ ] Join and part from the other client update the count and add
      faint event rows.
- [ ] Set away on the other client: the roster and `/who` reflect it;
      an away row appears.
- [x] A mention (`@you`) is highlighted and rings the bell; `-quiet`
      keeps the highlight and drops the bell. Automated: e2e
      `TestTruecolorBaseline`, `TestQuietDropsTheBell`.
- [ ] Reconnect (section 6) with a mention in the backfill: highlighted
      but silent.
- [ ] The notifications inbox replays on the first subscribe only
      (newest 10, faint); a reconnect does not replay it.
- [ ] `@` alone opens a list of everyone in the room but you,
      alphabetical, away users dimmed.
- [ ] `@al` narrows the list and `tab` cycles the highlight.
- [ ] `enter` inserts `@name ` and sends nothing until `enter` is
      pressed again.
- [ ] `esc` closes the list, and typing more into the same word does
      not reopen it.
- [ ] The other client joining or leaving shows up in the next list you
      open, with no restart needed.
- [ ] A 40×8 window previews the highlighted candidate in the input
      line instead of drawing a list.

## 6. Renewal and reconnect (once, `-debug` on)

- [ ] Renewal: with the dev site's `APP_JWT_CHAT_TTL` at 180 seconds,
      sit for 5 minutes. The debug log shows `revalidate` →
      `reauthenticate` → `revalidated` about every 70s, no
      `reconnecting`, no gap row, and the status stays `online`.
      The client side is automated (e2e `TestRenewalInPlace`, against
      a fake); this row is for the real server's revalidate.
- [ ] Renewal at the real TTL: sit for 65 minutes on the normal dev
      TTL. Same expectation, once.
- [ ] Drop the network for 10 seconds (Wi-Fi off, VM adapter
      disconnected): status shows `reconnecting… retry in Ns` counting
      down, never the raw dial error; backoff doubles in the log up to
      30s, then `online` again; messages sent by the other client
      during the drop appear from the backfill under a faint
      `── reconnected HH:MM ──` divider, no gap row. A dropped socket,
      the first backoff steps and the overlapping backfill are
      automated (e2e
      `TestOutageBacksOffAndRecovers`); a real network drop and the
      30s cap are not.
- [x] Drop the network for long enough that more than 25 messages are
      sent meanwhile: the gap divider `── reconnected · older
      messages missing ──` appears exactly once, across the width.
      Automated: e2e `TestGapRowOnceForMissedMessages`.
- [x] Laptop sleep and wake (lid closed 5 minutes): reconnects on its
      own, no stuck `connecting…`.
      macOS/arm64, `v1.0.0-rc.10`, 2026-11-29: after about 5 minutes
      asleep, the read deadline fired on wake, the client reconnected
      after 1s and was subscribed again 2s later (`-debug` log).
- [x] Kill the dev chat server (or the WebSocket via the proxy): the
      client backs off and recovers when it returns. Automated: e2e
      `TestOutageBacksOffAndRecovers`.

## 7. Exit hygiene and the debug log (each platform)

The first four rows run in CI on Linux, macOS and Windows amd64 (e2e
`TestExitPaths`, `TestDebugLogHonorsXDGStateHome`), and on Windows
arm64 (`windows-11-arm`) without `-race`, which does not support
windows/arm64. Before that runner was added the suite passed by hand
on Windows/arm64 (Parallels, Go 1.27.4) at `1e364d8`, 2026-11-29, in
about 20s; only the Linux-only XDG test skips.

- [x] `-debug` prints `debug log written to <path>` as the last line on
      exit, on every exit path: `ctrl+c`, kicked, signed out, denied.
- [x] The path is right: `~/.local/state/ngchat/debug.log` on Linux
      (`$XDG_STATE_HOME` if set), `~/Library/Logs/ngchat/debug.log` on
      macOS, `%AppData%\ngchat\debug.log` on Windows. Mode `0600` on
      Linux and macOS.
- [x] Grep the log for `token`, `Bearer`, `ng_remember`, `XSRF`,
      `newgrounds_session`: every value is redacted. Heartbeats are
      absent.
- [x] Exit status: 0 on `ctrl+c`, non-zero on denied and signed out.
- [x] The terminal bell actually sounds (or flashes, per terminal
      setting) on this platform.
      macOS/arm64, `v1.0.0-rc.10`, 2026-11-29: the bell rings.
      Windows/arm64 and amd64, `v1.0.0-rc.10`: the bell sounds.

## 8. Terminal matrix

One row per terminal you have. Note bell, OSC 8, colors, and `ctrl+s`
(some terminals eat it as XOFF flow control: if the screen freezes,
`ctrl+q` resumes and the README needs a note for that terminal).

- [ ] Linux: kitty, Ghostty, GNOME Terminal, inside tmux (OSC 8 needs
      `allow-passthrough` or tmux 3.4+; bell depends on
      `bell-action`).
- [x] macOS: Terminal.app (no OSC 8, bell as flash by default), iTerm2,
      Ghostty.
      macOS/arm64, `v1.0.0-rc.10`: Ghostty and Terminal.app both pass
      bell, colors and `ctrl+s` (no XOFF freeze). OSC 8 works in
      Ghostty (cmd+click), not in Terminal.app, as expected. iTerm2
      skipped (not installed).
- [x] Windows: Windows Terminal with PowerShell and with cmd.exe;
      legacy conhost (expect degraded colors, note what breaks); inside
      WSL as a Linux binary for comparison.
      Windows/arm64 and amd64, `v1.0.0-rc.10`: Windows Terminal
      (PowerShell, cmd.exe) and conhost all work, and OSC 8 links open
      on ctrl+click. In cmd.exe set the dev-stack vars as
      `set "NAME=value"` (quotes around the pair). WSL skipped for
      v1.0.
- [x] `NO_COLOR=1`: still readable, no raw escape codes on screen; the
      status bar and mention highlight are still reverse-video bars,
      and the splash still sweeps in monochrome. Automated: e2e
      `TestNoColor`.
- [x] `TERM=dumb ngchat`: plain text throughout (no bars, no bold), no
      raw escape codes on screen, splash still legible. Automated: e2e
      `TestDumbTerminal`.
- [x] A 256-color terminal (`TERM=xterm-256color` without
      `COLORTERM`): the theme downsamples to nearby colors, nothing
      turns default-white. Automated: e2e `TestANSI256`.
- [ ] A 16-color terminal (`TERM=xterm` without `COLORTERM`): the
      status bar is black on yellow, the mention bar a brighter yellow,
      and names (gold), mod names (magenta) and `[DM]` (red) are three
      different colors, also where bold draws bright. Automated: e2e
      `TestANSI16`.
- [ ] Emoji completion's glyph column (type `:smi`): glyphs render and
      the shortname column lines up for ordinary rows on each terminal
      above; also eyeball `:woman_lifting_weights_tone1:` and
      `:detective:` and note which terminal, if any, renders either
      narrower than the column expects.
      macOS: Ghostty lines up. Terminal.app pads ZWJ and skin-tone
      sequences with extra spaces, in the list and the transcript: it
      does not report DEC 2027, so Bubble Tea measures per codepoint.
      Tracked in #12.

## 9. Windows specifics (both VMs)

- [x] arm64 build runs natively on the arm64 VM (not under emulation);
      amd64 build on the amd64 VM.
- [x] Windows Defender SmartScreen or antivirus does not quarantine the
      binary; if it does, note the wording for the README.
- [x] Credential Manager entry appears and `logout` removes it.
- [x] `ctrl+c` exits cleanly; the console is usable afterwards.
- [x] Window resize and maximize reflow correctly.
- [x] Unicode and emoji width (Windows Terminal handles it; conhost
      may not).

Both VMs, `v1.0.0-rc.10`, 2026-11-29: Windows/arm64 (Parallels) and
Windows/amd64 (QEMU/KVM). Every row above passes in Windows Terminal,
with PowerShell and with cmd.exe, and in legacy conhost; §1 passes on
both (`Get-FileHash` matches, `-version`, login, second run,
`logout`). Each binary's PE header matches its VM (ARM64 `0xAA64`,
x64 `0x8664`), so both run natively. SmartScreen blocks the binary when opened from Explorer
with the download mark ("Microsoft Defender SmartScreen prevented an
unrecognized app from starting") but does not quarantine it; the
README says how to get past it, and signing is on the roadmap.
Running from a terminal is not blocked. The keyring-tagged test
cannot run over SSH (Credential Manager refuses a network logon: "A
specified logon session does not exist"), so run it at the desktop;
it passes there on both VMs.

## 10. Release rehearsal (once, after the repo is public)

- [x] CI is green on `main` for all three OSes (Windows may be yellow),
      and the release workflow's Linux and macOS test job passed before
      GoReleaser ran.
      2026-11-29: `ci` green on `425d4d1`, all ten jobs, Windows
      included. The `v1.0.0-rc.10` release run finished both test jobs
      and `vuln` before `goreleaser` started.
- [x] Renovate opened its onboarding or first PRs and the config was
      recognized (no "onboarding" PR asking to create the config).
      Dependency Dashboard is #5; its first PRs (#4, #7, #9) opened
      against the existing `renovate.json`.
- [x] Private vulnerability reporting is enabled under Settings →
      Security; the "Report a vulnerability" button that SECURITY.md
      points to exists.
      Enabled per the repo API, 2026-11-29.
- [ ] `go install github.com/newgrounds-inc/ngchat-cli/cmd/ngchat@latest`
      works from a clean machine and `ngchat -version` reports the tag.
- [ ] Tag `v1.0.0`: the release has six archives plus `checksums.txt`,
      the checksums verify, the notes are grouped into Features and Bug
      fixes with docs and chores filtered out, and the footer links to
      CHANGELOG.md.
- [ ] `CHANGELOG.md` has `[1.0.0] - date` in place of `[Unreleased]`
      before the tag is pushed.
- [ ] The production endpoints work with no env vars set: unset the
      three dev variables and log in against www.newgrounds.com.
      