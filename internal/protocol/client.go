package protocol

// The constructors below fill in each client frame's name discriminator,
// so callers never type a wire name. The server strict-validates these
// frames; the generated structs carry exactly the spec's fields.

// NewAuthenticate builds the first frame on a new socket. Only
// authenticate and ping are accepted pre-auth; the server closes
// unauthenticated sockets after 15s.
func NewAuthenticate(token string) ClientAuthenticateFrame {
	return ClientAuthenticateFrame{Name: ClientAuthenticateFrameName, Token: token}
}

// NewReauthenticate answers a server revalidate with a freshly minted
// chat JWT. The server refuses a token for a different account or one
// whose expiry is not strictly later than the token in force, and caps
// attempts per token (~5), so send at most one per revalidate.
func NewReauthenticate(token string) ClientReauthenticateFrame {
	return ClientReauthenticateFrame{Name: ClientReauthenticateFrameName, Token: token}
}

// NewChatMessage builds a chat line (1..5000 chars) for a subscribed
// channel. Slash commands (/me, /dm, ...) are plain message text parsed
// server-side.
func NewChatMessage(channelID int64, text string) ClientMessageFrame {
	return ClientMessageFrame{Name: ClientMessageFrameName, ChannelID: channelID, Message: text}
}

// NewDeleteMessage requests removal of a public message. Only the server
// broadcast confirms that moderation succeeded.
func NewDeleteMessage(channelID, messageID int64) ClientDeleteMessageFrame {
	return ClientDeleteMessageFrame{Name: ClientDeleteMessageFrameName,
		ChannelID: channelID, MessageID: messageID}
}

// NewGetChannelID builds a channel-name lookup. Names are lowercase on
// the server; callers should lowercase before sending. Unknown names come
// back as an error frame with a redirectChannel.
func NewGetChannelID(channelName string) ClientGetChannelIDFrame {
	return ClientGetChannelIDFrame{Name: ClientGetChannelIDFrameName, ChannelName: channelName}
}

// NewPing builds a heartbeat stamped with epoch milliseconds. The server
// terminates any socket with no inbound traffic for 15 seconds, so
// clients must ping continuously (the browser client uses a 1-5s
// cadence).
func NewPing(unixMilli int64) ClientPingFrame {
	return ClientPingFrame{Name: ClientPingFrameName, Data: ClientPingFrameData{Time: unixMilli}}
}

// NewSubscribe joins a channel by ID; the reply is a subscribed frame
// with the backfill buffer and the roster.
func NewSubscribe(channelID int64) ClientSubscribeFrame {
	return ClientSubscribeFrame{Name: ClientSubscribeFrameName, ChannelID: channelID}
}

// NewTyping signals the user is composing; exempt from flood limits.
func NewTyping(channelID int64) ClientTypingFrame {
	return ClientTypingFrame{Name: ClientTypingFrameName, ChannelID: channelID}
}

// NewUnsubscribe leaves a channel.
func NewUnsubscribe(channelID int64) ClientUnsubscribeFrame {
	return ClientUnsubscribeFrame{Name: ClientUnsubscribeFrameName, ChannelID: channelID}
}
