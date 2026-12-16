// Command demo runs ngchat against a made-up room on loopback, for
// recording the README's GIF and theme screenshots without a session on
// the real site or anyone's real messages on a public page (the one
// real name in the room is there on purpose; see people).
//
// It starts a fake site (the routes a chat run touches) and a fake
// chat server, then runs ngchat in the foreground with its environment
// pointed at them and its home in a throwaway directory, so nothing
// reaches the real keyring, config or update cache. The room has a
// backfill, a roster and an MOTD, and comes alive after joining:
// people type, talk and mention you on a fixed timeline, then chat
// idly until ngchat exits. What you send is echoed back as yours.
//
//	go run ./cmd/demo                    # builds ngchat from this checkout
//	go run ./cmd/demo -ngchat ./ngchat   # or runs a given binary
//	go run ./cmd/demo -- -no-splash      # flags after -- go to ngchat
//	go run ./cmd/demo -mod               # try /delete on local messages
//	go run ./cmd/demo -splash-gallery    # showcase all splash effects live
//	go run ./cmd/demo -splashes          # list every splash effect name
//
// NGCHAT_THEME, NGCHAT_SPLASH and NO_COLOR pass through, so one room serves every
// theme's screenshot. -vhs-theme NAME prints, instead of running, a VHS
// terminal theme in that ngchat theme's own background and text
// colors, which docs/media/record.sh records each screenshot in, since
// ngchat keeps the terminal's background rather than painting one.
// -themes prints every theme name, one per line, for the same script.
//
// With -debug passed through to ngchat the throwaway home is kept, and
// its path printed, since the debug log is written inside it.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
	"image/color"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/newgrounds-inc/ngchat-cli/internal/complete"
	"github.com/newgrounds-inc/ngchat-cli/internal/splash"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

// The demo's identity and channel. The names are made up, but for
// yurgenburgen, a real Newgrounds user and ngchat regular, there on
// purpose; any other name matching someone on the site is chance.
const (
	selfName  = "pixelpilot"
	selfID    = 1
	channelID = 1
	channel   = "general"
	// remember is the fake remember cookie. It is not a secret: the
	// fake site accepts nothing else, and nothing real accepts it.
	remember = "demo-remember"
	xsrf     = "demo-xsrf"
)

func main() {
	mod := flag.Bool("mod", false, "try message deletion as a moderator")
	bin := flag.String("ngchat", "",
		"ngchat binary to run (default: build ./cmd/ngchat from this checkout)")
	vhsTheme := flag.String("vhs-theme", "",
		"print a VHS terminal theme for this ngchat theme and exit")
	themes := flag.Bool("themes", false, "print every theme name and exit")
	splashes := flag.Bool("splashes", false, "print every splash effect name and exit")
	splashGallery := flag.Bool("splash-gallery", false,
		"run an interactive gallery showcasing every splash effect")
	flag.Parse()
	if *themes {
		for _, name := range theme.Names() {
			fmt.Println(name)
		}
		return
	}
	if *splashes {
		for _, name := range splash.Names() {
			fmt.Println(name)
		}
		return
	}
	if *splashGallery {
		if err := runSplashGallery(os.Getenv("NGCHAT_SPLASH"),
			os.Getenv("NGCHAT_THEME")); err != nil {
			fmt.Fprintln(os.Stderr, "demo:", err)
			os.Exit(2)
		}
		return
	}
	if *vhsTheme != "" {
		if err := printVHSTheme(*vhsTheme); err != nil {
			fmt.Fprintln(os.Stderr, "demo:", err)
			os.Exit(2)
		}
		return
	}
	if err := run(*bin, flag.Args(), *mod); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.ExitCode())
		}
		fmt.Fprintln(os.Stderr, "demo:", err)
		os.Exit(1)
	}
}

