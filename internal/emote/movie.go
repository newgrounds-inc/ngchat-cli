package emote

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/draw"
	"image/gif"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gen2brain/vpx/webp"
)

type asset struct {
	File, SHA256 string
	Size         int64
}

// Movie holds display-ready frames and their cumulative end times.
type Movie struct {
	frames [][]byte
	ends   []time.Duration
	plays  int
}

func (m *Movie) at(now, start time.Time) (int, time.Time) {
	elapsed := now.Sub(start)
	duration := m.ends[len(m.ends)-1]
	if len(m.ends) == 1 || (m.plays > 0 && elapsed/duration >= time.Duration(m.plays)) {
		return len(m.ends) - 1, time.Time{}
	}
	position := elapsed % duration
	i := sort.Search(len(m.ends), func(i int) bool { return m.ends[i] > position })
	return i, now.Add(m.ends[i] - position)
}

// Loaded carries a decoded animation back onto the UI event loop.
type Loaded struct {
	code  string
	movie *Movie
}

// SetSource uses the chat server's public emotes directory without attaching
// session credentials. The run context cancels work when the TUI closes.
func (s *Session) SetSource(ctx context.Context, wsURL string) {
	u, err := url.Parse(wsURL)
	if err != nil || u.Host == "" {
		return
	}
	scheme := map[string]string{"ws": "http", "wss": "https"}[u.Scheme]
	if scheme == "" {
		return
	}
	s.origin = scheme + "://" + u.Host + "/emotes/"
	s.ctx = ctx
}

// NextLoad admits up to two visible downloads. Preview markers never enter
// the visible-animation set, so cycling the popup cannot start a download.
func (s *Session) NextLoad() func() Loaded {
	if s.origin == "" || len(s.loading) >= 2 {
		return nil
	}
	for code := range s.visible {
		if s.loading[code] || s.movies[code] != nil || time.Now().Before(s.retry[code]) {
			continue
		}
		s.loading[code] = true
		a, origin, ctx := s.animations[code], s.origin, s.ctx
		return func() Loaded {
			data, err := a.read(ctx, origin)
			if err != nil {
				return Loaded{code: code}
			}
			m, _ := decodeMovie(ctx, data, a.File)
			return Loaded{code: code, movie: m}
		}
	}
	return nil
}

// Finish publishes a decoded movie only while its message is still visible.
func (s *Session) Finish(l Loaded) {
	delete(s.loading, l.code)
	if l.movie == nil {
		s.retry[l.code] = time.Now().Add(time.Minute)
	} else if s.visible[l.code] {
		s.movies[l.code] = l.movie
	}
}

func (a asset) valid(data []byte) bool {
	sum := sha256.Sum256(data)
	return int64(len(data)) == a.Size && hex.EncodeToString(sum[:]) == a.SHA256
}

func (a asset) read(ctx context.Context, origin string) ([]byte, error) {
	var path string
	if dir, err := os.UserCacheDir(); err == nil {
		path = filepath.Join(dir, "ngchat", "emotes", a.File)
		if info, e := os.Stat(path); e == nil && info.Size() == a.Size {
			if data, e := os.ReadFile(path); e == nil && a.valid(data) {
				return data, nil
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+a.File, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("emote download: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, a.Size+1))
	if err != nil {
		return nil, err
	}
	if !a.valid(data) {
		return nil, fmt.Errorf("emote checksum mismatch")
	}
	if path != "" && os.MkdirAll(filepath.Dir(path), 0700) == nil {
		if f, e := os.CreateTemp(filepath.Dir(path), ".download-*"); e == nil {
			defer os.Remove(f.Name())
			_, e = f.Write(data)
			closeErr := f.Close()
			if e == nil && closeErr == nil {
				_ = os.Rename(f.Name(), path)
			}
		}
	}
	return data, nil
}

func (m *Movie) appendFrame(ctx context.Context, img image.Image, delay time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	var b bytes.Buffer
	bounds := img.Bounds()
	if largest := max(bounds.Dx(), bounds.Dy()); largest > 200 {
		w, h := max(1, bounds.Dx()*200/largest), max(1, bounds.Dy()*200/largest)
		scaled := image.NewNRGBA(image.Rect(0, 0, w, h))
		for y := range h {
			for x := range w {
				scaled.Set(x, y, img.At(bounds.Min.X+x*bounds.Dx()/w, bounds.Min.Y+y*bounds.Dy()/h))
			}
		}
		img = scaled
	}
	encoder := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := encoder.Encode(&b, img); err != nil {
		return err
	}
	// Chat in a browser holds zero and one-centisecond frames for 100 ms.
	end := delay
	if delay <= 10*time.Millisecond {
		end = 100 * time.Millisecond
	}
	if len(m.ends) > 0 {
		end += m.ends[len(m.ends)-1]
	}
	m.ends = append(m.ends, end)
	m.frames = append(m.frames, b.Bytes())
	return nil
}

func decodeMovie(ctx context.Context, data []byte, name string) (*Movie, error) {
	m := new(Movie)
	if strings.HasSuffix(name, ".webp") {
		w, err := webp.DecodeAll(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		m.plays = w.LoopCount
		for i, img := range w.Image {
			delay := 100 * time.Millisecond
			if i < len(w.Delay) {
				delay = time.Duration(w.Delay[i]) * time.Millisecond
			}
			if err = m.appendFrame(ctx, img, delay); err != nil {
				return nil, err
			}
		}
	} else {
		g, err := gif.DecodeAll(bytes.NewReader(data))
		if err != nil {
			return nil, err
		}
		if g.LoopCount != 0 {
			m.plays = max(1, g.LoopCount+1)
		}
		canvas := image.NewRGBA(image.Rect(0, 0, g.Config.Width, g.Config.Height))
		for i, frame := range g.Image {
			disposal := byte(0)
			if i < len(g.Disposal) {
				disposal = g.Disposal[i]
			}
			var saved []byte
			if disposal == gif.DisposalPrevious {
				saved = bytes.Clone(canvas.Pix)
			}
			draw.Draw(canvas, frame.Bounds(), frame, frame.Rect.Min, draw.Over)
			if err = m.appendFrame(ctx, canvas, time.Duration(g.Delay[i])*10*time.Millisecond); err != nil {
				return nil, err
			}
			switch disposal {
			case gif.DisposalBackground:
				draw.Draw(canvas, frame.Bounds(), image.Transparent, image.Point{}, draw.Src)
			case gif.DisposalPrevious:
				copy(canvas.Pix, saved)
			}
		}
	}
	if len(m.ends) == 0 {
		return nil, fmt.Errorf("empty animation")
	}
	return m, nil
}
