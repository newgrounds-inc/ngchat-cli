package emote

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"io/fs"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi/kitty"
)

type placement struct {
	start     time.Time
	id, frame int
	spare     int
	lines     []string
}

// Grid reserves the same footprint for the still and its animation.
// A positive message number owns a playback clock. Zero is a popup preview.
func (s *Session) Grid(code string, cellW, cellH, maxCols, maxRows int, message uint64) (string, int) {
	cols, rows, scale := s.gridSize(code, cellW, cellH, maxCols, maxRows)
	if rows == 0 {
		return "", 0
	}
	// Pad in source pixels so fitting the final partial cell cannot stretch
	// the artwork. The terminal scales this canvas to the reserved cells.
	w := min(512, int(math.Ceil(float64(cols)*float64(cellW)/scale)))
	h := min(512, int(math.Ceil(float64(rows)*float64(cellH)/scale)))
	var grid strings.Builder
	markerCells := strings.Repeat("~", cols)
	// A two-cell sprite stays together at the end of a text line.
	if rows == 1 && cols == 2 {
		markerCells = "🟪"
	}
	for row := 0; row < rows; row++ {
		if row != 0 {
			grid.WriteByte('\n')
		}
		fmt.Fprintf(&grid, "\x1b]8;;ngchat-grid:%s/%d/%d/%d/%dx%d/%d\x1b\\%s\x1b]8;;\x1b\\",
			code, message, cols, rows, w, h, row, markerCells)
	}
	return grid.String(), rows
}

// GridSize fits a preview's native pixel dimensions inside the available
// cells, keeping its aspect ratio when the transcript or popup is narrow.
func (s *Session) GridSize(code string, cellW, cellH, maxCols, maxRows int) (int, int) {
	cols, rows, _ := s.gridSize(code, cellW, cellH, maxCols, maxRows)
	return cols, rows
}

func (s *Session) gridSize(code string, cellW, cellH, maxCols, maxRows int) (int, int, float64) {
	size := s.dimensions[code]
	if size[0] < 1 || size[1] < 1 || cellW < 1 || cellH < 1 || maxCols < 1 || maxRows < 1 {
		return 0, 0, 0
	}
	// Terminals report backing pixels. Estimate display scale from the cell
	// height when the user has not supplied the monitor's scale factor.
	density := s.DisplayScale
	if density == 0 {
		density = max(1, math.Round(float64(cellH)/20))
	}
	scale := math.Min(density, math.Min(float64(maxCols)*float64(cellW)/float64(size[0]),
		float64(maxRows)*float64(cellH)/float64(size[1])))
	return min(maxCols, max(1, int(math.Ceil(float64(size[0])*scale/float64(cellW))))),
		min(maxRows, max(1, int(math.Ceil(float64(size[1])*scale/float64(cellH))))), scale
}

var gridMarker = regexp.MustCompile(regexp.QuoteMeta("\x1b]8;;ngchat-grid:") +
	`(([A-Za-z0-9_]+)/(\d+)/(\d+)/(\d+)/(\d+)x(\d+))/(\d+)` + terminator +
	"(~*|🟪)" + regexp.QuoteMeta("\x1b]8;;") + terminator)