func run(bin string, args []string, mod bool) error {
	home, err := os.MkdirTemp("", "ngchat-demo-")
	if err != nil {
		return err
	}
	if slices.ContainsFunc(args, isDebugFlag) {
		defer fmt.Fprintln(os.Stderr, "demo: kept", home, "for the debug log")
	} else {
		defer os.RemoveAll(home)
	}
	if bin == "" {
		bin = filepath.Join(home, "ngchat")
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		build := exec.Command("go", "build", "-o", bin, "./cmd/ngchat")
		build.Stdout, build.Stderr = os.Stderr, os.Stderr
		if err := build.Run(); err != nil {
			return fmt.Errorf("building ngchat (run from the repo root, or pass -ngchat): %w", err)
		}
	} else if strings.ContainsAny(bin, `/\`) {
		// ngchat runs in the throwaway home, where a relative path
		// would no longer name the binary the caller meant.
		if bin, err = filepath.Abs(bin); err != nil {
			return err
		}
	}

	siteURL, err := serve(siteHandler())
	if err != nil {
		return err
	}
	chatURL, err := serve(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chatHandler(w, r, mod)
	}))
	if err != nil {
		return err
	}

	cmd := exec.Command(bin, args...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.Dir = home
	cmd.Env = append(scrubbed(os.Environ()),
		"HOME="+home,
		"USERPROFILE="+home,
		"APPDATA="+filepath.Join(home, "AppData", "Roaming"),
		"LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"),
		"XDG_CONFIG_HOME="+filepath.Join(home, ".config"),
		"XDG_CACHE_HOME="+filepath.Join(home, ".cache"),
		"XDG_STATE_HOME="+filepath.Join(home, ".state"),
		"NGCHAT_SITE_URL="+siteURL,
		"NGCHAT_WS_URL=ws"+strings.TrimPrefix(chatURL, "http"),
		"NGCHAT_NG_COOKIE=ng_remember="+remember,
		"NGCHAT_NO_UPDATE_CHECK=1",
	)
	// ctrl+c reaches the whole foreground group; ngchat decides what it
	// means, and the demo outlives it only to clean up.
	signal.Ignore(os.Interrupt)
	return cmd.Run()
}

// isDebugFlag matches ngchat's -debug in any spelling flag accepts.
func isDebugFlag(arg string) bool {
	name, value, _ := strings.Cut(strings.TrimLeft(arg, "-"), "=")
	return strings.HasPrefix(arg, "-") && name == "debug" &&
		value != "false" && value != "0"
}

// scrubbed drops the NGCHAT_ variables (but NGCHAT_THEME,
// NGCHAT_NO_SPLASH and NGCHAT_TIMES, which are how a recording picks a
// look) and the home-directory ones, so the run cannot reach the
// user's own setup.
func scrubbed(env []string) []string {
	var out []string
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "NGCHAT_THEME", k == "NGCHAT_SPLASH", k == "NGCHAT_NO_SPLASH",
			k == "NGCHAT_TIMES":
		case strings.HasPrefix(k, "NGCHAT_"), strings.HasPrefix(k, "XDG_"),
			k == "HOME", strings.EqualFold(k, "USERPROFILE"),
			strings.EqualFold(k, "APPDATA"), strings.EqualFold(k, "LOCALAPPDATA"):
			continue
		}
		out = append(out, kv)
	}
	return out
}

// serve listens on a loopback port, which ngchat accepts over plain
// http and ws, and serves h there until the process ends.
func serve(h http.Handler) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	go func() { _ = http.Serve(ln, h) }()
	return "http://" + ln.Addr().String(), nil
}

// siteHandler answers the guest auth/me that primes the CSRF cookie and
// the chat-token mint, the two site routes a run with a stored cookie
// touches.
func siteHandler() http.Handler {
	var mints atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/auth/me", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "XSRF-TOKEN", Value: xsrf, Path: "/"})
		jsend(w, http.StatusUnauthorized, "fail",
			map[string]any{"auth": []string{"Unauthenticated."}})
	})
	mux.HandleFunc("POST /api/v1/auth/service-token", func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie("ng_remember"); err != nil || c.Value != remember {
			jsend(w, http.StatusUnauthorized, "fail",
				map[string]any{"auth": []string{"Unauthenticated."}})
			return
		}
		jsend(w, http.StatusOK, "success",
			map[string]any{"token": fmt.Sprintf("demo-jwt-%d", mints.Add(1))})
	})
	return mux
}

func jsend(w http.ResponseWriter, code int, status string, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]any{"status": status, "data": data})
}

// frame is one JSON frame in either direction.
type frame = map[string]any

// person is someone in the made-up room.
type person struct {
	id        int
	name      string
	mod       bool
	away      string // away message; "" is present
	notInRoom bool   // joins live rather than being in the roster
}

var people = []person{
	{id: selfID, name: selfName},
	{id: 2, name: "moss_witch", mod: true},
	{id: 3, name: "yurgenburgen"},
	{id: 4, name: "tofu_knight"},
	{id: 5, name: "glimmerjack"},
	{id: 6, name: "nullsprite"},
	{id: 7, name: "fernbot"},
	{id: 8, name: "orbweaver", away: "inking, back later"},
	{id: 9, name: "sparkplug", notInRoom: true},
}

func who(name string) person {
	for _, p := range people {
		if p.name == name {
			return p
		}
	}
	panic("demo: no such person " + name)
}

const motd = `Welcome to the demo room. Be kind, credit your collabs, and ` +
	`post your jam progress in <b>#general</b>.`

// backfill is the history shown on joining, oldest first, as
// (speaker, kind, HTML) with kind "message", "meMessage" or "spoiler".
var backfill = []struct{ who, kind, html string }{
	{"moss_witch", "message", "morning all. jam theme drops at noon"},
	{"yurgenburgen", "message", "finally fixed the jump buffer in my platformer, it feels <b>so</b> much better"},
	{"tofu_knight", "message", "clip or it didn't happen"},
	{"yurgenburgen", "message", `here: <a href="https://example.com/jump.gif">jump.gif</a>`},
	{"glimmerjack", "meMessage", "glimmerjack slow claps"},
	{"fernbot", "message", "try <code>coyote_time = 0.1</code> too, it forgives late jumps"},
	{"nullsprite", "spoiler", "the twist is the narrator was the cursor the whole time"},
	{"tofu_knight", "message", "that's clean " + emoteSpan("ngbSmile") + emoteSpan("ngaSmile")},
	{"moss_witch", "message", "@pixelpilot you still doing the soundtrack for the jam?"},
}

// beat is one step of the live timeline: after the delay, someone
// types for a moment and then says html, or joins when html is "".
type beat struct {
	after time.Duration
	who   string
	html  string
}

var timeline = []beat{
	{3 * time.Second, "glimmerjack", "who else is in for the jam this weekend?"},
	{3 * time.Second, "sparkplug", ""},
	{2 * time.Second, "yurgenburgen", "me! @pixelpilot want to team up? I'll do code"},
	{4 * time.Second, "fernbot", "count me in for pixel art"},
}

// idle is said in turn, a few seconds apart, once the timeline is done.
var idle = []beat{
	{9 * time.Second, "tofu_knight", "does anyone have a good palette for night scenes?"},
	{8 * time.Second, "nullsprite", "try four blues and one warm accent"},
	{10 * time.Second, "sparkplug", `hi all <span class="ng-emoticon-ngaAgreed ng-emoticon" title="ngaAgreed"></span>`},
	{9 * time.Second, "moss_witch", "reminder: jam submissions close sunday at midnight"},
}

var msgID atomic.Int64

func now() int64 { return time.Now().UnixMilli() }

// message builds a chat-line frame from p.
func message(p person, kind, body string, at time.Time) frame {
	f := frame{"name": kind, "channelID": channelID,
		"id": 5000 + msgID.Add(1), "message": body,
		"messageRaw": html.UnescapeString(stripTags(body)),
		"mentions":   mentions(body), "userID": p.id, "username": p.name,
		"serverTime": at.UnixMilli()}
	if kind == "spoiler" {
		f["name"], f["isSpoiler"] = "message", true
	}
	if f["name"] == "message" {
		f["isAdmin"], f["isChatMod"] = false, p.mod
		f["userIcon"], f["userPageURL"] = "", ""
	}
	return f
}

var tags = regexp.MustCompile(`<[^>]*>`)

func stripTags(s string) string { return tags.ReplaceAllString(s, "") }

var mentionRE = regexp.MustCompile(`@([A-Za-z0-9_-]+)`)

// mentions lists the people a message names with @, as the server does.
func mentions(body string) []string {
	out := []string{}
	for _, m := range mentionRE.FindAllStringSubmatch(stripTags(body), -1) {
		for _, p := range people {
			if strings.EqualFold(p.name, m[1]) {
				out = append(out, p.name)
			}
		}
	}
	return out
}

func roster() []frame {
	var out []frame
	for _, p := range people {
		if p.notInRoom {
			continue
		}
		out = append(out, rosterEntry(p))
	}
	return out
}

func rosterEntry(p person) frame {
	return frame{"userID": p.id, "username": p.name, "isAdmin": false,
		"isChatMod": p.mod, "isAway": p.away != "", "awayMessage": p.away,
		"awayMessageRaw": p.away, "userIcon": "", "userPageURL": ""}
}

// conn is one ngchat connection to the fake chat server.
type conn struct {
	ws  *websocket.Conn
	ctx context.Context
}

func (c conn) send(f frame) {
	data, _ := json.Marshal(f)
	_ = c.ws.Write(c.ctx, websocket.MessageText, data)
}

//go:embed media/ngaSmile.gif
var demoAnimation []byte

var demoAnimationPath = fmt.Sprintf("/emotes/ngaSmile-%.10x.gif", sha256.Sum256(demoAnimation))

var assetPath = regexp.MustCompile(`^/emotes/((?:ng|tf)[a-zA-Z0-9_]+)-[a-f0-9]{20}\.(gif|webp)$`)

// chatHandler serves local artwork and the room's backfill and live chat.
func chatHandler(w http.ResponseWriter, r *http.Request, mod bool) {
	if strings.HasPrefix(r.URL.Path, "/emotes/") {
		if r.URL.Path == demoAnimationPath {
			http.ServeContent(w, r, "ngaSmile.gif", time.Time{}, bytes.NewReader(demoAnimation))
			return
		}
		if parts := assetPath.FindStringSubmatch(r.URL.Path); parts != nil {
			root := os.Getenv("NGCHAT_UPSTREAM")
			if root == "" {
				root = "../ngchat"
			}
			http.ServeFile(w, r, filepath.Join(root, "src", "client", "img", "dank_memes_animated", parts[1]+"."+parts[2]))
			return
		}
		http.NotFound(w, r)
		return
	}
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	ws.SetReadLimit(1 << 20)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer ws.CloseNow()
	c := conn{ws: ws, ctx: ctx}

	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			return
		}
		var m frame
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		switch m["name"] {
		case "ping":
			c.send(frame{"name": "pong", "data": m["data"], "serverTime": now()})
		case "authenticate", "reauthenticate":
			name := "authenticated"
			if m["name"] == "reauthenticate" {
				name = "revalidated"
			}
			c.send(frame{"name": name, "username": selfName, "userID": selfID,
				"motd": motd, "isAdmin": false, "isChatMod": mod,
				"isSiteMod": false, "serverTime": now()})
		case "getChannelID":
			c.send(frame{"name": "channelID", "channelID": channelID,
				"channelName": channel, "serverTime": now()})
		case "subscribe":
			c.send(frame{"name": "messageDeletionSync", "channelID": channelID,
				"epoch": "demo", "messageIDs": []int{}, "serverTime": now()})
			c.send(subscribed())
			go c.play()
		case "deleteMessage":
			name := "deleteMessageFailed"
			if mod {
				name = "messageDeleted"
			}
			c.send(frame{"name": name, "channelID": channelID,
				"messageID": m["messageID"], "serverTime": now()})
		case "message":
			text, _ := m["message"].(string)
			c.echo(text)
		}
	}
}

