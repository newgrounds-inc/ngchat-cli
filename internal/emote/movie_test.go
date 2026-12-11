package emote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gen2brain/vpx/webp"
)

func TestAnimationTiming(t *testing.T) {
	r := image.Rect(0, 0, 4, 4)
	palette := color.Palette{color.Black, color.White}
	first, second := image.NewPaletted(r, palette), image.NewPaletted(r, palette)
	for i := range second.Pix {
		second.Pix[i] = 1
	}
	var gifData, webpData bytes.Buffer
	if err := gif.EncodeAll(&gifData, &gif.GIF{Image: []*image.Paletted{first, second}, Delay: []int{5, 10}}); err != nil {
		t.Fatal(err)
	}
	if err := webp.EncodeAll(&webpData, &webp.WEBP{Image: []image.Image{first, second}, Delay: []int{50, 100}}, webp.EncodeOptions{Lossless: true}); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"face.gif": gifData.Bytes(), "face.webp": webpData.Bytes()} {
		t.Run(name, func(t *testing.T) {
			m, err := decodeMovie(t.Context(), data, name)
			if err != nil {
				t.Fatal(err)
			}
			if len(m.frames) != 2 || bytes.Equal(m.frames[0], m.frames[1]) {
				t.Fatal("expected two distinct frames")
			}
			start := time.Now()
			for ms, index := range map[int]int{0: 0, 49: 0, 50: 1, 149: 1, 150: 0} {
				if got, _ := m.at(start.Add(time.Duration(ms)*time.Millisecond), start); got != index {
					t.Fatalf("at %d ms got frame %d", ms, got)
				}
			}
		})
	}
}

func TestShortAnimationDelays(t *testing.T) {
	var m Movie
	img := image.NewRGBA(image.Rect(0, 0, 1, 1))
	for _, tc := range []struct{ delay, end int }{{0, 100}, {10, 200}, {11, 211}, {20, 231}} {
		if err := m.appendFrame(t.Context(), img, time.Duration(tc.delay)*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		if got := m.ends[len(m.ends)-1].Milliseconds(); got != int64(tc.end) {
			t.Fatalf("after %dms frame: cumulative end %dms, want %dms", tc.delay, got, tc.end)
		}
	}
}

func TestVerifiedAssetCache(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", dir)
	t.Setenv("LocalAppData", dir)
	t.Setenv("HOME", dir)
	data := []byte("published asset")
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		count.Add(1)
		w.Write(data)
	}))
	defer server.Close()
	a := asset{File: "sample.gif", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), Size: int64(len(data))}
	read := func() {
		t.Helper()
		got, err := a.read(context.Background(), server.URL+"/")
		if err != nil || !bytes.Equal(got, data) {
			t.Fatalf("read = %q, %v", got, err)
		}
	}
	read()
	read()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(cache, "ngchat", "emotes", "sample.gif"), bytes.Repeat([]byte{'?'}, len(data)), 0600); err != nil {
		t.Fatal(err)
	}
	read()
	if count.Load() != 2 {
		t.Fatalf("expected two downloads, got %d", count.Load())
	}
}

func TestPopupAndHerdrFallback(t *testing.T) {
	t.Setenv("TERM_PROGRAM", "herdr")
	t.Setenv("TMUX", "")
	t.Setenv("STY", "")
	s := New()
	s.SetSource(t.Context(), "wss://example.invalid/ws")
	preview, rows := s.Grid("ngaSmile", 10, 20, 80, 20, 0)
	view, transfer := s.Frame(preview)
	if rows != 10 || transfer != "" || !strings.ContainsAny(view, "▀▄") || s.NextLoad() != nil {
		t.Fatal("popup should show a still using terminal colors without downloading")
	}
	grid, _ := s.Grid("ngaSmile", 10, 20, 80, 20, 1)
	s.Frame(grid)
	if s.NextLoad() == nil || s.NextLoad() != nil {
		t.Fatal("visible animation must schedule one load")
	}
	s.Frame("")
	if s.NextLoad() != nil {
		t.Fatal("offscreen movie scheduled")
	}
	if !strings.Contains(s.Probe(), "f=24;AAAA") || !s.Accept(s.base, false, []byte("OK")) {
		t.Fatal("Herdr needs a graphics query with pixel data")
	}
	view, transfer = s.Frame(preview)
	if !strings.Contains(transfer, "a=T,") || !strings.ContainsRune(view, '\U0010eeee') {
		t.Fatal("confirmed Herdr pane should render the original image")
	}
}
