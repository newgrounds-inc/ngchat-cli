package protocol

import "encoding/json"

// envelope is the discriminator every server frame carries.
type envelope struct {
	Name string `json:"name"`
}

// Message is a chat line: the one view of the message, meMessage,
// slapMessage, serverMessage and directMessage frames, which gap
// detection and the transcript treat as one thing. Check Name to tell
// them apart. Message is server-rendered HTML; MessageRaw is the sender's
// original text.
//
// It is hand-written and decoded straight off the wire rather than built
// from the generated frame structs, because the spec under-declares id:
// only message lists it, yet backfill rows are database copies that carry
// id on every frame, and dedupe and gap detection key on it (a backfill
// row without an ID is skipped). TestMessageMatchesSpec keeps every other
// field tied to the generated frames.
type Message struct {
	Name        string   `json:"name"`
	ChannelID   int64    `json:"channelID"`
	ID          *int64   `json:"id"`
	Message     string   `json:"message"`
	MessageRaw  string   `json:"messageRaw"`
	Mentions    []string `json:"mentions"`
	IsSpoiler   bool     `json:"isSpoiler"`
	IsAdmin     bool     `json:"isAdmin"`
	IsChatMod   bool     `json:"isChatMod"`
	UserIcon    string   `json:"userIcon"`
	UserID      int64    `json:"userID"`
	Username    string   `json:"username"`
	UserPageURL string   `json:"userPageURL"`
	ServerTime  int64    `json:"serverTime"`
}

// Unknown is any frame this client does not (yet) understand, including
// known names whose payload failed to decode. Callers must treat it as
// ignorable — that tolerance is what lets old binaries survive protocol
// additions (ADR 0002).
type Unknown struct {
	Name string
}

// FrameName returns the name discriminator of any frame, client or
// server, or "" when the bytes are not a named frame. Loggers use it to
// label frames without decoding them.
func FrameName(data []byte) string {
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return ""
	}
	return env.Name
}

// Decode maps a server frame to its typed value: Message for the five
// chat-line frames, the generated struct for every other frame the spec
// lists. It never fails: unrecognized names and undecodable payloads come
// back as Unknown.
func Decode(data []byte) any {
	var env envelope
	if err := json.Unmarshal(data, &env); err != nil {
		return Unknown{}
	}
	switch env.Name {
	case ServerMessageFrameName, ServerMeMessageFrameName,
		ServerSlapMessageFrameName, ServerServerMessageFrameName,
		ServerDirectMessageFrameName:
		return decodeAs[Message](data, env.Name)
	default:
		return decodeServerFrame(env.Name, data)
	}
}

// decodeAs returns a T by value so consumers can type-switch on values;
// a payload that does not fit becomes Unknown, per the drift policy. The
// generated decodeServerFrame calls it too.
func decodeAs[T any](data []byte, name string) any {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return Unknown{Name: name}
	}
	return v
}
