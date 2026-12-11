// Package emote prepares trusted thumbnail placements for the chat viewport.
package emote

import (
	"archive/zip"
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"math/big"
	"os"
	"regexp"
	"strings"
)

//go:generate python3 gen.py

//go:embed art/catalog.zip
var artwork []byte

var demoPNG []byte

// Session owns one run's terminal image IDs and lazy transfers.
type Session struct {
	files         fs.FS
	codes         map[string]string
	ids           map[string]int
	base          int
	directGhostty bool
}

// New loads the embedded index. An empty catalog keeps rendering textual.
func New() *Session {
	files, err := zip.NewReader(bytes.NewReader(artwork), int64(len(artwork)))
	if err != nil {
		return nil
	}
	var index struct{ Codes map[string]string }
	data, err := fs.ReadFile(files, "index.json")
	if err != nil || json.Unmarshal(data, &index) != nil {
		return nil
	}
	if len(demoPNG) > 0 {
		index.Codes["ngDemo"] = "demo"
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
		ids: make(map[string]int), base: 1 + int(seed.Int64()),
		directGhostty: os.Getenv("TERM") == "xterm-ghostty" &&
			os.Getenv("TMUX") == "" && os.Getenv("STY") == "",
	}
}

// Probe selects a graphics capability query for the current terminal.
func (s *Session) Probe() string {
	// Ghostty implements placeholders but older releases only answer the
	// original graphics query. Send one RGB pixel without displaying it.
	if s.directGhostty {
		return fmt.Sprintf("\x1b_Ga=q,i=%d,s=1,v=1,f=24;AAAA\x1b\\", s.base)
	}
	return fmt.Sprintf("\x1b_Ga=q,i=%d,e=T,U=1\x1b\\", s.base)
}

// Accept checks that the reply confirms the capability this session queried.
func (s *Session) Accept(id int, virtual bool, payload []byte) bool {
	return id == s.base && (virtual || s.directGhostty) && string(payload) == "OK"
}

const markerStart = "\x1b]8;;ngchat-emote:"
const markerEnd = "\x1b\\🟪\x1b]8;;\x1b\\"

// Wrapping closes links before padding and reopens them with BEL on the
// next line. An empty link at the margin owns no image cells.
const terminator = "(?:\x07|\x1b\\\\)"

var marker = regexp.MustCompile(regexp.QuoteMeta(markerStart) +
	"([a-zA-Z0-9_-]+)" + terminator + "(🟪?)" +
	regexp.QuoteMeta("\x1b]8;;") + terminator)

// Marker reserves an indivisible wide glyph during wrapping. Only the
// transcript can create the private link surrounding it.
func (s *Session) Marker(code string) string {
	if s.codes[code] == "" {
		return ""
	}
	return markerStart + code + markerEnd
}

// Frame replaces visible markers with cells and schedules each upload once.
// The caller sends transfers through the UI's serialized terminal output.
func (s *Session) Frame(view string) (string, string) {
	var transfer strings.Builder
	view = marker.ReplaceAllStringFunc(view, func(match string) string {
		fields := marker.FindStringSubmatch(match)
		if fields[2] == "" {
			return ""
		}
		code := fields[1]
		name := s.codes[code]
		id, ok := s.ids[name]
		if !ok {
			data := demoPNG
			if name != "demo" {
				var err error
				data, err = fs.ReadFile(s.files, name+".png")
				if err != nil {
					return ":" + code + ":"
				}
			}
			id = s.base + 1 + len(s.ids)
			s.ids[name] = id
			writeImage(&transfer, id, data)
		}
		return fmt.Sprintf("\x1b[38;2;%d;%d;%dm\U0010eeee\u0305\u0305\U0010eeee\u0305\u030d\x1b[39m",
			id>>16, id>>8&255, id&255)
	})
	return view, transfer.String()
}

func writeImage(out *strings.Builder, id int, data []byte) {
	encoded := base64.StdEncoding.EncodeToString(data)
	options := fmt.Sprintf("a=T,i=%d,U=1,c=2,r=1,f=100,q=2,", id)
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
	for _, id := range s.ids {
		fmt.Fprintf(out, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
}
