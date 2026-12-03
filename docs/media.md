# The README's GIF and theme screenshots

`docs/media/demo.gif` and `docs/media/themes/*.png` are recorded, not
drawn: [VHS](https://github.com/charmbracelet/vhs) types into a real
terminal running ngchat against `cmd/demo`, a made-up room on
loopback. No real account or server is involved, and the only real
person in the room is there on purpose (see below), so a recording
can go on a public page and be redone at will.

```sh
docs/media/record.sh           # the GIF and every theme
docs/media/record.sh demo      # only the GIF
docs/media/record.sh themes    # only the screenshots
THEMES="neon inkwell" docs/media/record.sh themes
```

It needs Go and Docker, nothing else: it builds static Linux binaries
of `ngchat` and `demo` and runs VHS from its pinned image
(`ghcr.io/charmbracelet/vhs`) with them mounted. A full run takes a
few minutes.

## What is where

- `docs/media/demo.tape` is the GIF's script: the splash, the room
  coming alive, a mention completed and answered with an emoji, then
  `/keys`. Its waits are timed against the room's timeline in
  `cmd/demo` (glimmerjack talks 3 s after joining, sparkplug joins at
  6 s, yurgenburgen's mention lands at 8 s); change one and check the
  other.
- `docs/media/theme.tape` is the template each screenshot is recorded
  from: joined, the mention in, the `@` list open.
- `record.sh` fills each tape's `@THEME@` with
  `go run ./cmd/demo -vhs-theme NAME`, a VHS terminal theme in that
  ngchat theme's own background and text colors. ngchat keeps the
  terminal's background rather than painting one, so a light theme
  recorded on VHS's default dark terminal would look broken.

## The demo room

`go run ./cmd/demo` is also useful on its own, for UI work without a
session on the real site. It builds ngchat from the checkout (or runs
`-ngchat PATH`), passes anything after `--` to it, and gives it a
throwaway home directory, so it never touches your keyring, config or
update cache. `NGCHAT_THEME`, `NGCHAT_NO_SPLASH`, `NGCHAT_TIMES` and
`NO_COLOR` pass through. Pass `-debug` after `--` and the home is
kept, with its path printed on exit, since the debug log is written
inside it.

What you send comes back as yours, `:shortname:` emoji included; `/me`
is echoed as an action and any other command gets a one-line notice.
The names in the room are made up, but for yurgenburgen, a real
Newgrounds user and ngchat regular, there on purpose. Check with
anyone real before putting them in it.

Keep the GIF under about 2 MB: GitHub serves it on every README view.
The current one is about 1.2 MB and 24 s long.
