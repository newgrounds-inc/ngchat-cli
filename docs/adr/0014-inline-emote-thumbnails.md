# 0014. Draw inline emotes in terminal cells

The server sends a shortcode in an emote span. The catalog associates
that code with a sprite crop, a static image or a still from an animation.
Completion shows the selected code's still. A transcript image uses the
same dimensions throughout loading and playback so the reader's anchor
survives the transition.

The transcript lays out image rows before wrapping. Private OSC 8 links
identify their cells through the viewport. Only visible cells become
terminal output. Kitty virtual placements follow those cells across
redraws. Herdr can draw two colored samples per cell while native
placeholder support is unconfirmed. True color is required. Cell sizes
come from the terminal's pixel-size report with a 10 × 20 estimate until
it arrives. Each image fits its native size, the available space and a
200 × 200 pixel maximum. See the [Kitty graphics protocol](https://sw.kovidgoyal.net/kitty/graphics-protocol/#unicode-placeholders).

## Animation and caching

The compiled index supplies the public filename, size and SHA-256 of each
animated original. The UI fetches visible transcript animations, up to
two concurrently, from the chat origin's `/emotes/` directory. An atomic
rename publishes verified bytes under `ngchat/emotes` in the user cache.
Failed downloads leave the still on screen. Popup previews use embedded
images and require no request.

The client composites GIF and WebP frames locally with their original
timing and loop counts. This also works in terminals that support still
placements but have no native animation commands. Removing the last
visible occurrence releases the decoded frames and terminal placement.
Hidden spoilers, notifications and the headless smoke harness never
schedule a download.

## Regeneration and demo

Run `NGCHAT_UPSTREAM=~/dev/ngchat go generate ./internal/emote` with
Python 3.9+ and ImageMagick. The generator reads both upstream shortcode
lists and the CSS, adds `ngrandom`, and records the upstream revision.
Identical previews share one entry. The generator retains an original
JPEG or WebP when it fits the target and is smaller than the derived PNG.
Run its fixtures with `python3 -B -m unittest gen_test` in `internal/emote`.

The loopback demo includes the original `ngaSmile` GIF so typing,
selecting and sending it works offline. It can also serve the remaining
animations from `NGCHAT_UPSTREAM` or a sibling `../ngchat` checkout.
