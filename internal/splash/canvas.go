package splash

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
)

// cell is one terminal cell of a rendered frame.
type cell struct {
	glyph string
	fg    color.Color // nil for terminal default foreground
	bg    color.Color // nil for terminal default background
}

// canvas is a dual-color half-block pixel buffer of s.W × (2*s.Rows) pixels
// with optional single-width glyph overlays behind or in front of pixels.
type canvas struct {
	w, rows, h int
	px         []color.Color
	back       []cell
	front      []cell
}

func newCanvas(s Stage) *canvas {
	w := max(0, s.W)
	rows := max(0, s.Rows)
	h := 2 * rows
	return &canvas{
		w:     w,
		rows:  rows,
		h:     h,
		px:    make([]color.Color, w*h),
		back:  make([]cell, w*rows),
		front: make([]cell, w*rows),
	}
}

func (c *canvas) inPixels(x, y int) bool {
	return x >= 0 && y >= 0 && x < c.w && y < c.h
}

func (c *canvas) inCells(x, row int) bool {
	return x >= 0 && row >= 0 && x < c.w && row < c.rows
}

// SetPixel sets pixel (x, y) to col. Out-of-bounds or nil col is a no-op.
func (c *canvas) SetPixel(x, y int, col color.Color) {
	if col == nil || !c.inPixels(x, y) {
		return
	}
	c.px[y*c.w+x] = col
}

// Pixel returns the color at pixel (x, y), or nil if unlit or out of bounds.
func (c *canvas) Pixel(x, y int) color.Color {
	if !c.inPixels(x, y) {
		return nil
	}
	return c.px[y*c.w+x]
}

// DrawLine draws a Bresenham pixel line from (x0, y0) to (x1, y1) in col.
func (c *canvas) DrawLine(x0, y0, x1, y1 int, col color.Color) {
	if col == nil {
		return
	}
	dx := x1 - x0
	if dx < 0 {
		dx = -dx
	}
	dy := y1 - y0
	if dy < 0 {
		dy = -dy
	}
	sx := -1
	if x0 < x1 {
		sx = 1
	}
	sy := -1
	if y0 < y1 {
		sy = 1
	}
	err := dx - dy
	for {
		c.SetPixel(x0, y0, col)
		if x0 == x1 && y0 == y1 {
			break
		}
		e2 := 2 * err
		if e2 > -dy {
			err -= dy
			x0 += sx
		}
		if e2 < dx {
			err += dx
			y0 += sy
		}
	}
}

// SetBack places a 1-column glyph behind pixels at cell (x, row), drawn only
// when neither the top nor bottom pixel in that cell is lit.
func (c *canvas) SetBack(x, row int, glyph string, fg color.Color) {
	if glyph == "" || !c.inCells(x, row) {
		return
	}
	c.back[row*c.w+x] = cell{glyph: glyph, fg: fg}
}

// SetFront places a 1-column glyph in front of pixels at cell (x, row).
func (c *canvas) SetFront(x, row int, glyph string, fg color.Color) {
	if glyph == "" || !c.inCells(x, row) {
		return
	}
	c.front[row*c.w+x] = cell{glyph: glyph, fg: fg}
}

// Render encodes the canvas into c.rows ANSI-styled terminal lines, each
// exactly c.w cells wide.
func (c *canvas) Render() []string {
	lines := make([]string, c.rows)
	cells := make([]cell, c.w)
	for row := range c.rows {
		for x := range c.w {
			idx := row*c.w + x
			if f := c.front[idx]; f.glyph != "" {
				cells[x] = f
				continue
			}
			top := c.px[(2*row)*c.w+x]
			bot := c.px[(2*row+1)*c.w+x]
			switch {
			case top != nil && bot != nil:
				if sameColor(top, bot) {
					cells[x] = cell{glyph: "█", fg: top}
				} else {
					cells[x] = cell{glyph: "▀", fg: top, bg: bot}
				}
			case top != nil:
				cells[x] = cell{glyph: "▀", fg: top}
			case bot != nil:
				cells[x] = cell{glyph: "▄", fg: bot}
			default:
				if b := c.back[idx]; b.glyph != "" {
					cells[x] = b
				} else {
					cells[x] = cell{glyph: " "}
				}
			}
		}
		lines[row] = join(cells)
	}
	return lines
}

// join styles runs of cells sharing both fg and bg together, keeping each
// frame to a few escape sequences per row.
func join(cells []cell) string {
	var b strings.Builder
	for i := 0; i < len(cells); {
		j := i
		var run strings.Builder
		for j < len(cells) &&
			sameColor(cells[j].fg, cells[i].fg) &&
			sameColor(cells[j].bg, cells[i].bg) {
			run.WriteString(cells[j].glyph)
			j++
		}
		fg, bg := cells[i].fg, cells[i].bg
		if fg == nil && bg == nil {
			b.WriteString(run.String())
		} else {
			st := lipgloss.NewStyle()
			if fg != nil {
				st = st.Foreground(fg)
			}
			if bg != nil {
				st = st.Background(bg)
			}
			b.WriteString(st.Render(run.String()))
		}
		i = j
	}
	return b.String()
}
