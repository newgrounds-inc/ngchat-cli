package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"github.com/coder/websocket"

	"github.com/newgrounds-inc/ngchat-cli/internal/protocol"
)

// msgFrame builds a server message frame with the given ID.
func msgFrame(id int64) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(
		`{"name":"message","id":%d,"channelID":1,"message":"m%d","username":"bob"}`,
		id, id))
}

// drain collects everything currently buffered on the event channel.
func drain(c *Client) []Event {
	var out []Event
	for {
		select {
		case e := <-c.events:
			out = append(out, e)
		default:
			return out
		}
	}
}

// msgIDs extracts the IDs of message events, in emitted order.
func msgIDs(events []Event) []int64 {
	var ids []int64
	for _, e := range events {
		if m, ok := e.Msg.(protocol.Message); ok && m.ID != nil {
			ids = append(ids, *m.ID)
		}
	}
	return ids
}

func withID(id int64) protocol.Message {
	return protocol.Message{Name: "message", ID: &id}
}

func TestLiveDuringDeletionRebuild(t *testing.T) {
	c := New(Config{})
	c.epoch = "a"
	c.markSeen(withID(50))
	c.syncDeletions(t.Context(), protocol.ServerMessageDeletionSyncFrame{Epoch: "b"})
	c.markSeen(withID(51))
	c.deliverBackfill(t.Context(), protocol.ServerSubscribedFrame{
		MessageBuffer: []json.RawMessage{msgFrame(50)},
	})
	if got := fmt.Sprint(msgIDs(drain(c))); got != "[50]" {
		t.Fatalf("rebuild replayed %s", got)
	}
	c.deliverBackfill(t.Context(), protocol.ServerSubscribedFrame{
		MessageBuffer: []json.RawMessage{msgFrame(51), msgFrame(50)},
	})
	if got := msgIDs(drain(c)); len(got) != 0 {
		t.Fatalf("replayed retained messages %v", got)
	}
}

func TestDeletionReconnectOrderAndGap(t *testing.T) {
	for _, tc := range []struct {
		name, epoch string
		newest      int64
		deleted     []int64
		gap         bool
		replay      int
	}{
		{"restart with identical buffer", "b", 50, nil, false, 25},
		{"restart with disjoint buffer", "b", 75, nil, true, 25},
		{"deletion exposes older row", "a", 49, []int64{50}, false, 0},
		{"deletions and new message", "a", 51, []int64{49, 50}, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := New(Config{})
			c.epoch = "a"
			for id := int64(26); id <= 50; id++ {
				c.markSeen(withID(id))
			}
			c.syncDeletions(t.Context(), protocol.ServerMessageDeletionSyncFrame{
				Epoch: tc.epoch, MessageIDs: tc.deleted,
			})
			var buf []json.RawMessage
			for id := tc.newest; len(buf) < 25; id-- {
				if !c.deleted[id] {
					buf = append(buf, msgFrame(id))
				}
			}
			c.deliverBackfill(t.Context(), protocol.ServerSubscribedFrame{MessageBuffer: buf})
			events := drain(c)
			ids := msgIDs(events)
			if events[1].Gap != tc.gap || len(ids) != tc.replay {
				t.Fatalf("gap %v, replay %v", events[1].Gap, ids)
			}
			for i, id := range ids {
				if id != tc.newest-int64(len(ids)-1-i) {
					t.Fatalf("unexpected replay order %v", ids)
				}
			}
		})
	}
}

