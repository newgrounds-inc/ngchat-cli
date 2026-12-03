//go:build e2e

package e2e

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// Secrets the fakes hand out. Every one starts with secretMarker so a
// single search of the debug log proves none of them leaked.
const (
	secretMarker   = "E2ESECRET"
	rememberSecret = secretMarker + "-remember"
	xsrfSecret     = secretMarker + "-xsrf"
	sessionSecret  = secretMarker + "-session"
	passwordSecret = secretMarker + "-password"
)

// wrongPassword is the fake site's answer to any other credentials.
const wrongPassword = "These credentials do not match our records."

// The identity and channel every fake session runs as.
const (
	selfName  = "e2e_self"
	selfID    = 7
	channelID = 3
)

// fakeSite answers the routes a chat run touches: the guest GET of
// auth/me that primes the CSRF cookie, the password login a first run
// goes through, and the service-token mint. It checks the CSRF echo
// and the remember cookie the way the site does, so a client that
// stopped sending either fails here rather than only in production.
type fakeSite struct {
	url       string
	mints     atomic.Int32
	signedOut atomic.Bool
}

func newFakeSite(t *testing.T) *fakeSite {
	t.Helper()
	fs := &fakeSite{}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: xsrfSecret, Path: "/"})
		http.SetCookie(w, &http.Cookie{Name: "newgrounds_session",
			Value: sessionSecret, Path: "/", HttpOnly: true})
		jsend(w, http.StatusUnauthorized, "fail",
			map[string]any{"auth": []string{"Unauthenticated."}})
	})
	mux.HandleFunc("POST /api/v1/auth/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-XSRF-TOKEN") != xsrfSecret {
			jsend(w, 419, "fail", map[string]any{"http": []string{"CSRF token mismatch."}})
			return
		}
		var body struct{ Identity, Password string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Identity != selfName || body.Password != passwordSecret {
			jsend(w, http.StatusUnprocessableEntity, "fail",
				map[string]any{"identity": []string{wrongPassword}})
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "ng_remember", Value: rememberSecret,
			Path: "/", HttpOnly: true})
		jsend(w, http.StatusOK, "success",
			map[string]any{"user": map[string]any{"id": selfID, "username": selfName}})
	})
	mux.HandleFunc("POST /api/v1/auth/service-token", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-XSRF-TOKEN") != xsrfSecret {
			jsend(w, 419, "fail", map[string]any{"http": []string{"CSRF token mismatch."}})
			return
		}
		c, err := r.Cookie("ng_remember")
		if err != nil || c.Value != rememberSecret || fs.signedOut.Load() {
			jsend(w, http.StatusUnauthorized, "fail",
				map[string]any{"auth": []string{"Unauthenticated."}})
			return
		}
		n := fs.mints.Add(1)
		jsend(w, http.StatusOK, "success",
			map[string]any{"token": fmt.Sprintf("%s-jwt-%d", secretMarker, n)})
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	fs.url = srv.URL
	return fs
}

func jsend(w http.ResponseWriter, code int, status string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "data": data})
}

// frame is one JSON frame in either direction.
type frame = map[string]any

// chatServer walks each connection through authenticate → channelID →
// subscribed and then hands it to the test on conns. Pings are answered
// and never surfaced, so a test only ever sees the frames it cares about.
type chatServer struct {
	t     *testing.T
	url   string
	conns chan *chatConn

	attempts atomic.Int32
	// pings counts heartbeats answered across every connection, so a
	// test can prove one crossed the socket before checking the log.
	pings atomic.Int32
	// down refuses every upgrade with a 503, standing in for a chat
	// server that is gone; the client's backoff is what a test watches.
	down atomic.Bool

	mu sync.Mutex
	// deny, when set, answers authenticate with this unauthorized
	// message and a reasonless close: an entry-gate refusal.
	deny string
	// buffer supplies the subscribed messageBuffer per attempt,
	// newest first as the server sends it.
	buffer func(attempt int) []frame
	users  []frame
	motd   string

	wg sync.WaitGroup
}

func newChatServer(t *testing.T) *chatServer {
	t.Helper()
	cs := &chatServer{t: t, conns: make(chan *chatConn, 8),
		users: []frame{user(selfID, selfName), user(8, "alice")}}
	srv := httptest.NewServer(http.HandlerFunc(cs.handle))
	// Close does not wait for hijacked connections, so wait for the
	// handlers too; they may still report through t.
	t.Cleanup(func() {
		srv.Close()
		cs.wg.Wait()
	})
	cs.url = "ws" + strings.TrimPrefix(srv.URL, "http")
	return cs
}

func user(id int, name string) frame {
	return frame{"userID": id, "username": name}
}

// chatConn is one subscribed connection, driven by the test.
type chatConn struct {
	t       *testing.T
	attempt int
	ws      *websocket.Conn
	frames  chan frame
	ctx     context.Context
	cancel  context.CancelFunc
	pings   *atomic.Int32
}

