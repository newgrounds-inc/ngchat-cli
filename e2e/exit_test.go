//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// expectedLogPath is where -debug must write on this platform with the
// world's home and XDG_STATE_HOME unset (docs/manual-test-plan.md §7).
func expectedLogPath(w *world) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(w.home, "Library", "Logs", "ngchat", "debug.log")
	case "windows":
		return filepath.Join(w.home, "AppData", "Roaming", "ngchat", "debug.log")
	default:
		return filepath.Join(w.home, ".local", "state", "ngchat", "debug.log")
	}
}

// lastLine is the last non-blank row of the screen.
func lastLine(screen string) string {
	lines := strings.Split(strings.TrimRight(screen, "\n "), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// TestExitPaths covers §7 for every way a chat run ends: the exit
// status, the screen restored from the alternate buffer, the debug log
// line printed last, and the log itself.
func TestExitPaths(t *testing.T) {
	cases := []struct {
		name string
		// setup runs before the binary starts.
		setup func(w *world)
		// drive ends the run once it is up; nil means it ends itself.
		drive func(t *testing.T, w *world, tm *term)
		code  int
		// notice must be on the restored screen after exit.
		notice string
	}{
		{
			name: "ctrl+c",
			drive: func(t *testing.T, w *world, tm *term) {
				w.chat.waitConn(10 * time.Second)
				tm.waitFor("#general · online", 10*time.Second)
				// Long enough for a heartbeat (every 5s), which the log
				// must leave out.
				time.Sleep(6 * time.Second)
				if w.chat.pings.Load() == 0 {
					t.Error("no heartbeat crossed the socket; the log check below proves nothing")
				}
				tm.send(keyCtrlC)
			},
			notice: "left #general · ngchat login/logout",
		},
		{
			name: "kicked",
			drive: func(t *testing.T, w *world, tm *term) {
				c := w.chat.waitConn(10 * time.Second)
				tm.waitFor("#general · online", 10*time.Second)
				c.send(frame{"name": "kicked", "reason": "e2e reason", "serverTime": now()})
				c.closeWith("kicked")
				tm.waitFor("disconnected: kicked: e2e reason", 10*time.Second)
				// A kick is final: no second connection may follow.
				time.Sleep(2 * time.Second)
				if n := w.chat.attempts.Load(); n != 1 {
					t.Errorf("connections after a kick = %d, want 1", n)
				}
				tm.send(keyCtrlC)
			},
		},
		{
			name:   "signed out",
			setup:  func(w *world) { w.site.signedOut.Store(true) },
			code:   1,
			notice: "run `ngchat login`",
		},
		{
			name: "denied",
			setup: func(w *world) {
				w.chat.configure(func(cs *chatServer) {
					cs.deny = "You must be a supporter to use chat."
				})
			},
			code:   1,
			notice: "You must be a supporter to use chat.",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			if tc.setup != nil {
				tc.setup(w)
			}
			// Wide enough that the log path never wraps.
			tm := w.start(t, opts{args: []string{"-debug"}, cols: 400, rows: 30})
			if tc.drive != nil {
				tc.drive(t, w, tm)
			}
			if code := tm.waitExit(20 * time.Second); code != tc.code {
				t.Errorf("exit status = %d, want %d", code, tc.code)
			}
			if tm.altScreen() {
				t.Error("still on the alternate screen after exit")
			}
			if tm.cursorHidden() {
				t.Error("cursor left hidden after exit")
			}
			screen := tm.screen()
			if tc.notice != "" && !strings.Contains(screen, tc.notice) {
				t.Errorf("restored screen lacks %q:\n%s", tc.notice, screen)
			}
			path := expectedLogPath(w)
			want := "ngchat: debug log written to " + path
			if got := lastLine(screen); got != want {
				t.Errorf("last line = %q, want %q; screen:\n%s", got, want, screen)
			}
			checkDebugLog(t, path)
		})
	}
}

// checkDebugLog asserts the §7 properties of a written log: owner-only
// on Unix, no secret any fake handed out, and no heartbeat frames.
func checkDebugLog(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("debug log: %v", err)
	}
	if runtime.GOOS != "windows" {
		if mode := info.Mode().Perm(); mode != 0o600 {
			t.Errorf("debug log mode = %o, want 600", mode)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if i := bytes.Index(data, []byte(secretMarker)); i >= 0 {
		line := data[bytes.LastIndexByte(data[:i], '\n')+1:]
		if j := bytes.IndexByte(line, '\n'); j >= 0 {
			line = line[:j]
		}
		t.Errorf("debug log carries a secret: %s", line)
	}
	// The text handler writes the frame name as its own attribute; the
	// frame JSON itself is quoted with escaped inner quotes.
	for _, hb := range []string{" name=ping", " name=pong"} {
		if bytes.Contains(data, []byte(hb)) {
			t.Errorf("debug log carries a heartbeat frame (%s)", hb)
		}
	}
	if !bytes.Contains(data, []byte("ngchat start")) {
		t.Errorf("debug log lacks the start line:\n%s", data)
	}
}

// TestDebugLogHonorsXDGStateHome is the Linux half of the §7 path row:
// an explicit XDG_STATE_HOME wins over ~/.local/state.
func TestDebugLogHonorsXDGStateHome(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("XDG_STATE_HOME is the Linux convention")
	}
	t.Parallel()
	w := newWorld(t)
	state := filepath.Join(w.home, "state")
	tm := w.start(t, opts{args: []string{"-debug"}, cols: 400, rows: 30,
		env: []string{"XDG_STATE_HOME=" + state}})
	w.chat.waitConn(10 * time.Second)
	tm.waitFor("#general · online", 10*time.Second)
	tm.send(keyCtrlC)
	if code := tm.waitExit(10 * time.Second); code != 0 {
		t.Errorf("exit status = %d, want 0", code)
	}
	path := filepath.Join(state, "ngchat", "debug.log")
	if got, want := lastLine(tm.screen()), "ngchat: debug log written to "+path; got != want {
		t.Errorf("last line = %q, want %q", got, want)
	}
	checkDebugLog(t, path)
}