func TestDeletionSyncBeforeBackfill(t *testing.T) {
	c := New(Config{})
	ctx := context.Background()
	id := int64(12)
	for _, tc := range []struct {
		epoch string
		reset bool
		want  string
	}{
		{"a", false, "[11]"},
		{"a", false, "[]"},
		{"b", true, "[11]"},
	} {
		c.syncDeletions(ctx, protocol.ServerMessageDeletionSyncFrame{
			Epoch: tc.epoch, MessageIDs: []int64{id},
		})
		c.deliverBackfill(ctx, protocol.ServerSubscribedFrame{
			MessageBuffer: []json.RawMessage{msgFrame(id), msgFrame(11)},
			Notifications: []protocol.ServerSubscribedFrameNotificationsItem{
				{SourceMessageID: &id}, {ID: &id, MessageType: "directMessage"},
			},
		})
		events := drain(c)
		if d := events[0].Msg.(Deletions); d.Reset != tc.reset || len(d.IDs) != 1 || d.IDs[0] != id {
			t.Fatalf("deletions = %+v", d)
		}
		notes := events[1].Msg.(protocol.ServerSubscribedFrame).Notifications
		if len(notes) != 1 || notes[0].MessageType != "directMessage" {
			t.Fatalf("notifications = %+v", notes)
		}
		if got := fmt.Sprint(msgIDs(events)); got != tc.want || c.markSeen(withID(id)) {
			t.Fatalf("epoch %s: messages %s, want %s, deleted live row must stay hidden", tc.epoch, got, tc.want)
		}
	}
}

func TestMarkSeenDeduplicates(t *testing.T) {
	c := New(Config{})
	if !c.markSeen(withID(1)) {
		t.Fatal("first sighting should be new")
	}
	if c.markSeen(withID(1)) {
		t.Error("second sighting should be a duplicate")
	}
	if !c.markSeen(withID(2)) {
		t.Error("distinct ID should be new")
	}
}

// TestMarkSeenNilIDAlwaysPasses: a live line without an ID is keyed by its
// content, which a genuine repeat in the same second shares, so it must
// display rather than be dropped as a false duplicate. It still counts as
// history for gap detection.
func TestMarkSeenNilIDAlwaysPasses(t *testing.T) {
	c := New(Config{})
	m := protocol.Message{Name: "meMessage", UserID: 1, MessageRaw: "waves",
		ServerTime: 1_700_000_000_987}
	if !c.markSeen(m) || !c.markSeen(m) {
		t.Error("nil-ID lines must never be treated as duplicates")
	}
	if !c.everSaw {
		t.Error("a nil-ID line should count as history for gap detection")
	}
	if len(c.seenOrder) != 1 {
		t.Errorf("remembered %d keys for one line, want 1", len(c.seenOrder))
	}
}

// lineFrame builds a backfill row for a chat-line kind other than message.
func lineFrame(name string, id, serverTime int64, raw string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(
		`{"name":%q,"id":%d,"channelID":1,"userID":1,"username":"bob",`+
			`"message":%q,"messageRaw":%q,"serverTime":%d}`,
		name, id, raw, raw, serverTime))
}

// TestDeliverBackfillMatchesLiveLinesWithoutIDs: only message frames carry
// their ID live, so the backfill copy of any other kind is matched to its
// live copy by kind, author, text and second. The stored time is whole
// seconds, truncated or rounded from the live millisecond time.
func TestDeliverBackfillMatchesLiveLinesWithoutIDs(t *testing.T) {
	const live = int64(1_700_000_000_987)
	liveMe := protocol.Message{Name: "meMessage", UserID: 1, MessageRaw: "waves",
		ServerTime: live}
	liveAway := protocol.ServerAwayFrame{Name: "away", UserID: 1,
		AwayMessageRaw: "bob is back.", ServerTime: live}
	tests := []struct {
		name     string
		seen     []any
		buffer   []json.RawMessage
		wantGap  bool
		wantRows int
	}{
		{"first join shows a backfilled /me",
			nil,
			[]json.RawMessage{lineFrame("meMessage", 42, 1_700_000_000_000, "waves")},
			false, 1},
		{"stored time truncated",
			[]any{liveMe},
			[]json.RawMessage{lineFrame("meMessage", 42, 1_700_000_000_000, "waves")},
			false, 0},
		{"stored time rounded up",
			[]any{liveMe},
			[]json.RawMessage{lineFrame("meMessage", 42, 1_700_000_001_000, "waves")},
			false, 0},
		{"away row keyed by its stored messageRaw",
			[]any{liveAway},
			[]json.RawMessage{lineFrame("away", 43, 1_700_000_000_000, "bob is back.")},
			false, 0},
		{"different text is a new line",
			[]any{liveMe},
			[]json.RawMessage{lineFrame("meMessage", 42, 1_700_000_000_000, "nods")},
			true, 1},
		{"two seconds off is a new line",
			[]any{liveMe},
			[]json.RawMessage{lineFrame("meMessage", 42, 1_700_000_002_000, "waves")},
			true, 1},
		{"same text, other kind is a new line",
			[]any{liveMe},
			[]json.RawMessage{lineFrame("slapMessage", 42, 1_700_000_000_000, "waves")},
			true, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := New(Config{})
			for _, m := range tc.seen {
				c.markSeen(m)
			}
			c.deliverBackfill(context.Background(),
				protocol.ServerSubscribedFrame{ChannelID: 1, MessageBuffer: tc.buffer})
			events := drain(c)
			if events[0].Gap != tc.wantGap {
				t.Errorf("Gap = %v, want %v", events[0].Gap, tc.wantGap)
			}
			var replayed int
			for _, e := range events {
				if e.Backfill {
					replayed++
				}
			}
			if replayed != tc.wantRows {
				t.Errorf("replayed %d rows, want %d", replayed, tc.wantRows)
			}
		})
	}
}

