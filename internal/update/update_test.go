package update

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

// fakeReleases serves body as the releases list and counts requests.
func fakeReleases(t *testing.T, status int, body any) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/releases" || r.Header.Get("User-Agent") == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv, &hits
}

var releases = []release{
	{TagName: "v1.2.0-rc.1", Prerelease: true},
	{TagName: "v1.1.0"},
	{TagName: "v1.3.0", Draft: true},
	{TagName: "v1.0.0-rc.12", Prerelease: true},
	{TagName: "v1.0.0"},
	{TagName: "nightly"},
	{TagName: "v1.1.1-rc.1"}, // an rc published without the flag
	{TagName: "v2"},
	{TagName: "v9.9.9\x1b[2J"},
}

// TestNewer: the right channel, drafts and junk tags skipped, nothing
// for a build at or past the newest, nothing for a local build.
func TestNewer(t *testing.T) {
	srv, _ := fakeReleases(t, http.StatusOK, releases)
	tests := []struct {
		current, want string
	}{
		{"v1.0.0", "v1.1.0"},
		{"v1.1.0", ""},
		{"v1.0.0-rc.12", "v1.2.0-rc.1"},
		{"v1.2.0-rc.1", ""},
		{"v2.0.0", ""},
		{"dev", ""},
		{"v1.0.0-rc.12.0.20261202010203-abcdefabcdef", ""},
		{"v1.0.0+dirty", ""},
		{"1.0.0-rc.12", ""}, // an unprefixed stamp is a snapshot
		{"v1", ""},
	}
	for _, tt := range tests {
		t.Run(tt.current, func(t *testing.T) {
			c := Checker{BaseURL: srv.URL, UserAgent: "ngchat/test"}
			if got := c.Newer(context.Background(), tt.current); got != tt.want {
				t.Errorf("Newer(%q) = %q, want %q", tt.current, got, tt.want)
			}
		})
	}
}

// TestNewerFailsQuietly: every failure is "" rather than an error to
// show, and a failure is not cached, so the next launch tries again.
func TestNewerFailsQuietly(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   any
	}{
		{"rate limited", http.StatusForbidden, map[string]string{"message": "rate limit"}},
		{"not a list", http.StatusOK, map[string]string{"tag_name": "v9.0.0"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, _ := fakeReleases(t, tt.status, tt.body)
			path := filepath.Join(t.TempDir(), "update.json")
			c := Checker{BaseURL: srv.URL, UserAgent: "ngchat/test", CachePath: path}
			if got := c.Newer(context.Background(), "v1.0.0"); got != "" {
				t.Errorf("Newer = %q, want empty", got)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("cache written after a failure (stat err %v)", err)
			}
		})
	}
	t.Run("unreachable", func(t *testing.T) {
		srv := httptest.NewServer(http.NotFoundHandler())
		srv.Close()
		c := Checker{BaseURL: srv.URL, UserAgent: "ngchat/test"}
		if got := c.Newer(context.Background(), "v1.0.0"); got != "" {
			t.Errorf("Newer = %q, want empty", got)
		}
	})
}

// TestCache: a fresh answer is reused without a request, a stale one or
// one from the other channel is refetched, and "nothing newer" is
// cached like any other answer.
func TestCache(t *testing.T) {
	start := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name     string
		list     []release
		first    string // current on the first launch
		second   string // current on the second launch
		after    time.Duration
		wantHits int32
		want     string // Newer on the second launch
	}{
		{"fresh reused", releases, "v1.0.0", "v1.0.0", time.Hour, 1, "v1.1.0"},
		{"stale refetched", releases, "v1.0.0", "v1.0.0", Interval, 2, "v1.1.0"},
		{"clock behind refetches", releases, "v1.0.0", "v1.0.0", -time.Hour, 2, "v1.1.0"},
		{"upgraded since", releases, "v1.0.0", "v1.1.0", time.Hour, 1, ""},
		{"rc to stable refetches", releases, "v1.0.0-rc.12", "v1.0.0", time.Hour, 2, "v1.1.0"},
		{"empty answer cached", []release{{TagName: "v1.0.0-rc.1", Prerelease: true}},
			"v0.1.0", "v0.1.0", time.Hour, 1, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv, hits := fakeReleases(t, http.StatusOK, tt.list)
			now := start
			c := Checker{
				BaseURL:   srv.URL,
				UserAgent: "ngchat/test",
				CachePath: filepath.Join(t.TempDir(), "ngchat", "update.json"),
				Now:       func() time.Time { return now },
			}
			c.Newer(context.Background(), tt.first)
			now = start.Add(tt.after)
			if got := c.Newer(context.Background(), tt.second); got != tt.want {
				t.Errorf("second Newer = %q, want %q", got, tt.want)
			}
			if got := hits.Load(); got != tt.wantHits {
				t.Errorf("requests = %d, want %d", got, tt.wantHits)
			}
		})
	}
}

// TestCorruptCacheRefetches: a cache file that does not parse, or holds
// a tag that is not a clean version, is ignored rather than trusted.
func TestCorruptCacheRefetches(t *testing.T) {
	for _, body := range []string{"{not json", `{"checked":"2026-12-02T12:00:00Z","latest":"v9\u001b[2J"}`} {
		srv, hits := fakeReleases(t, http.StatusOK, releases)
		path := filepath.Join(t.TempDir(), "update.json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		c := Checker{BaseURL: srv.URL, UserAgent: "ngchat/test", CachePath: path,
			Now: func() time.Time { return time.Date(2026, 12, 2, 13, 0, 0, 0, time.UTC) }}
		if got := c.Newer(context.Background(), "v1.0.0"); got != "v1.1.0" {
			t.Errorf("Newer = %q, want v1.1.0", got)
		}
		if hits.Load() != 1 {
			t.Errorf("requests = %d, want 1", hits.Load())
		}
	}
}
