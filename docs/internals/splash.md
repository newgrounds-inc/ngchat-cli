# `internal/splash` — the opening screen

Two seams (ADR 0005):

- `Art`: a monochrome pixel bitmap drawn two pixels per row with
  half-block glyphs. Today the "NG CHAT" wordmark from a 5×7 font,
  scaled by `Fit` to the largest of 1–4 that fits.
- `Effect`: a pure function of elapsed time (`Frame(art, stage, palette, t)`)
  whose timing is fixed so a wider terminal is not a slower splash.

`Stage` gives an effect the full terminal canvas (`W × Rows` cells,
`W × 2*Rows` pixels) with the wordmark anchored at `(ArtX, 2*ArtRow)` so
beams, stars, rain, and grids can cross the viewport, while `TightStage`
pins a tight box when the wordmark sits above the login form.

`canvas` renders pixels into dual-color half-blocks (`▀` with `fg` top
and `bg` bottom when pixels differ, `█` when equal) plus optional 1-cell
background/foreground glyph overlays.

A `Palette` of eight theme-derived roles (`Ink`, `Hot`, `Warm`, `Spark`,
`Cool`, `Phosphor`, `Dim`, `Bg`) is mapped from the theme, so an effect
never sees a theme. `Bg` is used solely to fade foreground particles
toward the terminal background, never as a full-screen background fill.

Twelve built-in 80s/90s effects (`crt`, `dither`, `drop`, `fire`,
`laser`, `matrix`, `outrun`, `plasma`, `shatter`, `slitscan`, `vhs`,
`warp`) are registered in `All` / `Names` / `Lookup` / `Random`. By
default `ngchat` picks one at random on launch (`-splash` and
`NGCHAT_SPLASH` select a specific one or `none`), and
`go run ./cmd/demo -splash-gallery` showcases all twelve live.

How the UI runs the splash (timing, skip keys, small terminals) is in
`ui.md`.