// TestBackfillReplayIsRemembered: a row first seen in a backfill must be
// skipped by the next one, or every reconnect re-shows the whole buffer.
func TestBackfillReplayIsRemembered(t *testing.T) {
	c := New(Config{})
	sub := protocol.ServerSubscribedFrame{ChannelID: 1, MessageBuffer: []json.RawMessage{
		lineFrame("serverMessage", 5, 1_700_000_000_000, "restarting"),
		lineFrame("away", 4, 1_700_000_000_000, "bob is back."),
	}}
	c.deliverBackfill(context.Background(), sub)
	drain(c)
	c.deliverBackfill(context.Background(), sub)
	for _, e := range drain(c) {
		if e.Backfill || e.Gap {
			t.Fatalf("second replay emitted %+v", e)
		}
	}
}

// TestMarkSeenWindowEvicts bounds memory over a long session; the oldest IDs
// fall out and would be re-shown if the server ever replayed them.
func TestMarkSeenWindowEvicts(t *testing.T) {
	c := New(Config{})
	for id := int64(1); id <= dedupeWindow; id++ {
		c.markSeen(withID(id))
	}
	if c.markSeen(withID(1)) {
		t.Error("ID 1 should still be within the window")
	}
	c.markSeen(withID(dedupeWindow + 1)) // evicts the oldest
	if !c.markSeen(withID(1)) {
		t.Error("ID 1 should have been evicted from the window")
	}
	if len(c.seen) != len(c.seenOrder) {
		t.Errorf("index and order drifted: %d vs %d",
			len(c.seen), len(c.seenOrder))
	}
}

// TestDeliverBackfillReversesOrder: the buffer arrives newest-first, and the
// transcript has to read downward.
func TestDeliverBackfillReversesOrder(t *testing.T) {
	c := New(Config{})
	sub := protocol.ServerSubscribedFrame{ChannelID: 1, MessageBuffer: []json.RawMessage{
		msgFrame(3), msgFrame(2), msgFrame(1),
	}}
	c.deliverBackfill(context.Background(), sub)

	events := drain(c)
	if len(events) == 0 {
		t.Fatal("no events emitted")
	}
	if _, ok := events[0].Msg.(protocol.ServerSubscribedFrame); !ok {
		t.Errorf("first event is %T, want Subscribed", events[0].Msg)
	}
	got := msgIDs(events)
	want := []int64{1, 2, 3}
	if len(got) != len(want) {
		t.Fatalf("emitted IDs %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("emitted IDs %v, want %v", got, want)
		}
	}
}

