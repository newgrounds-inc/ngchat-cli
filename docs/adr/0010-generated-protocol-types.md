# Protocol types are generated from ngchat's JSON Schema spec

Supersedes the "hand-ported" half of ADR 0002. Its tolerance policy
(strict out, tolerant in) stands unchanged.

ADR 0002 accepted hand-ported wire types with no compile-time link to
the Zod schemas, so every protocol change in `ngchat` had to be redone
here by hand and could be missed. `ngchat` now derives a JSON Schema
2020-12 spec from the same Zod schemas its server validates with
(`src/shared/protocol/protocol.schema.json`, newgrounds-inc/ngchat#35),
and a drift test there fails until it is regenerated. It lists every
client and server frame with a stable `title` and a `name` const as the
discriminator.

## Considered Options

- **Keep hand-porting** — rejected. It is the drift this replaces.
- **A third-party JSON Schema to Go generator** — rejected. They handle
  `oneOf` by discriminator poorly, bring a dependency, and produce
  names and pointer rules we would then fight.
- **Read the spec from the `@newgrounds-inc/ngchat-protocol` npm
  package** — rejected. It gives versioned pins but needs registry auth
  and the network, which breaks the repo's generator convention.
- **A purpose-built walker over the checkout's spec** — chosen.
  `internal/protocol/gen` reads the file from `NGCHAT_UPSTREAM` (no
  default, no network), like `internal/complete/gen`, and writes
  `protocol_gen.go`, whose header names the upstream commit and the
  spec's SHA-256. It accepts only the keywords the spec uses today and
  fails on anything else, so a new schema feature is handled
  deliberately rather than half-translated.

## Rules the generator applies

- One struct per frame, named by its `title` verbatim
  (`ClientTypingFrame`, `ServerServerMessageFrame`), so a name can be
  searched for in both repos. Nested objects take their own `title` if
  the spec gives one, else parent + field (+ `Item` for array
  elements).
- Every integer is `int64`: the spec bounds IDs and timestamps alike to
  ±2^53−1 and cannot tell them apart, and a name-based rule would be a
  guess. `number` is `float64`.
- Required fields are values. Optional fields carry `omitempty`; an
  optional number, boolean or object is a pointer, because its zero
  value is a real value that absence must not be confused with (a
  `kicked` without `channelID` is server-wide). Optional strings and
  arrays stay values: the protocol never gives `""` or `[]` a meaning
  apart from absent.
- An array whose items are a `oneOf` of frames (`subscribed`'s backfill
  buffer) stays `[]json.RawMessage`, decoded row by row through
  `Decode`, so unknown rows keep becoming `Unknown`.
- `x-limits` become constants; `MaxFrameBytes` is the reader's limit.
- The decoder's name switch is generated from the discriminators.

## Consequences

- A protocol change upstream is `NGCHAT_UPSTREAM=<checkout> go
  generate ./internal/protocol` and a compile, not a hand port. CI has
  no checkout, so the generated file is committed and CI cannot detect
  that it is stale; the header's hash says which spec produced it.
- Client frames match the spec field for field by construction, which
  is what the server's strict validation requires.
- `protocol.Message` stays hand-written: one view over the five frames
  that are a chat line (`message`, `meMessage`, `slapMessage`,
  `serverMessage`, `directMessage`), which gap detection and the
  transcript treat as one thing. `Decode` builds it from the generated
  structs, so it cannot drift from them. Every other frame reaches
  callers as its generated type.
- Decoding now type-checks every field the spec declares, including
  ones the CLI never reads, where the hand-ported structs declared only
  what was used. If upstream retypes any field of `authenticated`,
  `channelID` or `subscribed`, that frame becomes `Unknown` and the
  session never finishes joining: it stays connected, kept alive by
  pongs, with no error shown. The server validates every frame it sends
  against these same schemas, so this needs an upstream type change
  this binary predates; regenerating fixes it.
- Frames the CLI does not use yet (`airhorn`, `messageEmbeds`,
  `playSoundEffect`, …) decode to typed values with no consumer, which
  the client ignores as it ignores `Unknown`.
