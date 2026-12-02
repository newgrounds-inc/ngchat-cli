# `internal/update` — the newer-release notice

One question, asked at most once a day: is there a release above the
running version? The answer becomes one event row in the transcript.
Nothing is downloaded or replaced; ADR 0011 has why.

## Who checks

`cmd/ngchat` resolves its version first (`buildVersion`: the
GoReleaser stamp, else a clean tag from `go install`'s build info,
else `dev`). Only an `Eligible` version checks: a full
`vMAJOR.MINOR.PATCH` tag with no `+build` suffix and not a
pseudo-version. `dev`, `(devel)`, a checkout build, a dirty tree and
a GoReleaser snapshot (stamped `1.0.1-next`, no `v`; releases are
stamped with `{{.Tag}}`) never touch the network.
`NGCHAT_NO_UPDATE_CHECK` turns it off for anyone. `cmd/smoke` never
checks.

A clean tagged checkout *is* eligible (it reports the tag), so the e2e
harness sets `NGCHAT_NO_UPDATE_CHECK=1` or a test run on a pin commit
would call GitHub.

## Channels

The running version picks the channel. A prerelease (`-rc.N`) compares
against prereleases and stable releases, so an rc tester hears of the
next rc; a stable build only ever sees stable releases. That is why
the check lists `/releases?per_page=30` instead of
`/releases/latest`, which skips prereleases. A tag with a prerelease
suffix counts as a prerelease even when GitHub's flag is off, so a
release published by hand cannot offer an rc to a stable build.
Drafts, shorthand tags (`v2`) and tags that are not clean semver are
dropped, so nothing but `[0-9A-Za-z.-]` from the network can reach
the screen.

## The cache

`update.json` in `os.UserCacheDir()/ngchat` holds the time, the
channel, and the newest tag ("" for none). It is reused for
`Interval` (24h) when the channel matches and the clock has not gone
backwards; GitHub allows 60 unauthenticated requests an hour per IP,
and a shared office NAT is the case that matters. A failed fetch is
not cached, so the next launch tries again; an empty answer is, so a
stable build before the first stable release does not ask every time.
A cache that will not parse, or holds a tag that is not clean, is
ignored.

## In the UI

`ui.Options.UpdateNotice` runs once as a `tea.Cmd` at `Init`, off the
loop, and its line comes back as `updateMsg`. The UI knows nothing
about GitHub. A line that arrives before the first `BackfillDone` is
held and pushed right after the MOTD, so the backfill cannot scroll it
off; after that it lands at once. Reconnects never repeat it.
