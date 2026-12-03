# AGENTS.md

Guidance for coding agents working in this repository. `CLAUDE.md`
imports it so Claude Code picks it up too. Read the linked docs when
their trigger applies; do not read them all up front.

## Commands

```sh
go build ./cmd/ngchat            # build the binary
go vet ./...                     # vet everything
go test ./...                    # unit tests (no network, no keyring)
go test -run TestDecodeTolerance ./internal/protocol   # a single test
go test -tags e2e ./e2e          # the binary in a pty against loopback fakes
go test -tags keyring -run TestKeyringRoundTrip ./internal/auth   # real OS keyring, opt-in
go test -cover ./internal/...    # coverage per package
goreleaser release --snapshot --clean     # local cross-platform build check
NGCHAT_UPSTREAM=~/dev/ngchat go generate ./internal/complete   # regen embedded lists
NGCHAT_UPSTREAM=~/dev/ngchat go generate ./internal/protocol   # regen wire types from the spec
go run ./cmd/demo                # ngchat against a made-up room on loopback
docs/media/record.sh             # re-record the README GIF and theme shots (Docker)
```

UI work, or anything recorded for the README: `cmd/demo`, never a
session on the real site; `docs/media.md` covers the room and the
recordings.

Verifying a protocol or auth change live, watching a token renewal, or
running against the NG-internal dev stack: `docs/smoke.md` (the
headless `cmd/smoke` harness; `cmd/ngchat` is for UI work only).

Tagging a release candidate or `v1.0.0`: `docs/release.md` (the pin
commit, what the `v*` tag triggers, and what to do when the workflow
fails).

## Architecture

Four layers, each one package, with a channel as the only seam between
network and UI, plus four pure packages the UI draws with, one step
both binaries share to start a run, and the release check. Each has a doc in
`docs/internals/` naming its invariants and gotchas; read it before
changing that package.

- `internal/auth` — credentials, site login, chat JWT minting, the
  keyring/file store. `docs/internals/auth.md`, with
  `docs/site-login-endpoints.md` as the site contract.
- `internal/protocol` — wire types generated from ngchat's JSON
  Schema spec: strict out, tolerant in. Regenerating, and the
  generated emote/emoji lists: `docs/internals/protocol.md`.
- `internal/client` — the session state machine: renewal in place,
  gap detection, stop vs retry. `docs/internals/client.md`.
- `internal/render` — server HTML to ANSI, and the control-character
  boundary every network string crosses. `docs/internals/render.md`.
- `internal/theme` — colors by role, never by value.
  `docs/internals/theme.md`.
- `internal/splash` — the opening screen's art and effect.
  `docs/internals/splash.md`.
- `internal/complete` — tab-completion sources and ranking.
  `docs/internals/complete.md`.
- `internal/transcript` — the chat log and the reader's anchor; owns
  its viewport. `docs/internals/transcript.md`.
- `internal/ui` — Bubble Tea: the chrome, splash timing, the login
  form, the completion list. `docs/internals/ui.md`.
- `internal/run` — the one "prepare a run" step both binaries call:
  environment, site, credential source, chat-URL check,
  `client.Config`. `docs/internals/run.md`.
- `internal/update` — the daily "newer release" check against GitHub;
  notices only, never installs (ADR 0011). `docs/internals/update.md`.

Outside the layers, `e2e/` (build tag `e2e`) runs the built binary in
a pseudo-terminal against a fake site and chat server and reads the
screen back through an emulator (ADR 0009). Touching exit paths, the
debug log, reconnects or terminal modes: `docs/internals/e2e.md`.

The protocol types, the emote list and the emoji catalog are
regenerated from the private `ngchat` checkout with `go generate`
(ADR 0010 for the protocol, ADR 0006 for the lists); the
slash-command table is still synced by hand. CI has no checkout, so
a change upstream is a regeneration and a commit here.

## Conventions

- Every exported type, function, and package carries a doc comment
  explaining *why*, not what. Match that density; comments here earn
  their place by naming a constraint or a gotcha.
- Decisions with tradeoffs go in `docs/adr/` as short prose ADRs
  (context → options → consequences). Domain vocabulary lives in
  `CONTEXT.md`; use those terms ("re-mint", "backfill buffer", "gap",
  not "refresh", "scrollback", "history").
- `docs/roadmap.md` lists what is out of scope and planned;
  `docs/manual-test-plan.md` is the hands-on pass per platform.
- Commit straight to `main`; do not open a branch or pull request
  unless asked. CI runs on every push to `main`.
- Secrets never touch stdout or logs; `cmd/smoke` prints summaries
  only.
- Tests are table-driven and hermetic: no network (use `httptest`), and
  no writes to the real OS keyring or config dir (override
  `XDG_CONFIG_HOME` and exercise the file fallback). Terminal styling
  is stripped with an ANSI regexp before comparing, so assertions hold
  under any color profile.
