# 0014. Draw static emotes using Kitty Unicode placeholders

The chat server sends emote spans with a shortcode. Upstream CSS
associates each code with a sprite crop, standalone picture, or still
from an animation. The transcript owns wrapping, scrolling, and spoiler
visibility. An image drawn at absolute screen coordinates would need to
repeat that layout every time the roster, composer, or viewport moves.

The transcript reserves two columns with a wide glyph inside a private
OSC 8 link. Wrapping moves the glyph as a unit. The UI replaces visible
markers with Kitty placeholder cells and sends each thumbnail once
through Bubble Tea. Session-scoped image IDs encode the foreground
color, so the UI enables this path only in true color after a matching
positive placeholder-feature reply. Direct Ghostty sessions use the
original graphics query because Ghostty 1.4.0 supports placeholders
and answers that query. A terminal that ignores the probe
can continue showing text indefinitely. The renderer deletes its own
images on exit. See the [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/#unicode-placeholders).

## Regeneration

Run
`NGCHAT_UPSTREAM=~/dev/ngchat go generate ./internal/emote` with
Python 3.9+ and ImageMagick's `convert`. The generator reads the local
checkout's two shortcode lists, adds `ngrandom`, and embeds the upstream
revision in the archive. Identical thumbnails
share one PNG. The CLI needs neither tool at runtime. Generator fixtures
run with `python3 -B -m unittest gen_test` in `internal/emote`.

A local Linux/amd64 release-style build with all 1,182 upstream codes
had 1,177 distinct thumbnails. The archive occupied 7,064,513 bytes,
and the stripped binary grew about 6.84 MiB over the pre-feature build.
The loopback demo builds with the `ngchat_demo` tag to include an original
test image. Run `go test -tags ngchat_demo ./internal/ui` to exercise
capability negotiation and the transcript with that image.
