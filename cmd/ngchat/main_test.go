package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strings"
	"testing"
	"time"

	xansi "github.com/charmbracelet/x/ansi"

	"github.com/newgrounds-inc/ngchat-cli/internal/auth"
)

// TestTermPrompterCancels: a prompt blocked on stdin must return as soon
// as the context ends, which is what makes Ctrl-C work at the login
// prompts instead of restarting the read.
func TestTermPrompterCancels(t *testing.T) {
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	p := termPrompter{ctx: ctx, in: bufio.NewReader(pr), fd: -1}

	done := make(chan error, 1)
	go func() {
		_, err := p.Line("identity: ")
		done <- err
	}()
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Line did not return after the context was canceled")
	}
}

func TestTermPrompterReadsLine(t *testing.T) {
	pr, pw := io.Pipe()
	go func() { io.WriteString(pw, "  bob \n"); pw.Close() }()
	p := termPrompter{ctx: context.Background(), in: bufio.NewReader(pr), fd: -1}
	got, err := p.Line("identity: ")
	if err != nil || got != "bob" {
		t.Errorf("Line = %q, %v; want \"bob\"", got, err)
	}
	// Secret on a non-TTY falls back to a plain line, so piped input works.
	pr2, pw2 := io.Pipe()
	go func() { io.WriteString(pw2, "hunter2\n"); pw2.Close() }()
	p.in = bufio.NewReader(pr2)
	got, err = p.Secret("password: ")
	if err != nil || got != "hunter2" {
		t.Errorf("Secret = %q, %v", got, err)
	}
}

// TestDebugLogPathHonorsXDG pins the log under the state directory and
// checks the file opens with a private mode.
func TestDebugLogPathHonorsXDG(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	path, err := debugLogPath()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(state, "ngchat", "debug.log"); path != want {
		t.Errorf("path = %q, want %q", path, want)
	}
	f, err := openDebugLog(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows has no POSIX mode bits: Go reports 0666 for any writable
	// file there, so the check only means something on Unix.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 0600", info.Mode().Perm())
	}
	if !strings.HasPrefix(path, state) {
		t.Errorf("path %q escaped the state directory", path)
	}
}

// TestDebugLogRepairsMode: a log left with a wide mode, or a symlink
// planted at its path, must not be written through on the next run.
func TestDebugLogRepairsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no POSIX mode bits or symlinks to check on Windows")
	}
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	path, err := debugLogPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := openDebugLog(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("mode after rewrite = %o, want 0600", info.Mode().Perm())
	}
	if info.Size() != 0 {
		t.Errorf("old contents survived: size %d", info.Size())
	}

	target := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(target, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if f, err := openDebugLog(path); err == nil {
		f.Close()
		t.Error("openDebugLog wrote through a symlink")
	}
	if raw, _ := os.ReadFile(target); string(raw) != "keep" {
		t.Errorf("symlink target changed: %q", raw)
	}
}

// fakeStore and fakeSite script the logout outcome matrix without a
// keyring or a network.
type fakeStore struct {
	loadValue string
	loadErr   error
	deleteErr error
	deletes   int
}

func (f *fakeStore) Load(string) (string, error) { return f.loadValue, f.loadErr }
func (f *fakeStore) Delete(string) error         { f.deletes++; return f.deleteErr }
func (f *fakeStore) Migrate() (bool, error)      { return false, nil }

type fakeSite struct {
	logoutErr error
	logouts   int
	seeded    string
}

func (f *fakeSite) CredentialKey() string        { return auth.RememberKey }
func (f *fakeSite) SetRemember(v string)         { f.seeded = v }
func (f *fakeSite) Logout(context.Context) error { f.logouts++; return f.logoutErr }

