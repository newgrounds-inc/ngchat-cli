//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/vt"
	"github.com/charmbracelet/x/xpty"
)

// binPath is the ngchat binary TestMain builds once for every test.
var binPath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "ngchat-e2e-bin")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		os.Exit(1)
	}
	name := "ngchat"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binPath = filepath.Join(dir, name)
	build := exec.Command("go", "build", "-o", binPath, "../cmd/ngchat")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: building ngchat: %v\n%s", err, out)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// world is one test's fakes plus the private directories the binary
// treats as its home, so nothing reaches the real user's config, state
// or keyring.
type world struct {
	site *fakeSite
	chat *chatServer
	home string
}

func newWorld(t *testing.T) *world {
	t.Helper()
	return &world{site: newFakeSite(t), chat: newChatServer(t), home: t.TempDir()}
}

// opts configures one run of the binary.
type opts struct {
	args       []string
	env        []string // KEY=VALUE, applied after the defaults
	cols, rows int
	splash     bool // leave the opening animation on
}

// isolatedVars are cleared from the inherited environment: anything
// that would point the binary at the developer's own setup or change
// how the terminal is detected.
var isolatedVars = []string{
	"NGCHAT_", "NO_COLOR", "COLORTERM", "TERM", "TERM_PROGRAM", "TMUX",
	"CLICOLOR", "HOME", "USERPROFILE", "APPDATA", "LOCALAPPDATA",
	"XDG_", "WT_SESSION", "SSH_",
}

func (w *world) environ(o opts) []string {
	var env []string
	for _, kv := range os.Environ() {
		keep := true
		for _, p := range isolatedVars {
			if strings.HasPrefix(strings.ToUpper(kv), p) {
				keep = false
				break
			}
		}
		if keep {
			env = append(env, kv)
		}
	}
	env = append(env,
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
		"HOME="+w.home,
		"USERPROFILE="+w.home,
		"APPDATA="+filepath.Join(w.home, "AppData", "Roaming"),
		"LOCALAPPDATA="+filepath.Join(w.home, "AppData", "Local"),
		"XDG_CONFIG_HOME="+filepath.Join(w.home, ".config"),
		"NGCHAT_SITE_URL="+w.site.url,
		"NGCHAT_WS_URL="+w.chat.url,
		"NGCHAT_NG_COOKIE=ng_remember="+rememberSecret,
		// A build from a clean tagged checkout reports that tag, which
		// would otherwise send the binary to GitHub mid-test.
		"NGCHAT_NO_UPDATE_CHECK=1",
	)
	if !o.splash {
		env = append(env, "NGCHAT_NO_SPLASH=1")
	}
	return append(env, o.env...)
}

// term is the binary running in a pseudo-terminal, with everything it
// writes fed through a terminal emulator.
type term struct {
	t   *testing.T
	pty xpty.Pty
	cmd *exec.Cmd

	mu  sync.Mutex
	emu *vt.Emulator
	raw bytes.Buffer // every byte the binary wrote, for escape checks
	// lastOut is when output last arrived, so a test can wait for the
	// screen to settle after the process ends.
	lastOut time.Time

	bells    atomic.Int32
	readDone chan struct{}
	exited   chan struct{}
	exitErr  error
}

// start runs the binary in a fresh pseudo-terminal.
func (w *world) start(t *testing.T, o opts) *term {
	t.Helper()
	if o.cols == 0 {
		o.cols, o.rows = 100, 30
	}
	p, err := xpty.NewPty(o.cols, o.rows)
	if err != nil {
		t.Fatalf("opening a pty: %v", err)
	}
	tm := &term{t: t, pty: p, emu: vt.NewEmulator(o.cols, o.rows),
		readDone: make(chan struct{}), exited: make(chan struct{})}
	tm.emu.SetCallbacks(vt.Callbacks{Bell: func() { tm.bells.Add(1) }})

	tm.cmd = exec.Command(binPath, o.args...)
	tm.cmd.Env = w.environ(o)
	tm.cmd.Dir = w.home
	ownTerminal(tm.cmd)
	if err := p.Start(tm.cmd); err != nil {
		p.Close()
		t.Fatalf("starting ngchat: %v", err)
	}
	// The parent's copy of the slave end would keep the master readable
	// after the child exits; closing it turns the exit into EOF.
	if u, ok := p.(*xpty.UnixPty); ok {
		_ = u.Slave().Close()
	}

	go tm.pumpOutput()
	// The emulator answers terminal queries (cursor position, colors)
	// the way a real terminal would; those answers are the binary's
	// input.
	go func() { _, _ = io.Copy(p, tm.emu) }()
	go func() {
		tm.exitErr = xpty.WaitProcess(context.Background(), tm.cmd)
		close(tm.exited)
	}()

	t.Cleanup(func() {
		select {
		case <-tm.exited:
		default:
			_ = tm.cmd.Process.Kill()
			<-tm.exited
		}
		_ = p.Close()
		// The emulator is never closed: x/vt v0.1.0 reads and writes its
		// closed flag without a lock, so Close races the reply pump's
		// Read. The pump stays parked on the emulator's empty reply pipe,
		// one idle goroutine per test.
		if t.Failed() {
			t.Logf("final screen:\n%s", tm.screen())
		}
	})
	return tm
}