func (cs *chatServer) handle(w http.ResponseWriter, r *http.Request) {
	cs.wg.Add(1)
	defer cs.wg.Done()
	if cs.down.Load() {
		http.Error(w, "chat is down", http.StatusServiceUnavailable)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c := &chatConn{t: cs.t, attempt: int(cs.attempts.Add(1)), ws: ws,
		frames: make(chan frame, 64), ctx: ctx, cancel: cancel, pings: &cs.pings}
	go c.read()

	if m := c.next(10 * time.Second); m["name"] != "authenticate" {
		cs.t.Errorf("first frame = %v, want authenticate", m)
		ws.Close(websocket.StatusProtocolError, "bad handshake")
		return
	}
	cs.mu.Lock()
	deny, buffer, users, motd := cs.deny, cs.buffer, cs.users, cs.motd
	cs.mu.Unlock()
	if deny != "" {
		c.send(frame{"name": "unauthorized", "message": deny, "serverTime": now()})
		ws.Close(websocket.StatusNormalClosure, "")
		return
	}
	c.send(frame{"name": "authenticated", "username": selfName, "userID": selfID,
		"motd": motd, "isAdmin": false, "isChatMod": false, "isSiteMod": false,
		"serverTime": now()})
	if m := c.next(10 * time.Second); m["name"] != "getChannelID" {
		cs.t.Errorf("frame = %v, want getChannelID", m)
		return
	}
	c.send(frame{"name": "channelID", "channelID": channelID,
		"channelName": "general", "serverTime": now()})
	if m := c.next(10 * time.Second); m["name"] != "subscribe" {
		cs.t.Errorf("frame = %v, want subscribe", m)
		return
	}
	rows := []frame{}
	if buffer != nil {
		rows = buffer(c.attempt)
	}
	c.send(frame{"name": "subscribed", "channelID": channelID,
		"channelName": "general", "messageBuffer": rows, "userList": users,
		"notifications": []frame{}, "serverTime": now()})

	select {
	case cs.conns <- c:
	case <-ctx.Done():
		return
	}
	<-ctx.Done()
	ws.CloseNow()
}

// read pumps client frames into c.frames, answering pings on the way.
// A dedicated reader lets next time out without touching the socket,
// since cancelling a coder/websocket Read closes the connection.
func (c *chatConn) read() {
	defer close(c.frames)
	for {
		_, data, err := c.ws.Read(c.ctx)
		if err != nil {
			c.cancel()
			return
		}
		var m frame
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		if m["name"] == "ping" {
			c.pings.Add(1)
			c.send(frame{"name": "pong", "data": m["data"], "serverTime": now()})
			continue
		}
		select {
		case c.frames <- m:
		case <-c.ctx.Done():
			return
		}
	}
}

// next returns the next non-ping frame from the client, or nil after d
// or once the socket is gone.
func (c *chatConn) next(d time.Duration) frame {
	select {
	case m := <-c.frames:
		return m
	case <-time.After(d):
		return nil
	}
}

// expect reads frames until one named name arrives, failing after d.
func (c *chatConn) expect(name string, d time.Duration) frame {
	c.t.Helper()
	deadline := time.Now().Add(d)
	for time.Now().Before(deadline) {
		m := c.next(time.Until(deadline))
		if m == nil {
			break
		}
		if m["name"] == name {
			return m
		}
	}
	c.t.Fatalf("no %q frame from the client within %s", name, d)
	return nil
}

func (c *chatConn) send(m frame) {
	data, _ := json.Marshal(m)
	_ = c.ws.Write(c.ctx, websocket.MessageText, data)
}

// closeWith ends the connection cleanly with a close reason, the way
// the server ends a session it means to end.
func (c *chatConn) closeWith(reason string) {
	_ = c.ws.Close(websocket.StatusNormalClosure, reason)
	c.cancel()
}

// drop cuts the connection with no close handshake, as a network
// failure does.
func (c *chatConn) drop() {
	_ = c.ws.CloseNow()
	c.cancel()
}

// configure changes the server's handshake settings under its lock;
// they apply from the next connection on.
func (cs *chatServer) configure(fn func(*chatServer)) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	fn(cs)
}

// waitConn returns the next subscribed connection.
func (cs *chatServer) waitConn(d time.Duration) *chatConn {
	cs.t.Helper()
	select {
	case c := <-cs.conns:
		return c
	case <-time.After(d):
		cs.t.Fatalf("no subscribed connection within %s", d)
		return nil
	}
}

var msgSeq atomic.Int64

// chatMessage is a message frame from alice with a fresh ID.
func chatMessage(text string) frame {
	id := 1000 + msgSeq.Add(1)
	return frame{"name": "message", "channelID": channelID, "id": id,
		"message": text, "messageRaw": text, "mentions": []string{},
		"userID": 8, "username": "alice", "serverTime": now()}
}

func now() int64 { return time.Now().UnixMilli() }