// subscribed is the join answer: the backfill newest first, as the
// server sends it, spread over the last half hour.
func subscribed() frame {
	rows := make([]frame, 0, len(backfill))
	start := time.Now().Add(-30 * time.Minute)
	for i, b := range backfill {
		at := start.Add(time.Duration(i) * 3 * time.Minute)
		rows = append([]frame{message(who(b.who), b.kind, b.html, at)}, rows...)
	}
	return frame{"name": "subscribed", "channelID": channelID,
		"channelName": channel, "messageBuffer": rows, "userList": roster(),
		"notifications": []frame{}, "isAway": false, "awayMessage": "",
		"awayMessageRaw": "", "serverTime": now()}
}

// play runs the timeline, then the idle lines in a loop, until the
// connection ends.
func (c conn) play() {
	for _, b := range timeline {
		if !c.beat(b) {
			return
		}
	}
	for {
		for _, b := range idle {
			if !c.beat(b) {
				return
			}
		}
	}
}

// beat waits out b's delay, the last 1.5 s of it with b's speaker
// typing, then sends the line or the join. It reports false once the
// connection is gone.
func (c conn) beat(b beat) bool {
	p := who(b.who)
	typing := 1500 * time.Millisecond
	if b.html == "" || b.after < typing {
		typing = 0
	}
	if !c.sleep(b.after - typing) {
		return false
	}
	if b.html == "" {
		c.send(frame{"name": "userJoined", "channelID": channelID,
			"userID": p.id, "username": p.name, "isAdmin": false,
			"isChatMod": p.mod, "isAway": false, "awayMessage": "",
			"awayMessageRaw": "", "userIcon": "", "userPageURL": "",
			"serverTime": now()})
		return true
	}
	c.send(frame{"name": "typing", "channelID": channelID, "userID": p.id,
		"username": p.name, "serverTime": now()})
	if !c.sleep(typing) {
		return false
	}
	c.send(message(p, "message", b.html, time.Now()))
	return true
}

