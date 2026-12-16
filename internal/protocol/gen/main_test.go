package main

import (
	"regexp"
	"strings"
	"testing"
)

// fixture is a minimal spec in the shape ngchat emits: one strict client
// frame and two server frames, one of which nests an object array and a
// buffer of other frames.
const fixture = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "title": "test",
  "x-limits": {"maxFrameBytes": 1024},
  "$defs": {
    "ClientMessage": {"oneOf": [
      {"title": "ClientTypingFrame", "type": "object",
       "description": "The sender is typing.",
       "properties": {
         "name": {"type": "string", "const": "typing"},
         "channelID": {"type": "integer", "exclusiveMinimum": 0, "maximum": 9007199254740991},
         "isMarkdown": {"type": "boolean"}
       },
       "required": ["name", "channelID"], "additionalProperties": false}
    ]},
    "ServerMessage": {"oneOf": [
      {"title": "ServerAwayFrame", "type": "object",
       "properties": {
         "name": {"type": "string", "const": "away"},
         "isAway": {"type": "boolean", "default": false},
         "note": {"type": "string"},
         "action": {"type": "string", "enum": ["add", "remove"]},
         "volume": {"type": "number"}
       },
       "required": ["name"]},
      {"title": "ServerSubscribedFrame", "type": "object",
       "properties": {
         "name": {"type": "string", "const": "subscribed"},
         "userList": {"type": "array", "maxItems": 256, "items": {"type": "object",
           "description": "A roster row.",
           "properties": {"userPageURL": {"type": "string"}, "triggerId": {"type": "string"}},
           "required": ["userPageURL"]}},
         "messageBuffer": {"type": "array", "items": {"oneOf": [
           {"type": "object", "properties": {"name": {"type": "string", "const": "away"}}, "required": ["name"]}
         ]}}
       },
       "required": ["name", "userList", "messageBuffer"]}
    ]}
  }
}`

var spaces = regexp.MustCompile(` +`)

// TestGenerateFixture pins the rules the generator applies: name first,
// int64 integers, pointers only for optional scalars, omitempty only on
// optional fields, nested names from parent and field, raw frame arrays,
// and the decoder covering exactly the server frames.
func TestGenerateFixture(t *testing.T) {
	src, err := generate([]byte(fixture), "abc1234")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	// gofmt aligns columns, so compare with runs of spaces collapsed.
	got := spaces.ReplaceAllString(string(src), " ")
	for _, want := range []string{
		"newgrounds-inc/ngchat abc1234; DO NOT EDIT.",
		"// SHA-256: ",
		"MaxFrameBytes = 1024",
		"Action string",
		`ClientTypingFrameName = "typing"`,
		"// The sender is typing.",
		"type ClientTypingFrame struct {\n\tName       string `json:\"name\"`\n\tChannelID  int64  `json:\"channelID\"`\n\tIsMarkdown *bool  `json:\"isMarkdown,omitempty\"`\n}",
		"IsAway *bool `json:\"isAway,omitempty\"`",
		"Note   string `json:\"note,omitempty\"`",
		"Volume *float64",
		"UserList      []ServerSubscribedFrameUserListItem `json:\"userList\"`",
		"MessageBuffer []json.RawMessage",
		"// Each element is one raw frame (away); decode it with Decode.",
		"// A roster row.",
		"UserPageURL string `json:\"userPageURL\"`",
		"TriggerID   string",
		"case ServerAwayFrameName:\n\t\treturn decodeAs[ServerAwayFrame](data, name)",
	} {
		want = spaces.ReplaceAllString(want, " ")
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q\n%s", want, got)
		}
	}
	if strings.Contains(got, "case ClientTypingFrameName") {
		t.Error("the decoder must not dispatch client frames")
	}
}

// TestGenerateRejects covers the specs the generator must refuse rather
// than half-translate.
func TestGenerateRejects(t *testing.T) {
	tests := []struct {
		name, from, to, wantErr string
	}{
		{"unknown keyword", `"maxFrameBytes": 1024}`, `"maxFrameBytes": 1024}, "$id": "x"`, "does not handle"},
		{"nested unknown keyword", `"description": "A roster row.",`, `"description": "A roster row.", "pattern": "x",`, "does not handle"},
		{"type array", `"note": {"type": "string"}`, `"note": {"type": ["string", "null"]}`, "does not handle"},
		{"no discriminator", `"name": {"type": "string", "const": "typing"},`, `"name": {"type": "string"},`, "no string name const"},
		{"bad title", `"title": "ClientTypingFrame"`, `"title": "TypingFrame"`, "is not Client…Frame"},
		{"buffer row not a frame", `"const": "away"}}, "required"`, `"const": "ghost"}}, "required"`, "not a server frame"},
		{"duplicate name", `"const": "subscribed"`, `"const": "away"`, "appears twice"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			spec := strings.Replace(fixture, tc.from, tc.to, 1)
			if spec == fixture {
				t.Fatalf("fixture edit %q did not apply", tc.from)
			}
			_, err := generate([]byte(spec), "abc1234")
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("err = %v, want one containing %q", err, tc.wantErr)
			}
		})
	}
}

// TestGoName covers the initialism rule field names rely on.
func TestGoName(t *testing.T) {
	tests := map[string]string{
		"name":           "Name",
		"userID":         "UserID",
		"userPageURL":    "UserPageURL",
		"triggerId":      "TriggerID",
		"id":             "ID",
		"motd":           "MOTD",
		"kickedByUserID": "KickedByUserID",
		"maxFrameBytes":  "MaxFrameBytes",
		"isAway":         "IsAway",
	}
	for in, want := range tests {
		if got := goName(in); got != want {
			t.Errorf("goName(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestWrap keeps generated comments inside the column budget.
func TestWrap(t *testing.T) {
	lines := wrap(strings.Repeat("word ", 40), 20)
	for _, l := range lines {
		if len(l) > 20 {
			t.Errorf("line %q exceeds 20 columns", l)
		}
	}
	if got := strings.Join(lines, " "); got != strings.TrimSpace(strings.Repeat("word ", 40)) {
		t.Errorf("wrap lost words: %q", got)
	}
}