func TestLogoutOutcomes(t *testing.T) {
	unavailable := fmt.Errorf("%w: no secret service", auth.ErrKeyringUnavailable)
	tests := []struct {
		name        string
		store       fakeStore
		site        fakeSite
		wantCode    int
		wantLogouts int
		wantOut     string
		wantErr     string
	}{
		{"online, stored",
			fakeStore{loadValue: "cookie"}, fakeSite{},
			0, 1, "logged out\n", ""},
		{"offline: local cleanup still runs, exit 1",
			fakeStore{loadValue: "cookie"}, fakeSite{logoutErr: errors.New("dial tcp: refused")},
			1, 1, "", "did not revoke"},
		{"nothing stored, keyring answers",
			fakeStore{loadErr: auth.ErrNotFound}, fakeSite{},
			0, 0, "no stored credentials\n", ""},
		{"nothing stored, keyring unavailable: cannot prove it is empty",
			fakeStore{loadErr: auth.ErrNotFound, deleteErr: unavailable}, fakeSite{},
			1, 0, "", "not revoked"},
		{"stored in file, keyring unavailable, revoked: warning only",
			fakeStore{loadValue: "cookie", deleteErr: unavailable}, fakeSite{},
			0, 1, "logged out\n", "OS keyring unavailable"},
		{"stored in file, keyring unavailable, offline: exit 1",
			fakeStore{loadValue: "cookie", deleteErr: unavailable},
			fakeSite{logoutErr: errors.New("refused")},
			1, 1, "", "not revoked"},
		{"locked keyring still holds the value",
			fakeStore{loadValue: "cookie", deleteErr: errors.New("keyring still holds ng_remember: locked")},
			fakeSite{},
			1, 1, "", "not fully cleared"},
		{"keyring unreadable on load: absence is not assumed",
			fakeStore{loadErr: unavailable, deleteErr: unavailable},
			fakeSite{},
			1, 0, "", "nothing was revoked"},
		{"corrupt store: nothing revoked, cleanup attempted",
			fakeStore{loadErr: errors.New("parsing credentials.json: unexpected end")},
			fakeSite{},
			1, 0, "", "nothing was revoked"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var out, errOut bytes.Buffer
			store, site := tc.store, tc.site
			code := logout(context.Background(), &store, &site, &out, &errOut)
			if code != tc.wantCode {
				t.Errorf("exit = %d, want %d (stderr %q)", code, tc.wantCode, errOut.String())
			}
			if site.logouts != tc.wantLogouts {
				t.Errorf("site logout calls = %d, want %d", site.logouts, tc.wantLogouts)
			}
			if store.deletes != 1 {
				t.Errorf("local delete calls = %d, want 1", store.deletes)
			}
			if out.String() != tc.wantOut {
				t.Errorf("stdout = %q, want %q", out.String(), tc.wantOut)
			}
			if tc.wantErr != "" && !strings.Contains(errOut.String(), tc.wantErr) {
				t.Errorf("stderr = %q, want it to mention %q", errOut.String(), tc.wantErr)
			}
			if tc.wantErr == "" && errOut.Len() != 0 {
				t.Errorf("stderr = %q, want nothing", errOut.String())
			}
			if tc.wantLogouts == 1 && site.seeded != tc.store.loadValue {
				t.Errorf("seeded %q into the jar, want %q", site.seeded, tc.store.loadValue)
			}
		})
	}
}

func TestPickTheme(t *testing.T) {
	cases := []struct {
		name  string
		want  string
		light string // the light theme offered, "" for none
		ok    bool
	}{
		{"", "ngchat", "ngchat-light", true},
		{"ngchat", "ngchat", "", true},
		{"classic", "classic", "", true},
		{"ngchat-light", "ngchat-light", "", true},
		{"vaporwave", "", "", false},
	}
	for _, c := range cases {
		th, light, err := pickTheme(c.name)
		if (err == nil) != c.ok {
			t.Errorf("pickTheme(%q) err=%v, want ok=%v", c.name, err, c.ok)
			continue
		}
		if c.ok && (th.Name != c.want || light.Name != c.light) {
			t.Errorf("pickTheme(%q)=%q/%q, want %q/%q", c.name, th.Name,
				light.Name, c.want, c.light)
		}
		if !c.ok && !strings.Contains(err.Error(), "classic, fathom") {
			t.Errorf("pickTheme(%q) error does not list the themes: %v", c.name, err)
		}
	}
}