func (c conn) sleep(d time.Duration) bool {
	select {
	case <-time.After(d):
		return true
	case <-c.ctx.Done():
		return false
	}
}

// echo answers a send the way the server would for the commands a
// recording uses: /me as an action, any other command with a notice,
// and plain text as the user's own message.
func (c conn) echo(text string) {
	self := who(selfName)
	switch {
	case strings.HasPrefix(text, "/me "):
		c.send(message(self, "meMessage",
			selfName+" "+formatDemoText(strings.TrimPrefix(text, "/me ")),
			time.Now()))
	case strings.HasPrefix(text, "/"):
		cmd, _, _ := strings.Cut(text, " ")
		c.send(frame{"name": "serverMessage", "channelID": channelID,
			"message":    html.EscapeString(cmd) + " does nothing in the demo room",
			"messageRaw": cmd + " does nothing in the demo room",
			"mentions":   []string{}, "userID": 0, "username": "",
			"serverTime": now()})
	default:
		c.send(message(self, "message", formatDemoText(text),
			time.Now()))
	}
}

var shortname = regexp.MustCompile(`:([a-z0-9_+-]+):`)

var emoteWord = regexp.MustCompile(`(^|\s)((?:ng[abcdnprs]|tf)[0-9A-Za-z]+)`)