func (tm *term) pumpOutput() {
	defer close(tm.readDone)
	buf := make([]byte, 32*1024)
	for {
		n, err := tm.pty.Read(buf)
		if n > 0 {
			tm.mu.Lock()
			tm.raw.Write(buf[:n])
			_, _ = tm.emu.Write(buf[:n])
			tm.lastOut = time.Now()
			tm.mu.Unlock()
		}
		if err != nil {
			return
		}
	}
}

// screen is the emulator's current screen as plain text, one line per
// row, trailing blanks trimmed.
func (tm *term) screen() string {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	lines := strings.Split(tm.emu.String(), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// row returns one screen row as plain text.
func (tm *term) row(y int) string {
	lines := strings.Split(tm.screen(), "\n")
	if y < 0 {
		y += tm.height()
	}
	if y < 0 || y >= len(lines) {
		return ""
	}
	return lines[y]
}

func (tm *term) height() int {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.emu.Height()
}

// cells returns a copy of every cell on row y.
func (tm *term) cells(y int) []uv.Cell {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	if y < 0 {
		y += tm.emu.Height()
	}
	out := make([]uv.Cell, 0, tm.emu.Width())
	for x := range tm.emu.Width() {
		if c := tm.emu.CellAt(x, y); c != nil {
			out = append(out, *c)
		}
	}
	return out
}

// output is every byte the binary has written so far.
func (tm *term) output() []byte {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return bytes.Clone(tm.raw.Bytes())
}

func (tm *term) altScreen() bool {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.emu.IsAltScreen()
}

func (tm *term) cursorHidden() bool {
	tm.mu.Lock()
	defer tm.mu.Unlock()
	return tm.emu.CursorHidden()
}

// waitFor polls until the screen contains want.
func (tm *term) waitFor(want string, d time.Duration) {
	tm.t.Helper()
	tm.waitUntil(fmt.Sprintf("screen shows %q", want), d,
		func(s string) bool { return strings.Contains(s, want) })
}

// waitUntil polls the screen until ok holds.
func (tm *term) waitUntil(what string, d time.Duration, ok func(screen string) bool) {
	tm.t.Helper()
	deadline := time.Now().Add(d)
	for {
		s := tm.screen()
		if ok(s) {
			return
		}
		if time.Now().After(deadline) {
			tm.t.Fatalf("timed out after %s waiting until %s; screen:\n%s", d, what, s)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// send types s as if at the keyboard.
func (tm *term) send(s string) {
	tm.t.Helper()
	if _, err := tm.pty.Write([]byte(s)); err != nil {
		tm.t.Fatalf("writing to the pty: %v", err)
	}
}

// Keys the tests press, in the bytes a terminal sends for them.
const (
	keyCtrlC = "\x03"
	keyCtrlT = "\x14"
	keyEnter = "\r"
	keyPgUp  = "\x1b[5~"
	keyEnd   = "\x1b[F"
)

// resize changes the window size the way a terminal does: the pty
// first, which signals the binary, and the emulator with it.
func (tm *term) resize(cols, rows int) {
	tm.t.Helper()
	tm.mu.Lock()
	tm.emu.Resize(cols, rows)
	tm.mu.Unlock()
	if err := tm.pty.Resize(cols, rows); err != nil {
		tm.t.Fatalf("resizing the pty: %v", err)
	}
}

// waitExit waits for the binary to exit, lets its last output reach
// the emulator, and returns the exit status.
func (tm *term) waitExit(d time.Duration) int {
	tm.t.Helper()
	select {
	case <-tm.exited:
	case <-time.After(d):
		tm.t.Fatalf("ngchat still running after %s; screen:\n%s", d, tm.screen())
	}
	tm.settle()
	var exit *exec.ExitError
	switch {
	case tm.exitErr == nil:
		return 0
	case errors.As(tm.exitErr, &exit):
		return exit.ExitCode()
	default:
		tm.t.Fatalf("waiting for ngchat: %v", tm.exitErr)
		return -1
	}
}

// settle waits for the output stream to end (Unix reports EOF once the
// child is gone) or, where it never ends on its own (ConPTY keeps its
// pipe open until closed), to go quiet.
func (tm *term) settle() {
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-tm.readDone:
			return
		case <-time.After(50 * time.Millisecond):
		}
		tm.mu.Lock()
		quiet := time.Since(tm.lastOut) > 400*time.Millisecond
		tm.mu.Unlock()
		if quiet {
			return
		}
	}
}
