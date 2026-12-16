//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

const gapRow = "── reconnected · older messages missing ──"

func TestModeratorDeletion(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tm := w.start(t, opts{cols: 100, rows: 24})
	c := w.chat.waitConn(10 * time.Second)
	c.send(frame{"name": "revalidated", "isChatMod": true, "serverTime": now()})
	line := chatMessage("remove this line")
	line["id"] = 421
	c.send(frame{"name": "messageDeletionSync", "channelID": channelID,
		"epoch": "first", "messageIDs": []int{422}})
	stale := chatMessage("already deleted")
	stale["id"] = 422
	c.send(stale)
	c.send(line)
	c.send(frame{"name": "messageDeleted", "channelID": channelID + 1, "messageID": 421})
	tm.waitFor("remove this line", 5*time.Second)
	if strings.Contains(tm.screen(), "already deleted") {
		t.Fatal("sync failed to suppress a stale message")
	}
	tm.send("/delete\r")
	tm.waitFor("#421 remove this line", 5*time.Second)
	tm.send("/delete #421\r")
	req := c.expect("deleteMessage", 5*time.Second)
	if len(req) != 3 || req["messageID"] != float64(421) || req["channelID"] != float64(channelID) {
		t.Fatalf("delete request = %v", req)
	}
	c.send(frame{"name": "deleteMessageFailed", "channelID": channelID, "messageID": 421})
	tm.waitFor("could not delete message #421", 5*time.Second)
	if !strings.Contains(tm.screen(), "remove this line") {
		t.Fatal("rejected request removed the message")
	}
	c.send(frame{"name": "messageDeleted", "channelID": channelID, "messageID": 421})
	c.send(line)
	c.send(chatMessage("still here"))
	tm.waitFor("still here", 5*time.Second)
	if strings.Contains(tm.screen(), "remove this line") {
		t.Fatal("deleted message still visible")
	}
	tm.send(keyCtrlC)
	tm.waitExit(10 * time.Second)
}

// TestOutageBacksOffAndRecovers covers the §6 network-drop and
// server-down rows: the socket dies, the server refuses upgrades for a
// while, the status bar says so, the debug log shows the backoff
// doubling, and once the server is back the messages sent meanwhile
// arrive from the backfill with no gap row, since it overlaps what was
// already shown. The bar counts down to the next dial without the raw
// dial error, and the recovery is marked with a plain divider.
func TestOutageBacksOffAndRecovers(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	before := chatMessage("sent before the drop")
	during := []frame{chatMessage("sent during the drop 1"),
		chatMessage("sent during the drop 2")}
	w.chat.configure(func(cs *chatServer) {
		cs.buffer = func(attempt int) []frame {
			if attempt == 1 {
				return nil
			}
			// Newest first, overlapping the one message already seen.
			return []frame{during[1], during[0], before}
		}
	})
	tm := w.start(t, opts{args: []string{"-debug"}, cols: 120, rows: 30})

	c := w.chat.waitConn(10 * time.Second)
	c.send(before)
	tm.waitFor("sent before the drop", 10*time.Second)

	w.chat.down.Store(true)
	c.drop()
	tm.waitFor("reconnecting…", 10*time.Second)
	// Refused attempts at about 1s and 3s; the next waits 4s.
	tm.waitFor("retry in", 5*time.Second)
	if bar := tm.row(0); strings.Contains(bar, "dial") {
		t.Errorf("status bar shows the raw dial error: %q", bar)
	}
	time.Sleep(4 * time.Second)
	w.chat.down.Store(false)

	w.chat.waitConn(20 * time.Second)
	tm.waitFor("#general · online", 10*time.Second)
	tm.waitFor("sent during the drop 2", 5*time.Second)
	screen := tm.screen()
	if !strings.Contains(screen, "sent during the drop 1") {
		t.Errorf("backfilled message missing:\n%s", screen)
	}
	if strings.Contains(screen, gapRow) {
		t.Errorf("gap row shown for an overlapping backfill:\n%s", screen)
	}
	if !strings.Contains(screen, "── reconnected ") {
		t.Errorf("no reconnected divider:\n%s", screen)
	}
	if n := strings.Count(screen, "sent before the drop"); n != 1 {
		t.Errorf("message seen before the drop shown %d times, want 1", n)
	}

	tm.send(keyCtrlC)
	if code := tm.waitExit(10 * time.Second); code != 0 {
		t.Errorf("exit status = %d, want 0", code)
	}
	log, err := os.ReadFile(expectedLogPath(w))
	if err != nil {
		t.Fatal(err)
	}
	waits := regexp.MustCompile(`msg=reconnecting after=(\S+)`).
		FindAllStringSubmatch(string(log), -1)
	var got []string
	for _, m := range waits {
		got = append(got, m[1])
	}
	if len(got) < 3 || got[0] != "1s" || got[1] != "2s" || got[2] != "4s" {
		t.Errorf("backoff = %v, want it to start 1s, 2s, 4s", got)
	}
}

