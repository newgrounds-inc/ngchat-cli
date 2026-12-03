//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// keyless is the environment for a run that reads the credential store:
// no NGCHAT_NG_COOKIE (the later, empty value wins over the world's
// default), and the session bus pointed at nothing, so the Secret
// Service cannot answer and the store keeps to the world's own file.
// Without a cookie, Prepare runs Migrate and Load, which reach the OS
// keyring, and Migrate deletes the unscoped v0.1 slot: on a
// developer's machine that would be their real keyring. Only Linux can
// steer the keyring away, so the caller skips everywhere else.
func keyless(t *testing.T, w *world) []string {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("reads the credential store; only Linux can keep it off the real keyring")
	}
	return []string{"NGCHAT_NG_COOKIE=",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(w.home, "no-bus")}
}

// credentialsFile is the store's fallback file under the world's home:
// os.UserConfigDir's answer for the environment the world sets.
func credentialsFile(w *world) string {
	dir := filepath.Join(w.home, ".config")
	switch runtime.GOOS {
	case "darwin":
		dir = filepath.Join(w.home, "Library", "Application Support")
	case "windows":
		dir = filepath.Join(w.home, "AppData", "Roaming")
	}
	return filepath.Join(dir, "ngchat", "credentials.json")
}

// TestLoginFormQuit covers a first run that leaves at the form: the
// form is up under the wordmark, a wrong password is answered on it,
// and ctrl+c exits 130 with the screen restored and nothing stored.
func TestLoginFormQuit(t *testing.T) {
	w := newWorld(t)
	tm := w.start(t, opts{env: keyless(t, w), splash: true})
	tm.waitFor("Newgrounds username or email", 10*time.Second)
	tm.send(selfName + keyEnter)
	tm.waitFor("Password", 5*time.Second)
	if !strings.Contains(tm.screen(), "> "+selfName) {
		t.Errorf("identity not kept above the password field:\n%s", tm.screen())
	}
	tm.send("not-it" + keyEnter)
	tm.waitFor(wrongPassword, 10*time.Second)
	if strings.Contains(tm.screen(), "not-it") {
		t.Errorf("password echoed on the form:\n%s", tm.screen())
	}
	tm.send(keyCtrlC)
	if code := tm.waitExit(10 * time.Second); code != 130 {
		t.Errorf("exit status = %d, want 130", code)
	}
	if tm.altScreen() {
		t.Error("still on the alternate screen after exit")
	}
	if n := w.site.mints.Load(); n != 0 {
		t.Errorf("minted %d times without a login", n)
	}
	if _, err := os.Stat(credentialsFile(w)); err == nil {
		t.Error("a quit login stored a credential")
	}
}

// TestLoginFormJoins covers a first run end to end: log in on the form,
// hand over to chat, and find the login's lines in the transcript. The
// keyring cannot answer (keyless), so the credential lands in the
// world's file.
func TestLoginFormJoins(t *testing.T) {
	w := newWorld(t)
	tm := w.start(t, opts{env: keyless(t, w), splash: true})
	tm.waitFor("Newgrounds username or email", 10*time.Second)
	tm.send(selfName + keyEnter)
	tm.waitFor("Password", 5*time.Second)
	tm.send(passwordSecret + keyEnter)
	w.chat.waitConn(10 * time.Second)
	tm.waitFor("#general · online", 10*time.Second)
	tm.waitFor("logged in as "+selfName, 5*time.Second)
	if !strings.Contains(tm.screen(), "credential stored in") {
		t.Errorf("file fallback notice missing from the transcript:\n%s", tm.screen())
	}
	tm.send(keyCtrlC)
	if code := tm.waitExit(10 * time.Second); code != 0 {
		t.Errorf("exit status = %d, want 0", code)
	}
	raw, err := os.ReadFile(credentialsFile(w))
	if err != nil {
		t.Fatalf("no stored credential: %v", err)
	}
	if !strings.Contains(string(raw), rememberSecret) {
		t.Error("stored credential is not the remember cookie the site set")
	}
}
