package emote

import (
	"bytes"
	"fmt"
	"image/png"
	"strings"
	"testing"
)

func TestNativeSize(t *testing.T) {
	s := New()
	for _, cell := range [][2]int{{10, 20}, {20, 40}} {
		cols, rows := s.GridSize("nga80sKids", cell[0], cell[1], 80, 30)
		if cols != 20 || rows != 6 {
			t.Fatalf("cell %v: 200x108 artwork occupies %dx%d", cell, cols, rows)
		}
	}
	s.DisplayScale = 1
	if c, r := s.GridSize("nga80sKids", 20, 40, 80, 30); c != 10 || r != 3 {
		t.Fatalf("explicit device pixels: %dx%d", c, r)
	}
	if c, r := s.GridSize("nga80sKids", 10, 20, 5, 4); c != 5 || r != 2 {
		t.Fatalf("narrow popup: %dx%d", c, r)
	}
	data, err := s.previewPNG("nga80sKids")
	if err != nil {
		t.Fatal(err)
	}
	frame, err := png.Decode(bytes.NewReader(padArtwork(data, 200, 120)))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, alpha := frame.At(100, 108).RGBA(); frame.Bounds().Dy() != 120 || alpha != 0 {
		t.Fatal("partial bottom cell must have transparent padding")
	}
}

func TestVisiblePlacements(t *testing.T) {
	s := New()
	s.cellFallback = false
	grid, rows := s.Grid("ngaSmile", 10, 20, 80, 15, 1)
	view, upload := s.Frame(grid)
	if rows != 10 || strings.Count(view, "\U0010eeee") != 20*10 || strings.Count(upload, "a=T,") != 1 {
		t.Fatal("expected one 200x200 placement")
	}
	if _, upload = s.Frame(grid + grid); upload != "" {
		t.Fatal("repeated placement uploaded again")
	}
	var cleanup strings.Builder
	s.Close(&cleanup)
	if !strings.Contains(cleanup.String(), "a=d,d=I") {
		t.Fatal("missing cleanup")
	}
	if _, upload = s.Frame(""); !strings.Contains(upload, "a=d,d=I") {
		t.Fatal("offscreen placement retained")
	}
	if grid, _ := s.Grid("unknown", 10, 20, 80, 15, 1); grid != "" {
		t.Fatal("unknown code acquired a grid")
	}
}

func TestDirectGhosttyProbe(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "")
	for _, tc := range []struct {
		term, tmux, sty string
		legacy          bool
	}{
		{"xterm-ghostty", "", "", true},
		{"xterm-ghostty", "session", "", false},
		{"xterm-ghostty", "", "session", false},
		{"xterm-256color", "", "", false},
	} {
		t.Setenv("TERM", tc.term)
		t.Setenv("TMUX", tc.tmux)
		t.Setenv("STY", tc.sty)
		s := New()
		if got := strings.Contains(s.Probe(), "f=24;AAAA"); got != tc.legacy {
			t.Errorf("%+v: unexpected probe %q", tc, s.Probe())
		}
		if s.Accept(s.base, false, []byte("OK")) != tc.legacy ||
			s.Accept(s.base+1, false, []byte("OK")) ||
			s.Accept(s.base, false, []byte("EINVAL")) {
			t.Errorf("%+v: incorrect graphics reply handling", tc)
		}
	}
}

func TestChunkedTransfer(t *testing.T) {
	var out strings.Builder
	writePlacement(&out, 1, 20, 10, make([]byte, 7000))
	chunks := strings.Split(strings.TrimSuffix(out.String(), "\x1b\\"), "\x1b\\")
	for i, chunk := range chunks {
		opts, data, ok := strings.Cut(chunk, ";")
		more := 1
		if i == len(chunks)-1 {
			more = 0
		}
		if !ok || len(data) > 4096 || !strings.HasSuffix(opts, fmt.Sprint("m=", more)) {
			t.Fatal("invalid graphics chunk")
		}
	}
}