func (s *Session) renderGrids(view string, transfer *strings.Builder) string {
	if s.placements == nil {
		s.placements = make(map[string]*placement)
		s.movies = make(map[string]*Movie)
		s.loading = make(map[string]bool)
		s.retry = make(map[string]time.Time)
	}
	now := time.Now()
	s.nextFrame = time.Time{}
	s.visible = make(map[string]bool)
	used := make(map[string]bool)
	view = gridMarker.ReplaceAllStringFunc(view, func(match string) string {
		f := gridMarker.FindStringSubmatch(match)
		if f[9] == "" {
			return ""
		}
		key, code := f[1], f[2]
		width := len(f[9])
		if f[9] == "🟪" {
			width = 2
		}
		cols, _ := strconv.Atoi(f[4])
		rows, _ := strconv.Atoi(f[5])
		row, _ := strconv.Atoi(f[8])
		frame := -1
		var data []byte
		p := s.placements[key]
		if p == nil {
			p = &placement{id: s.imageID(), frame: -2}
			s.placements[key] = p
		}
		if f[3] != "0" && s.animations[code].File != "" {
			s.visible[code] = true
			if m := s.movies[code]; m != nil {
				if p.start.IsZero() {
					p.start = now
				}
				index, next := m.at(now, p.start)
				frame, data = index, m.frames[index]
				if !next.IsZero() && (s.nextFrame.IsZero() || next.Before(s.nextFrame)) {
					s.nextFrame = next
				}
			}
		}
		used[key] = true
		if p.frame != frame {
			if data == nil {
				var err error
				data, err = s.previewPNG(code)
				if err != nil {
					return ":" + code + ":"
				}
			}
			w, _ := strconv.Atoi(f[6])
			h, _ := strconv.Atoi(f[7])
			data = padArtwork(data, w, h)
			if s.cellFallback {
				p.lines = blockRows(data, cols, rows)
			} else {
				// Keep the displayed frame intact during the chunked transfer.
				// Changing the cell's ID also makes the TUI repaint the grid.
				if p.frame != -2 {
					if p.spare == 0 {
						p.spare = s.imageID()
					}
					p.id, p.spare = p.spare, p.id
				}
				writePlacement(transfer, p.id, cols, rows, data)
			}
			p.frame = frame
		}
		if s.cellFallback {
			if row >= len(p.lines) {
				return strings.Repeat(" ", width)
			}
			return p.lines[row]
		}
		var cells strings.Builder
		fmt.Fprintf(&cells, "\x1b[38;2;%d;%d;%dm", p.id>>16, p.id>>8&255, p.id&255)
		for col := 0; col < width; col++ {
			cells.WriteRune(kitty.Placeholder)
			cells.WriteRune(kitty.Diacritic(row))
			cells.WriteRune(kitty.Diacritic(col))
		}
		cells.WriteString("\x1b[39m")
		return cells.String()
	})
	for key, p := range s.placements {
		if !used[key] {
			if !s.cellFallback {
				p.release(transfer)
			}
			delete(s.placements, key)
		}
	}
	for code := range s.movies {
		if !s.visible[code] {
			delete(s.movies, code)
		}
	}
	return view
}

func (s *Session) imageID() int {
	s.nextID++
	return 1 + (s.base+s.nextID)%0xfffffe
}

func padArtwork(data []byte, w, h int) []byte {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || (w <= cfg.Width && h <= cfg.Height) {
		return data
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	canvas := image.NewNRGBA(image.Rect(0, 0, max(w, cfg.Width), max(h, cfg.Height)))
	draw.Draw(canvas, img.Bounds(), img, img.Bounds().Min, draw.Src)
	var buf bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if encoder.Encode(&buf, canvas) != nil {
		return data
	}
	return buf.Bytes()
}

// NextFrame gives the next transition for images in the visible transcript.
func (s *Session) NextFrame() time.Time { return s.nextFrame }

func (s *Session) previewPNG(code string) ([]byte, error) {
	name := s.codes[code]
	data, err := fs.ReadFile(s.files, name)
	if err != nil || strings.HasSuffix(name, ".png") {
		return data, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var b bytes.Buffer
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	err = encoder.Encode(&b, img)
	return b.Bytes(), err
}

func blockRows(data []byte, cols, rows int) []string {
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	b := img.Bounds()
	sample := func(x, y int) color.NRGBA {
		return color.NRGBAModel.Convert(img.At(b.Min.X+(2*x+1)*b.Dx()/(2*cols),
			b.Min.Y+(2*y+1)*b.Dy()/(4*rows))).(color.NRGBA)
	}
	lines := make([]string, rows)
	for y := range rows {
		var line strings.Builder
		for x := range cols {
			top, bottom := sample(x, 2*y), sample(x, 2*y+1)
			line.WriteString("\x1b[39;49m")
			switch {
			case top.A < 128 && bottom.A < 128:
				line.WriteByte(' ')
			case top.A < 128:
				fmt.Fprintf(&line, "\x1b[38;2;%d;%d;%dm▄", bottom.R, bottom.G, bottom.B)
			default:
				fmt.Fprintf(&line, "\x1b[38;2;%d;%d;%dm", top.R, top.G, top.B)
				if bottom.A >= 128 {
					fmt.Fprintf(&line, "\x1b[48;2;%d;%d;%dm", bottom.R, bottom.G, bottom.B)
				}
				line.WriteRune('▀')
			}
		}
		lines[y] = line.String() + "\x1b[39;49m"
	}
	return lines
}