func TestPickSplash(t *testing.T) {
	cases := []struct {
		spec    string
		disable bool
		wantNil bool
		want    string
		ok      bool
	}{
		{"", false, false, "", true},
		{"random", false, false, "", true},
		{"none", false, true, "", true},
		{"off", false, true, "", true},
		{"crt", false, false, "crt", true},
		{"CRT", false, false, "crt", true},
		{"bogus", false, true, "", false},
		{"crt", true, true, "", true},
		{"bogus", true, true, "", true},
	}
	for _, c := range cases {
		eff, err := pickSplash(c.spec, c.disable)
		if (err == nil) != c.ok {
			t.Errorf("pickSplash(%q, %v) err=%v, want ok=%v",
				c.spec, c.disable, err, c.ok)
			continue
		}
		if !c.ok {
			if !strings.Contains(err.Error(), "crt") || !strings.Contains(err.Error(), "laser") {
				t.Errorf("pickSplash(%q) error does not list effects: %v", c.spec, err)
			}
			continue
		}
		if (eff == nil) != c.wantNil {
			t.Errorf("pickSplash(%q, %v) nil=%v, want %v",
				c.spec, c.disable, eff == nil, c.wantNil)
		}
		if c.want != "" && (eff == nil || eff.Name() != c.want) {
			t.Errorf("pickSplash(%q, %v) = %v, want %q",
				c.spec, c.disable, eff, c.want)
		}
	}
}

// TestBuildVersion: a GoReleaser stamp always wins; an unstamped build
// takes the module version only when it is a clean release tag, so a
// checkout build never reports a release it is not.
func TestBuildVersion(t *testing.T) {
	info := func(v string) *debug.BuildInfo {
		return &debug.BuildInfo{Main: debug.Module{Version: v}}
	}
	tests := []struct {
		name    string
		stamped string
		info    *debug.BuildInfo
		want    string
	}{
		{"stamp wins", "v1.2.0", info("v1.1.0"), "v1.2.0"},
		{"snapshot stamp kept", "1.0.1-next", info("v1.0.0"), "1.0.1-next"},
		{"go install tag", "dev", info("v1.0.0-rc.12"), "v1.0.0-rc.12"},
		{"no build info", "dev", nil, "dev"},
		{"devel", "dev", info("(devel)"), "dev"},
		{"pseudo-version", "dev",
			info("v1.0.0-rc.12.0.20261202010203-abcdefabcdef"), "dev"},
		{"dirty checkout", "dev", info("v1.0.0-rc.12+dirty"), "dev"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := buildVersion(tt.stamped, tt.info); got != tt.want {
				t.Errorf("buildVersion = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestUpdateNotice: nothing newer is no line at all; a newer release is
// one short row whose visible text is the releases page and whose link
// opens that release's notes.
func TestUpdateNotice(t *testing.T) {
	if got := updateNotice(""); got != "" {
		t.Errorf("updateNotice(no release) = %q, want empty", got)
	}
	got := updateNotice("v1.1.0")
	shown := xansi.Strip(got)
	if want := "ngchat v1.1.0 is out · github.com/newgrounds-inc/ngchat-cli/releases"; shown != want {
		t.Errorf("updateNotice shows %q, want %q", shown, want)
	}
	if len(shown) > 72 {
		t.Errorf("updateNotice is %d columns; it must fit one row at 80", len(shown))
	}
	if link := "\x1b]8;;" + releasesURL + "/tag/v1.1.0\x1b\\"; !strings.Contains(got, link) {
		t.Errorf("updateNotice = %q, missing the OSC 8 link to the tag", got)
	}
}

// TestExitLine: the -debug hint is offered only to a run without a log,
// since a run with one prints the path next.
func TestExitLine(t *testing.T) {
	tests := []struct {
		debug bool
		want  string
	}{
		{false, "left #general · ngchat login/logout · -debug for a log"},
		{true, "left #general · ngchat login/logout"},
	}
	for _, tt := range tests {
		if got := exitLine("general", tt.debug); got != tt.want {
			t.Errorf("exitLine(debug=%v) = %q, want %q", tt.debug, got, tt.want)
		}
	}
}