// TestGapRowOnceForMissedMessages covers the §6 long-drop row: a
// backfill that shares nothing with what was shown means messages were
// lost, and the gap row says so exactly once. A later reconnect whose
// backfill does overlap adds no second row.
func TestGapRowOnceForMissedMessages(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	seen := chatMessage("live before the gap")
	missed := []frame{chatMessage("after the gap 1"), chatMessage("after the gap 2")}
	w.chat.configure(func(cs *chatServer) {
		cs.buffer = func(attempt int) []frame {
			switch attempt {
			case 1:
				return nil
			default:
				// Neither attempt 2 nor 3 includes seen; attempt 3
				// overlaps attempt 2's rows.
				return []frame{missed[1], missed[0]}
			}
		}
	})
	tm := w.start(t, opts{cols: 120, rows: 30})

	c := w.chat.waitConn(10 * time.Second)
	c.send(seen)
	tm.waitFor("live before the gap", 10*time.Second)
	c.drop()
	c = w.chat.waitConn(10 * time.Second)
	tm.waitFor("after the gap 2", 10*time.Second)
	c.drop()
	w.chat.waitConn(10 * time.Second)
	tm.waitFor("#general · online", 10*time.Second)
	// Give the third backfill time to land before counting.
	time.Sleep(500 * time.Millisecond)

	screen := tm.screen()
	if n := strings.Count(screen, gapRow); n != 1 {
		t.Errorf("gap rows = %d, want 1:\n%s", n, screen)
	}
	if strings.Index(screen, "live before the gap") > strings.Index(screen, gapRow) ||
		strings.Index(screen, gapRow) > strings.Index(screen, "after the gap 1") {
		t.Errorf("gap row is not between the seen and the missed messages:\n%s", screen)
	}
	if n := strings.Count(screen, "after the gap 1"); n != 1 {
		t.Errorf("replayed message shown %d times, want 1", n)
	}
	tm.send(keyCtrlC)
	tm.waitExit(10 * time.Second)
}

// TestRenewalInPlace covers the §6 renewal row against a real mint over
// HTTP: each revalidate is answered with one reauthenticate carrying a
// fresh token, the socket stays up, and the status never leaves online.
// The last ack promotes the user, and the command list follows it with
// no reconnect (§3).
func TestRenewalInPlace(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	tm := w.start(t, opts{cols: 120, rows: 30})
	c := w.chat.waitConn(10 * time.Second)
	tm.waitFor("#general · online", 10*time.Second)

	tm.send("/k")
	time.Sleep(300 * time.Millisecond)
	if strings.Contains(tm.screen(), "/kick") {
		t.Errorf("a regular user is offered /kick:\n%s", tm.screen())
	}
	tm.send("\x7f\x7f") // backspace the draft away

	for i := range 3 {
		c.send(frame{"name": "revalidate", "serverTime": now()})
		m := c.expect("reauthenticate", 10*time.Second)
		if want := fmt.Sprintf("%s-jwt-%d", secretMarker, i+2); m["token"] != want {
			t.Errorf("renewal %d token = %v, want %s", i+1, m["token"], want)
		}
		c.send(frame{"name": "revalidated", "isAdmin": false,
			"isChatMod": i == 2, "isSiteMod": false, "serverTime": now()})
	}
	if n := w.site.mints.Load(); n != 4 {
		t.Errorf("mints = %d, want 4 (connect + three renewals)", n)
	}

	tm.send("/k")
	tm.waitFor("/kick (k)", 5*time.Second)
	if n := w.chat.attempts.Load(); n != 1 {
		t.Errorf("connections = %d, want 1: renewal must not reconnect", n)
	}
	if !strings.Contains(tm.screen(), "#general · online") {
		t.Errorf("status left online during renewal:\n%s", tm.screen())
	}
	tm.send(keyCtrlC)
	tm.waitExit(10 * time.Second)
}
