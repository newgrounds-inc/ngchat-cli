//go:generate go run ./gen

// Package protocol holds the NG Chat wire types. The structs in
// protocol_gen.go are generated from the JSON Schema spec ngchat derives
// from its Zod schemas (src/shared/protocol/protocol.schema.json, ADR
// 0010); regenerate with NGCHAT_UPSTREAM=<checkout> go generate.
//
// The server strict-validates client frames, rejecting unknown fields, so
// what this package sends must match the spec exactly. Server frames are
// decoded tolerantly instead (Decode, ADR 0002), so server-side additions
// never break this client.
package protocol
