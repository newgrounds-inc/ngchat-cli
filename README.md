# ngchat

Newgrounds Chat, in your terminal. One static Go binary for Linux,
macOS and Windows; no browser, no Electron, no runtime to install.

![ngchat in a 100×23 terminal: #general with timestamps on, a spoiler
row, a highlighted mention, and the @-completion list open](docs/screenshot.png)

It joins `#general`, renders the server's formatted messages as ANSI,
shows who is around, pings you on mentions and DMs, tab-completes
names, commands, emotes and emoji, and renews its chat token in place
every hour, so an evening's session never drops. Emote sprites (Kitty
graphics) and channel switching are on the [roadmap](docs/roadmap.md);
[CHANGELOG.md](CHANGELOG.md) has what each release added.

## Install

Grab a binary from [Releases](../../releases), or:

```sh
go install github.com/newgrounds-inc/ngchat-cli/cmd/ngchat@v1.0.0-rc.13
```

Each release ships a `checksums.txt` next to the archives. It catches a
corrupt download, not a swapped one: it is published from the same
release as the archives and is not signed. Builds are reproducible
(`-trimpath`, fixed timestamps), so the way to verify an archive is to
build the tagged commit yourself and compare.

On macOS the release binary is not signed or notarized yet, so
Gatekeeper refuses one downloaded through a browser ("Apple could not
verify “ngchat” is free of malware…"), from Finder and from a shell
alike. Clear the quarantine flag once, in the extracted folder:

```sh
xattr -d com.apple.quarantine ngchat
```

On Windows the binary is not Authenticode-signed either. Opening a
browser-downloaded `ngchat.exe` from Explorer brings up SmartScreen's
"Windows protected your PC … prevented an unrecognized app from
starting"; choose **More info**, then **Run anyway**. Running it from
Windows Terminal is not blocked. To clear the download mark instead:

```powershell
Unblock-File .\ngchat.exe
```

`go install` builds locally and needs none of this. Until `v1.0.0` is
tagged, though, `@latest` resolves to the old `v0.1.0` scaffold rather
than the current release candidate, so name the version as above.

The Linux and macOS tests gate every release. Windows builds are
best-effort: they are published and CI runs the tests there, but nobody
exercises the TUI on Windows regularly, so use Windows Terminal and
report what breaks.

## Use

```sh
ngchat            # join #general
ngchat -quiet     # same, without the bell or notifications on mentions and DMs
ngchat -debug     # also write redacted frames to a log; path printed on exit
ngchat -no-splash # skip the opening animation (NGCHAT_NO_SPLASH=1 does the same)
ngchat -version   # print the version and exit
```

The first run asks, on a form under the logo, for your username or
email, password, and a two-factor code if your account uses one (a TOTP
recovery code works at the same prompt). If your account is set to log
in with email only, enter your email address at the first prompt.
Mistyped it? Press Esc, or Enter with no password, to go back.

`ngchat login` repeats that on demand, as plain prompts on the terminal
(handy for screen readers). `ngchat logout` logs this device
out on the site, so the stored cookie stops working everywhere, then
clears it locally; if the site cannot be reached it says so and exits
non-zero, because the cookie is still valid there.

NG Chat is a supporter-only feature. If your account is not one, ngchat
exits with the server's notice after connecting.

### What is stored, and where

Only the site's long-lived remember cookie is stored; it mints
short-lived chat tokens for you. Your password is never written to
disk. If the site refuses the cookie (you changed your password),
ngchat exits and asks you to run `ngchat login` again.

ngchat prefers the OS keyring: macOS Keychain, Windows Credential
Manager, or on Linux a Secret Service provider over D-Bus (GNOME
Keyring, KDE Wallet, or KeePassXC with its Secret Service integration
on). When none answers, it prints `no OS keyring available` and writes
the cookie to `~/.config/ngchat/credentials.json` with mode `0600`
instead. That is fine on a headless box or a server you alone log into;
on a shared desktop, set up a keyring and run `ngchat login` again to
move it.

A login is stored per site: pointing `NGCHAT_SITE_URL` at a dev stack
asks for a login there and never sends the production cookie to it.
Both `NGCHAT_SITE_URL` and `NGCHAT_WS_URL` must be `https`/`wss` unless
the host is loopback, and the chat host must be on the site's domain.

## In the terminal

- **Keys.** `/keys` lists them all in the chat, and so does `f1`
  where the terminal passes it on (GNOME Terminal keeps it for its own
  help); `ngchat -help` prints the same list. `ctrl+s` reveals
  spoilers, `ctrl+t` toggles timestamps, `pgup`/`pgdn` scrolls a page
  and `↑`/`↓` a line (so does the mouse wheel, in terminals that send
  it as arrows in full-screen apps, such as Ghostty), `end` jumps back
  to the newest message and `home` (on an empty line) to the oldest,
  and `ctrl+c`, `ctrl+d` on an empty line, or `/quit` leaves. Scrolled
  up while chat carries on? The help row turns into a banner counting
  what arrived below (`↓ 12 new · 1 mention · end to jump`); typing or
  sending follows again.
- **Away.** The window title is `ngchat · #channel`, and turns into
  `(3) ngchat`, or `(@1) ngchat` for mentions, while you are scrolled
  up or in another window. A `── new since 16:42 ──` divider marks
  where you stopped reading. Terminals that report focus (most do;
  tmux needs `focus-events on`) count while in the background too.
- **Tab completion.** `@` opens a list of who is in the room
  (`tab`/`shift+tab` or the up/down arrows move, `enter` accepts,
  `esc` closes; a window under about 9 rows previews the candidate in
  the line instead). `/` as the first character completes the slash
  commands your rank may use (aliases match, the full name is
  inserted). A word starting `ng…`/`tf…` completes NG "dank meme"
  emote shortcodes from an embedded list, and `:shortname` completes
  emoji from an embedded catalog, each row showing the glyph next to
  its shortname.
- **Slash commands.** `/who` lists who is in the channel (mods marked
  `@`, away users dimmed), and `/quit` leaves; both stay on your
  machine. Everything else (`/me`, `/slap`, `/dm`,
  `/roll`, ...) goes to the server, which parses it.
- **Mentions and DMs** are highlighted and ring the terminal bell.
  While the window is in the background they also send a desktop
  notification (OSC 9: iTerm2, WezTerm, Ghostty). `-quiet` keeps the
  highlight and drops the bell and the notification.
- **Links** are clickable in terminals that speak OSC 8 hyperlinks
  (kitty, foot, WezTerm, Ghostty, iTerm2, Windows Terminal, GNOME
  Terminal).
- **Emotes** render as `:shortcode:` for now; the site's classes point
  at CSS sprites, and sprites over the Kitty graphics protocol are on
  the roadmap.
- **Colors** follow the site's `ngchat` theme (orange status bar, soft
  gold names, copper mods, your own name in blue), or `ngchat-light`
  when the terminal reports a light background. `NGCHAT_THEME` picks
  one of ten instead: for dark terminals `ngchat`, `classic` (the
  legacy gold-on-black), `neon`, `fathom` and `phosphor`; for light
  ones `ngchat-light`, `inkwell`, `orchard`, `orchid` and `newsprint`.
  The terminal's own background is kept, so pick one of the right
  kind. `NO_COLOR` is honored.
