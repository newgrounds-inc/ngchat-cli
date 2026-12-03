# `internal/theme` — colors by role

A `Theme` carries the DaisyUI roles the web client's `styles.css`
declares (base, primary, secondary, accent, neutral, info, success,
warning, error) plus the chat-only `Username`. Ten are built in, five
per kind: `ngchat` and `classic` are sRGB copies of the site's two
blocks, the other eight are the CLI's own. `NGCHAT_THEME` picks one by
name; unset, the UI starts in `Default` and switches to `DefaultLight`
if the terminal answers its background query with a light color. See
ADR 0005 and ADR 0013.

`Light` is what a theme is for, more than its Base100: the chat screen
draws every role on the terminal's own background, so a theme is
graded against several real backgrounds of its kind
(`TestRolesReadOnTerminal`), never its own. A new theme with `Light`
set wrong will pass or fail against the wrong set.

The UI builds every style once from a theme (`newStyles`) and names
roles, never colors, so a theme is a copy of numbers.

Colors are exact; Bubble Tea's renderer downsamples them to the
terminal and drops them under `NO_COLOR`. The exception is ANSI-16
(`TERM=xterm`, no `COLORTERM`): downsampling there collapsed the warm
roles into one red, bar and names alike. `Theme.ForProfile` swaps in a
hand-picked 16-slot palette for that profile only, `ansi16` for every
dark theme and `ansi16Light` for every light one, and `cmd/ngchat`
applies it with the profile detected from the
same stdout and environment the program renders with. A new role needs
a slot there too, and `TestANSI16KeepsRolesApart` is where to say which
roles must not share one (it checks both tables). That is why the status bar
and mention highlight also carry Reverse: the attribute survives where
the color does not. The terminal's background is never painted.