func TestDeliverBackfillGapDetection(t *testing.T) {
	tests := []struct {
		name    string
		seed    []int64 // IDs already displayed before the reconnect
		buffer  []int64
		wantGap bool
		wantNew []int64
	}{
		{"first subscribe is never a gap",
			nil, []int64{3, 2, 1}, false, []int64{1, 2, 3}},
		{"overlap means continuous history",
			[]int64{1, 2}, []int64{3, 2, 1}, false, []int64{3}},
		{"miss between overlaps",
			[]int64{49, 51}, []int64{51, 50, 49}, false, []int64{50}},
		{"interior miss and older tail",
			[]int64{49, 51}, []int64{52, 51, 50, 49, 48}, false, []int64{50, 52}},
		{"no overlap means history was lost",
			[]int64{100}, []int64{3, 2, 1}, true, []int64{1, 2, 3}},
		{"empty buffer cannot prove a gap",
			[]int64{100}, nil, false, nil},
		{"fully duplicate buffer is not a gap",
			[]int64{1, 2, 3}, []int64{3, 2, 1}, false, nil},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := New(Config{})
			for _, id := range tc.seed {
				c.markSeen(withID(id))
			}
			var buf []json.RawMessage
			for _, id := range tc.buffer {
				buf = append(buf, msgFrame(id))
			}
			c.deliverBackfill(context.Background(),
				protocol.ServerSubscribedFrame{ChannelID: 1, MessageBuffer: buf})

			events := drain(c)
			if events[0].Gap != tc.wantGap {
				t.Errorf("Gap = %v, want %v", events[0].Gap, tc.wantGap)
			}
			got := msgIDs(events)
			if len(got) != len(tc.wantNew) {
				t.Fatalf("replayed %v, want %v", got, tc.wantNew)
			}
			for i := range tc.wantNew {
				if got[i] != tc.wantNew[i] {
					t.Fatalf("replayed %v, want %v", got, tc.wantNew)
				}
			}
		})
	}
}

// TestDeliverBackfillSkipsUndecodable keeps a malformed buffer entry from
// aborting the whole replay.
func TestDeliverBackfillSkipsUndecodable(t *testing.T) {
	c := New(Config{})
	c.deliverBackfill(context.Background(), protocol.ServerSubscribedFrame{
		ChannelID: 1,
		MessageBuffer: []json.RawMessage{
			msgFrame(2),
			json.RawMessage(`{"name":"userJoined","username":"bob"}`),
			json.RawMessage(`garbage`),
			msgFrame(1),
		},
	})
	if got := msgIDs(drain(c)); len(got) != 2 {
		t.Errorf("replayed %v, want the 2 decodable messages", got)
	}
}

func TestCloseReason(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"close error", websocket.CloseError{
			Code: websocket.StatusNormalClosure, Reason: "idle timeout",
		}, "idle timeout"},
		{"wrapped close error", fmt.Errorf("read: %w", websocket.CloseError{
			Code: websocket.StatusNormalClosure, Reason: "server close",
		}), "server close"},
		{"plain error", errors.New("connection reset"), ""},
		{"nil error", nil, ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := closeReason(tc.err); got != tc.want {
				t.Errorf("closeReason() = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestNoReconnectReasons pins the close reasons that must end the session
// rather than trigger the reconnect loop.
func TestNoReconnectReasons(t *testing.T) {
	for _, reason := range []string{"client close", "server close",
		"idle timeout"} {
		if !noReconnectReasons[reason] {
			t.Errorf("%q should suppress reconnect", reason)
		}
	}
	for _, reason := range []string{"", "going away", "abnormal closure"} {
		if noReconnectReasons[reason] {
			t.Errorf("%q should allow reconnect", reason)
		}
	}
}

// TestSendChatRequiresChannel: writes before subscribe must fail loudly
// rather than silently dropping the user's line.
func TestSendChatRequiresChannel(t *testing.T) {
	c := New(Config{})
	if err := c.SendChat("hi"); err == nil {
		t.Error("SendChat should fail before a channel is joined")
	}
	c.SendTyping() // must not panic when disconnected
}
