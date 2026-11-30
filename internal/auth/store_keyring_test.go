//go:build keyring

package auth

import (
	"errors"
	"runtime"
	"testing"

	"github.com/zalando/go-keyring"
)

// roundTripKey is the slot the real-keyring test writes. It is fixed
// rather than random so a run killed before its cleanup leaves at most
// one stray item, which the next run overwrites and removes, and it can
// never be a real slot: those are RememberKey or "ng_remember@<host>".
const roundTripKey = "ngchat-keyring-test"

// TestKeyringRoundTrip drives Store through the real OS keyring (macOS
// Keychain, Windows Credential Manager, Linux Secret Service), covering
// the manual test plan's "Keyring took the credential" row. It is
// behind the keyring build tag because it writes to the developer's
// actual keyring, which `go test ./...` must never do.
//
// Save falls back to the file silently when the keyring refuses, so
// the assertions read each backend directly: the value must be in the
// keyring and absent from the file, or the test would pass on a
// headless box without ever touching a keyring.
func TestKeyringRoundTrip(t *testing.T) {
	isolateFileFallback(t)

	t.Cleanup(func() {
		if err := kr.delete(keyringService, roundTripKey); err != nil &&
			!errors.Is(err, keyring.ErrNotFound) {
			t.Errorf("cleanup: keyring item %s/%s may remain: %v",
				keyringService, roundTripKey, err)
		}
	})
	if err := kr.set(keyringService, roundTripKey, "probe"); err != nil {
		t.Skipf("no usable OS keyring (headless, or no Secret Service): %v",
			err)
	}

	const secret = "keyring-roundtrip-value"
	var s Store
	if err := s.Save(roundTripKey, secret); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if got, err := kr.get(keyringService, roundTripKey); err != nil ||
		got != secret {
		t.Fatalf("keyring after Save = %q, %v; want %q", got, err, secret)
	}
	if _, err := fileLoad(roundTripKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("file fallback after Save: err = %v, want ErrNotFound "+
			"(the keyring should have taken the value)", err)
	}

	if got, err := s.Load(roundTripKey); err != nil || got != secret {
		t.Fatalf("Load = %q, %v; want %q", got, err, secret)
	}

	if err := s.Delete(roundTripKey); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := kr.get(keyringService, roundTripKey); !errors.Is(err,
		keyring.ErrNotFound) {
		t.Fatalf("keyring after Delete: err = %v, want not found", err)
	}
	if _, err := s.Load(roundTripKey); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Load after Delete: err = %v, want ErrNotFound", err)
	}
}

// isolateFileFallback points the fallback file at a scratch directory
// where that does not also move the keyring. On macOS it cannot: the
// login keychain is found through HOME, so overriding it makes every
// write fail. There the real config dir is used, which is safe because
// the throwaway key is never in the file and Save and Delete only read
// it to confirm that.
func isolateFileFallback(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	switch runtime.GOOS {
	case "darwin":
	case "windows":
		t.Setenv("APPDATA", dir)
	default:
		t.Setenv("XDG_CONFIG_HOME", dir)
	}
}
