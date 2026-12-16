# `internal/protocol` — generated wire types

The source of truth is ngchat's JSON Schema spec,
`src/shared/protocol/protocol.schema.json`, which ngchat derives from
the Zod schemas its server validates with; a drift test there keeps it
current. `protocol_gen.go` is generated from it (ADR 0010):

```sh
NGCHAT_UPSTREAM=~/dev/ngchat go generate ./internal/protocol
```

The variable has no default and the generator never uses the network.
The header names the upstream commit and the spec's SHA-256. CI has no
checkout, so it cannot regenerate or notice a stale file: regenerate
whenever upstream's protocol changes, and commit the result.

## What is generated, what is not

- `protocol_gen.go`: one struct per frame named by the spec's `title`
  (`ClientTypingFrame`, `ServerSubscribedFrame`), the `<Title>Name`
  discriminator constants, the `x-limits` constants (`MaxFrameBytes`
  is the client's read limit), and `decodeServerFrame`.
- `client.go`: the `New*` constructors, which fill in each frame's
  name.
- `server.go`: `Decode`, `Unknown`, `FrameName`, and `Message`, the
  hand-written view of the five chat-line frames.

The generator fails on any schema keyword it does not handle. When it
does, extend `gen/main.go` deliberately rather than loosening the
check.

## Type rules

- Every integer is `int64`; `number` is `float64`.
- Optional numbers, booleans and objects are pointers: nil is absent,
  distinct from 0 or false (`kicked.channelID` absent means
  server-wide). Optional strings and arrays are plain values. The spec
  is Zod's input shape, so a field with a default (`away.isAway`) is
  optional there even though the server's output always carries it.
- `subscribed.messageBuffer` is `[]json.RawMessage`; decode each row
  with `Decode`.

## Strict out, tolerant in

The asymmetry matters (ADR 0002):

- Client frames are **strict**: the server rejects unknown fields.
  The generated structs carry exactly the spec's fields, and optional
  ones are `omitempty`, so an unset optional never reaches the wire.
- `Decode` is **tolerant**: unknown names and undecodable payloads
  become `Unknown`, never an error, so old binaries survive protocol
  additions. A field whose type changes upstream makes its whole frame
  `Unknown` until this binary is regenerated; for a handshake frame
  that is a silent hang, not an error (ADR 0010).

Frames the CLI does not act on (`airhorn`, `messageEmbeds`,
`messageReaction`, `reactionsCleared`,
`playSoundEffect`, `playSoundboardTrigger`, `directTyping`) still decode
to their types; the client forwards them and the UI ignores types it
does not switch on.

## `Message` is a view

`Decode` folds the five chat-line frames into `Message` from their
generated structs. Fields a frame does not carry stay zero. Every
backfill row has an `ID`, but live only `message` does: the server
publishes `meMessage`, `slapMessage`, `serverMessage` and `away` before
storing them. `directMessage` is never stored, so it never has one.
The client's dedupe is shaped by this (`docs/internals/client.md`).

## The same drift contract in `internal/complete`

Three embedded lists are reconciled against upstream the same way:

- The slash-command table in `internal/complete/commands.go` is
  reconciled by hand against upstream `slash_commands.ts`; its comment
  names the upstream commit.
- The emote shortcode list (`emotes_gen.go`) and the emoji catalog
  (`emoji_gen.go`) are generated: `NGCHAT_UPSTREAM=<checkout> go
  generate ./internal/complete` (no default for the variable) reads
  upstream's `emoticons.json`/`emoticons-small.json` and
  `emoji_catalog.generated.ts` and writes both files' headers naming
  the upstream commit. Regenerate whenever upstream's emoticon lists or
  emoji catalog change.