func emoteSpan(code string) string {
	return `<span class="ng-emoticon-` + code + ` ng-emoticon" title="` + code + `"></span>`
}

func formatDemoText(raw string) string {
	escaped := emojify(html.EscapeString(raw))
	return emoteWord.ReplaceAllStringFunc(escaped, func(word string) string {
		code := strings.TrimSpace(word)
		for _, c := range (complete.Emotes{}).Candidates(code) {
			if c.Label == code {
				return strings.TrimSuffix(word, code) + emoteSpan(code)
			}
		}
		return word
	})
}

// emojify swaps :shortname: for its glyph, as the server's joypixels
// pass does, so an emoji completed in the demo lands as the emoji.
// Unknown names stay as typed, as they do on the site.
func emojify(s string) string {
	return shortname.ReplaceAllStringFunc(s, func(m string) string {
		name := strings.Trim(m, ":")
		for _, c := range (complete.Emoji{}).Candidates(name) {
			if c.Insert == m+" " {
				return strings.TrimSpace(strings.TrimSuffix(c.Label, m))
			}
		}
		return m
	})
}

// printVHSTheme writes the VHS theme for an ngchat theme as one line of
// JSON: its Base100 behind its BaseContent. The ANSI sixteen are
// xterm's, dark or light to match; ngchat draws in truecolor, so they
// only show in what the shell prints around it.
func printVHSTheme(name string) error {
	t, ok := theme.Lookup(name)
	if !ok {
		return fmt.Errorf("unknown theme %q (themes: %s)", name,
			strings.Join(theme.Names(), ", "))
	}
	ansi := []string{"#000000", "#cd0000", "#00cd00", "#cdcd00",
		"#0000ee", "#cd00cd", "#00cdcd", "#e5e5e5", "#7f7f7f", "#ff0000",
		"#00ff00", "#ffff00", "#5c5cff", "#ff00ff", "#00ffff", "#ffffff"}
	keys := []string{"black", "red", "green", "yellow", "blue", "magenta",
		"cyan", "white"}
	out := map[string]string{"name": "ngchat-" + t.Name,
		"background": hexOf(t.Base100), "foreground": hexOf(t.BaseContent),
		"cursor": hexOf(t.BaseContent), "selection": hexOf(t.Base300)}
	for i, k := range keys {
		out[k] = ansi[i]
		out["bright"+strings.ToUpper(k[:1])+k[1:]] = ansi[i+8]
	}
	return json.NewEncoder(os.Stdout).Encode(out)
}

func hexOf(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}
