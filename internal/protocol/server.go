package protocol

import "encoding/json"

// envelope is the discriminator every server frame carries.
type envelope struct {
	Name string `json:"name"`
}

// Message is a chat line: one view of the message, meMessage,
// slapMessage, serverMessage and directMessage frames, which gap
// detection and the transcript treat as one thing. Check Name to tell
// them apart. Message is server-rendered HTML; MessageRaw is the sender's
// original text. Decode builds it from the generated frame structs, so a
// field a frame does not carry is left zero: only message has IsSpoiler,
// meMessage and serverMessage carry no user decoration, and directMessage
// has no ID. ID is set on every backfill row but, live, only on message:
// the server sends the other kinds before it stores them.
type Message struct {
	Name        string
	ChannelID   int64
	ID          *int64
	Message     string
	MessageRaw  string
	Mentions    []string
	IsSpoiler   bool
	IsAdmin     bool
	IsChatMod   bool
	UserIcon    string
	UserID      int64
	Username    string
	UserPageURL string
	ServerTime  int64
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
	return asMessage(decodeServerFrame(env.Name, data))
}

// asMessage folds the five chat-line frames into Message and passes every
// other value through unchanged.
func asMessage(v any) any {
	switch f := v.(type) {
	case ServerMessageFrame:
		return Message{Name: f.Name, ChannelID: f.ChannelID, ID: f.ID,
			Message: f.Message, MessageRaw: f.MessageRaw, Mentions: f.Mentions,
			IsSpoiler: f.IsSpoiler, IsAdmin: f.IsAdmin, IsChatMod: f.IsChatMod,
			UserIcon: f.UserIcon, UserID: f.UserID, Username: f.Username,
			UserPageURL: f.UserPageURL, ServerTime: f.ServerTime}
	case ServerMeMessageFrame:
		return Message{Name: f.Name, ChannelID: f.ChannelID, ID: f.ID,
			Message: f.Message, MessageRaw: f.MessageRaw, Mentions: f.Mentions,
			UserID: f.UserID, Username: f.Username, ServerTime: f.ServerTime}
	case ServerSlapMessageFrame:
		return Message{Name: f.Name, ChannelID: f.ChannelID, ID: f.ID,
			Message: f.Message, MessageRaw: f.MessageRaw, Mentions: f.Mentions,
			IsAdmin: f.IsAdmin, IsChatMod: f.IsChatMod, UserIcon: f.UserIcon,
			UserID: f.UserID, Username: f.Username, UserPageURL: f.UserPageURL,
			ServerTime: f.ServerTime}
	case ServerServerMessageFrame:
		var channelID int64
		if f.ChannelID != nil {
			channelID = *f.ChannelID
		}
		return Message{Name: f.Name, ChannelID: channelID, ID: f.ID,
			Message: f.Message, MessageRaw: f.MessageRaw,
			ServerTime: f.ServerTime}
	case ServerDirectMessageFrame:
		return Message{Name: f.Name, ChannelID: f.ChannelID,
			Message: f.Message, MessageRaw: f.MessageRaw,
			IsAdmin: f.IsAdmin, IsChatMod: f.IsChatMod, UserIcon: f.UserIcon,
			UserID: f.UserID, Username: f.Username, UserPageURL: f.UserPageURL,
			ServerTime: f.ServerTime}
	default:
		return v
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
