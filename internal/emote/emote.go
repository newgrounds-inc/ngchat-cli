// Package emote prepares trusted thumbnail placements for the chat viewport.
package emote

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"os"
	"strings"
	"time"

	"golang.org/x/mod/semver"
)

//go:generate python3 gen.py

//go:embed art/catalog.zip
var artwork []byte

// Session owns one run's terminal image IDs and lazy transfers.
type Session struct {
	// DisplayScale is backing pixels per logical pixel. Zero estimates the
	// scale from the terminal's cell height.
	DisplayScale float64
	ctx          context.Context
	origin       string
	placements   map[string]*placement
	visible      map[string]bool
	movies       map[string]*Movie
	loading      map[string]bool
	retry        map[string]time.Time
	nextID       int
	nextFrame    time.Time
	dimensions   map[string][2]int
	animations   map[string]asset
	files        fs.FS
	codes        map[string]string
	base         int
	legacyProbe  bool
	cellFallback bool
}

// New loads the embedded index. An empty catalog keeps rendering textual.
func New() *Session {
	files, err := zip.NewReader(bytes.NewReader(artwork), int64(len(artwork)))
	if err != nil {
		return nil
	}
	var index struct {
		Codes      map[string]string
		Dimensions map[string][2]int
		Animations map[string]asset
	}
	data, err := fs.ReadFile(files, "index.json")
	if err != nil || json.Unmarshal(data, &index) != nil {
		return nil
	}
	if len(index.Codes) == 0 {
		return nil
	}
	seed, err := rand.Int(rand.Reader, big.NewInt(1<<23))
	if err != nil {
		return nil
	}
	return &Session{
		files: files, codes: index.Codes,
		base:       1 + int(seed.Int64()),
		dimensions: index.Dimensions, animations: index.Animations,
		cellFallback: os.Getenv("TERM_PROGRAM") == "herdr",
		legacyProbe: (os.Getenv("TERM") == "xterm-ghostty" || os.Getenv("TERM_PROGRAM") == "herdr" ||
			(os.Getenv("TERM_PROGRAM") == "ghostty" && os.Getenv("TERM") == "xterm-256color")) &&
			os.Getenv("TMUX") == "" && os.Getenv("STY") == "",
	}
}

// Probe selects a graphics capability query for the current terminal.
func (s *Session) Probe() string {
	// Ghostty implements placeholders but older releases only answer the
	// original graphics query. Send one RGB pixel without displaying it.
	if s.legacyProbe {
		return fmt.Sprintf("\x1b_Ga=q,i=%d,s=1,v=1,f=24;AAAA\x1b\\", s.base)
	}
	return fmt.Sprintf("\x1b_Ga=q,i=%d,e=T,U=1\x1b\\", s.base)
}

// Accept checks that the reply confirms the capability this session queried.
func (s *Session) Accept(id int, virtual bool, payload []byte) bool {
	ok := id == s.base && (virtual || s.legacyProbe) && string(payload) == "OK"
	if ok && s.cellFallback {
		s.cellFallback = false
		clear(s.placements)
	}
	return ok
}

// CellFallback reports whether to use true-color half blocks while a Herdr
// pane has yet to confirm support for graphics placements.
func (s *Session) CellFallback() bool { return s.cellFallback }

// Identify enables the original graphics probe when XTVERSION identifies a
// placeholder-capable terminal behind a generic TERM value.
func (s *Session) Identify(report string) bool {
	if s.legacyProbe {
		return false
	}
	fields := strings.FieldsFunc(strings.ToLower(report), func(r rune) bool { return r == ' ' || r == '(' || r == ')' })
	if len(fields) != 2 {
		return false
	}
	version := "v" + fields[1]
	if !semver.IsValid(version) {
		return false
	}
	switch fields[0] {
	case "kitty":
		if semver.Compare(version, "v0.28.0") < 0 {
			return false
		}
	case "ghostty":
		if semver.Compare(version, "v1.0.0") < 0 {
			return false
		}
	default:
		return false
	}
	s.legacyProbe = true
	return true
}

// A wrapped OSC 8 link may finish with BEL or ST.
const terminator = "(?:\x07|\x1b\\\\)"

// Frame draws only the visible portions of image grids. The caller sends
// transfers through the UI's serialized terminal output.
func (s *Session) Frame(view string) (string, string) {
	var transfer strings.Builder
	view = s.renderGrids(view, &transfer)
	return view, transfer.String()
}

func writePlacement(out *strings.Builder, id, cols, rows int, data []byte) {
	encoded := base64.StdEncoding.EncodeToString(data)
	options := fmt.Sprintf("a=T,i=%d,U=1,c=%d,r=%d,f=100,q=2,", id, cols, rows)
	for len(encoded) > 0 {
		n := min(4096, len(encoded))
		more := 0
		if n < len(encoded) {
			more = 1
		}
		fmt.Fprintf(out, "\x1b_G%sm=%d;%s\x1b\\", options, more, encoded[:n])
		options = "q=2,"
		encoded = encoded[n:]
	}
}

// Close releases only IDs assigned by this session after the TUI exits.
func (s *Session) Close(out io.Writer) {
	if s.cellFallback {
		return
	}
	for _, p := range s.placements {
		p.release(out)
	}
}

func (p *placement) release(out io.Writer) {
	fmt.Fprintf(out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", p.id)
	if p.spare != 0 {
		fmt.Fprintf(out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", p.spare)
	}
}
