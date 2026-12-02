// Package update tells the user when a newer ngchat release is out. It
// only notices: nothing is downloaded or replaced (ADR 0011). The answer
// comes from the GitHub releases list, cached for a day so a chat
// started many times an hour costs one request, and every failure is
// silent, since a missed notice is harmless and a startup error over
// one would not be.
package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// DefaultBaseURL is the GitHub API root for this repository's releases.
const DefaultBaseURL = "https://api.github.com/repos/newgrounds-inc/ngchat-cli"

// Interval is how long a fetched answer is reused. GitHub allows 60
// unauthenticated requests an hour per IP, which a shared office NAT
// could exhaust if every launch asked.
const Interval = 24 * time.Hour

// maxBody caps the releases response; 30 releases with their notes are
// well under it, and a hostile or broken proxy cannot make us buffer
// more.
const maxBody = 1 << 20

// timeout bounds the whole request, so a hung connection cannot hold a
// goroutine for the length of a chat session.
const timeout = 10 * time.Second

// Checker finds a newer release. The zero value is not usable: main
// fills it through New, tests point BaseURL at an httptest server.
type Checker struct {
	// BaseURL is the repository's API root, without a trailing slash.
	BaseURL string
	// HTTP makes the request; nil means a client with timeout.
	HTTP *http.Client
	// CachePath is where the last answer is kept; empty disables the
	// cache, so every call fetches.
	CachePath string
	// UserAgent identifies the client to GitHub, which rejects requests
	// without one. It must name the program, never the user.
	UserAgent string
	// Now is the clock; nil means time.Now.
	Now func() time.Time
}

// New returns a Checker against GitHub with its cache in the user's
// cache directory. A cache directory that cannot be resolved leaves the
// cache off rather than failing.
func New(current string) Checker {
	c := Checker{BaseURL: DefaultBaseURL, UserAgent: "ngchat/" + current}
	if dir, err := os.UserCacheDir(); err == nil {
		c.CachePath = filepath.Join(dir, "ngchat", "update.json")
	}
	return c
}

// Eligible reports whether v is a version that can be compared against
// releases at all: a full vMAJOR.MINOR.PATCH tag. "dev", a GoReleaser
// snapshot ("1.0.1-next", no v), a pseudo-version and a +dirty build
// are local builds with no release to be behind; a shorthand like "v2"
// is no release tag this project cuts.
func Eligible(v string) bool {
	return semver.IsValid(v) && semver.Canonical(v) == v &&
		!module.IsPseudoVersion(v)
}

// Newer returns the newest release tag above current, or "" when there
// is none or it could not be determined. A prerelease build (an rc) is
// compared against prereleases too, so an rc tester hears of the next
// rc; a stable build only ever hears of stable releases.
func (c Checker) Newer(ctx context.Context, current string) string {
	if !Eligible(current) {
		return ""
	}
	pre := semver.Prerelease(current) != ""
	latest, err := c.latest(ctx, pre)
	if err != nil || semver.Compare(latest, current) <= 0 {
		return ""
	}
	return latest
}

// cacheEntry is the file at CachePath. Prerelease records which list
// Latest was picked from: a cached rc must not be offered to a build
// that has since moved to a stable release.
type cacheEntry struct {
	Checked    time.Time `json:"checked"`
	Prerelease bool      `json:"prerelease"`
	Latest     string    `json:"latest"`
}

func (c Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// latest is the newest release tag, from the cache when it is fresh;
// "" means there is no release in the channel at all.
func (c Checker) latest(ctx context.Context, pre bool) (string, error) {
	if e, ok := c.readCache(); ok && e.Prerelease == pre {
		age := c.now().Sub(e.Checked)
		if age >= 0 && age < Interval {
			return e.Latest, nil
		}
	}
	tag, err := c.fetch(ctx, pre)
	if err != nil {
		return "", err
	}
	c.writeCache(cacheEntry{Checked: c.now(), Prerelease: pre, Latest: tag})
	return tag, nil
}

// release is the part of a GitHub release object we read.
type release struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

// fetch lists recent releases and picks the highest valid tag. The list
// endpoint is used rather than /releases/latest because the latter
// skips prereleases, which an rc build needs to see. Tags come from the
// network and are later drawn on screen, so only a valid semver tag
// (alphanumerics, dots, hyphens) is ever returned.
func (c Checker) fetch(ctx context.Context, pre bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.BaseURL+"/releases?per_page=30", nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", c.UserAgent)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("releases: %s", resp.Status)
	}
	var list []release
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxBody)).
		Decode(&list); err != nil {
		return "", fmt.Errorf("releases: %w", err)
	}
	best := ""
	for _, r := range list {
		// The tag decides the channel as well as GitHub's flag, so a
		// release published by hand without the flag cannot offer an
		// rc to a stable build.
		isPre := r.Prerelease || semver.Prerelease(r.TagName) != ""
		if r.Draft || (isPre && !pre) || !Eligible(r.TagName) {
			continue
		}
		if best == "" || semver.Compare(r.TagName, best) > 0 {
			best = r.TagName
		}
	}
	// No usable tag is an answer too ("nothing newer"), cached like any
	// other so a stable build before the first stable release does not
	// ask on every launch.
	return best, nil
}

func (c Checker) readCache() (cacheEntry, bool) {
	if c.CachePath == "" {
		return cacheEntry{}, false
	}
	raw, err := os.ReadFile(c.CachePath)
	if err != nil {
		return cacheEntry{}, false
	}
	var e cacheEntry
	if json.Unmarshal(raw, &e) != nil ||
		(e.Latest != "" && !Eligible(e.Latest)) {
		return cacheEntry{}, false
	}
	return e, true
}

// writeCache is best effort: a cache that cannot be written only means
// the next launch asks again.
func (c Checker) writeCache(e cacheEntry) {
	if c.CachePath == "" {
		return
	}
	raw, err := json.Marshal(e)
	if err != nil {
		return
	}
	if os.MkdirAll(filepath.Dir(c.CachePath), 0o700) != nil {
		return
	}
	_ = os.WriteFile(c.CachePath, raw, 0o600)
}
