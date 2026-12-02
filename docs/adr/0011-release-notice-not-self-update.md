# A newer release is announced, never installed

People install ngchat three ways: `go install …@tag`, an archive from
the GitHub release, and perhaps Homebrew or Scoop later. Nothing told
them when a release came out, so an rc tester could run a fixed bug
for days. The question was how far to go: tell them, or update the
binary for them.

## Considered Options

- **A notice from the GitHub releases API** — chosen. At startup, off
  the UI loop, `internal/update` lists the repository's releases,
  picks the newest tag in the running build's channel, and the UI
  shows one event row naming it and the `go install` line. The answer
  is cached for 24 hours in the user cache directory, because
  unauthenticated GitHub requests are capped at 60 an hour per IP and
  a shared NAT would reach that. Every failure is silent. The repo is
  public, so no token is needed.
- **Self-update (download and swap the binary)** — rejected for now.
  Each install path needs a different action, and rewriting a binary
  that `go install` or a package manager owns fights that tool.
  Windows cannot overwrite a running `.exe`, so the swap needs a
  rename dance. Above all, `checksums.txt` is published from the same
  release as the archives and is not signed: a self-updater would run
  whatever the release serves, turning "a compromised release reaches
  people who download it" into "it reaches everyone at their next
  launch". Revisit once releases are signed (cosign or minisign, with
  the key pinned in the binary).
- **`/releases/latest`** — rejected. It skips prereleases, and before
  `v1.0.0` every release is one, so an rc tester would never hear of
  the next rc. The list endpoint with a channel rule replaces it: a
  prerelease build compares against everything, a stable build only
  against stable releases. The cache records which channel it holds,
  so a build that moves from an rc to a stable release never sees an
  rc offered from the old answer.
- **The chat server advertises the current client version** in its
  `authenticated` frame — deferred, not rejected. It needs an upstream
  protocol change, but it has no rate limit or GitHub dependency, and
  a `min_client` field there could refuse or warn a client the
  protocol has left behind, which a GitHub check cannot. A good next
  step if a breaking protocol change is ever planned.
- **A notice in the status bar** — rejected. The status bar is one
  truncated line already full of state; an event row can carry the
  whole `go install` command, and it is read once and scrolls away.
  It is held until the first backfill finishes so the history cannot
  bury it.

## Consequences

- `-version` had to become honest first: a `go install` build carried
  no GoReleaser stamp and said `dev`. It now reads the module tag from
  the build info, and only a clean tag counts, so a checkout build
  (`(devel)`, a pseudo-version, `+dirty`) never checks or claims a
  release.
- A clean tagged checkout does report its tag, so the e2e harness sets
  `NGCHAT_NO_UPDATE_CHECK=1`; any new harness that runs the binary
  must do the same or reach GitHub.
- Each launch past the cache window sends one request to
  `api.github.com` carrying `User-Agent: ngchat/<version>` and the
  user's IP. The README says so, and `NGCHAT_NO_UPDATE_CHECK=1` turns
  it off.
- Tags from the network are drawn on screen. Only a valid semver tag
  (alphanumerics, dots, hyphens) is accepted from the API or the
  cache, so the check needs no pass through `render`.
- A new direct dependency, `golang.org/x/mod` (Go team, no transitive
  imports), for semver comparison and pseudo-version detection, rather
  than a hand-rolled comparator for rc ordering.