- **The opening animation** ends on any key; `-no-splash` or
  `NGCHAT_NO_SPLASH=1` drops it, and a window under about 40×8 never
  shows it.
- **New releases.** Once a day at most, ngchat asks GitHub's public
  API whether a newer release is out and, if so, says so in one line
  under the history with the `go install` command for it. A release
  candidate hears about newer candidates; a stable release only about
  stable ones. Nothing is downloaded or replaced. The request carries
  only the version (`User-Agent: ngchat/<version>`); the answer is kept
  in the user cache directory (`~/.cache/ngchat/update.json` on Linux).
  `NGCHAT_NO_UPDATE_CHECK=1` turns it off, and a local build never
  checks.

## Accessibility

- **Motion.** The opening animation redraws the whole screen 30 times
  a second until it ends, a few seconds after connecting or on any
  key. `-no-splash` or `NGCHAT_NO_SPLASH=1` skips it.
- **Screen readers.** ngchat draws a full-screen view in the
  terminal's alternate screen, so the chat is not in the terminal's
  own scrollback, and the status bar redraws whenever someone starts
  or stops typing (and each second of a reconnect countdown), which a
  reader that follows screen changes may announce. There is no plain,
  line-by-line mode yet; it is on the [roadmap](docs/roadmap.md).
  `ngchat login` asks for your login as ordinary terminal prompts.
- **Color.** `NO_COLOR` is honored, and nothing is told by color
  alone: mentions keep a reversed bar, errors a `✕`, the message of
  the day its box. `NGCHAT_THEME` picks a theme (see Colors above).
- **Sound.** `-quiet` drops the terminal bell and desktop
  notifications; mentions stay highlighted.
- **Keys.** Everything is on the keyboard; `/keys` lists the keys.

## Development

Build and test against production, the default endpoints: there is no
public dev stack. Remember that a test run is a real session on the real
site. The site's chat-token limiter counts against your account before
it checks anything else, so a loop that re-mints locks your own browser
out of chat too, and a kick or ban earned while testing is a real one.
`NGCHAT_SITE_URL`, `NGCHAT_WS_URL` and `NGCHAT_ROUTING_COOKIE` exist so
Newgrounds staff can point a build at an internal stack; they do nothing
useful outside the company.

`NGCHAT_NG_COOKIE` (a raw cookie header) bypasses the stored login.
`go run ./cmd/smoke` runs the whole stack headlessly (mint, connect,
authenticate, subscribe, send) and prints event summaries, never
tokens; it is the right tool for protocol or auth changes, since the
TUI takes over the screen. [docs/smoke.md](docs/smoke.md) has the
details.

[AGENTS.md](AGENTS.md) is the map: commands, the package layout, and
a doc per package under [docs/internals/](docs/internals/). Vocabulary
is in [CONTEXT.md](CONTEXT.md), decisions in [docs/adr/](docs/adr/).
CI runs vet, the race tests, and a GoReleaser snapshot build on every
pull request and push to `main`; a `v*` tag reruns the Linux and macOS
tests and cuts a release. Security reports: see
[SECURITY.md](SECURITY.md).

## License

[MIT](LICENSE)
