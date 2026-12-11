// Command ngchat is a minimalist terminal client for Newgrounds Chat.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	rtdebug "runtime/debug"
	"strings"
	"syscall"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
	"golang.org/x/term"

	"github.com/newgrounds-inc/ngchat-cli/internal/auth"
	"github.com/newgrounds-inc/ngchat-cli/internal/client"
	"github.com/newgrounds-inc/ngchat-cli/internal/emote"
	"github.com/newgrounds-inc/ngchat-cli/internal/render"
	"github.com/newgrounds-inc/ngchat-cli/internal/run"
	"github.com/newgrounds-inc/ngchat-cli/internal/splash"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
	"github.com/newgrounds-inc/ngchat-cli/internal/ui"
	"github.com/newgrounds-inc/ngchat-cli/internal/update"
)

// version is stamped by GoReleaser. A `go install` build carries no
// stamp, so main resolves it through buildVersion before first use.
var version = "dev"

// buildVersion is the version this binary reports. The GoReleaser
// stamp wins; without one, `go install module@tag` still records the
// tag as the main module's version in the build info, so an installed
// binary can name its release. A plain `go build` in a checkout records
// "(devel)" or a pseudo-version, and anything but a clean tag keeps
// "dev" so a local build never claims a release it is not.
func buildVersion(stamped string, info *rtdebug.BuildInfo) string {
	if stamped != "dev" || info == nil {
		return stamped
	}
	v := info.Main.Version
	if !semver.IsValid(v) || semver.Build(v) != "" ||
		module.IsPseudoVersion(v) {
		return stamped
	}
	return v
}

const signedOutHint = "signed out (password changed, or logged out); " +
	"run `ngchat login`"

func main() {
	quiet := flag.Bool("quiet", false,
		"no terminal bell or desktop notification on mentions and DMs")
	debug := flag.Bool("debug", false,
		"write redacted frames and state changes to the debug log")
	noSplash := flag.Bool("no-splash", false,
		"skip the opening animation (NGCHAT_NO_SPLASH=1 does the same)")
	splashFlag := flag.String("splash", "",
		"opening animation: random, none, or a name (overrides NGCHAT_SPLASH)")
	showVersion := flag.Bool("version", false, "print version and exit")
	emoteImages := flag.String("emote-images", "auto", "inline emote artwork: auto or off")
	emoteScale := flag.Float64("emote-scale", 0, "display pixels per emote pixel (0 estimates from cell height)")
	flag.Usage = usage
	flag.Parse()
	info, _ := rtdebug.ReadBuildInfo()
	version = buildVersion(version, info)

	if *showVersion {
		fmt.Println("ngchat", version)
		return
	}

	env := run.FromEnv()
	store := auth.Store{}

	ctx, cancel := signal.NotifyContext(context.Background(),
		os.Interrupt, syscall.SIGTERM)
	defer cancel()

	site, err := run.NewSite(env)
	if err != nil {
		fatal(err)
	}

	switch flag.Arg(0) {
	case "login":
		if _, err := store.Migrate(); err != nil {
			fatal(err)
		}
		if _, err := login(ctx, store, site, newTermPrompter(ctx), os.Stdout); err != nil {
			exitLogin(ctx, err)
		}
		return
	case "logout":
		os.Exit(logout(ctx, store, site, os.Stdout, os.Stderr))
	case "":
	default:
		usage()
		os.Exit(2)
	}

	// Chat-only settings are resolved after the subcommand switch so a
	// stale NGCHAT_THEME never blocks login or logout, and before the
	// TUI so a typo is answered on the plain terminal rather than after
	// a login form. The chat URL is checked inside Prepare, so a stale
	// NGCHAT_WS_URL is kept off login and logout the same way.
	look, lightLook, err := pickTheme(os.Getenv("NGCHAT_THEME"))
	if *emoteImages != "auto" && *emoteImages != "off" {
		fatal(fmt.Errorf("unknown -emote-images value %q (use auto or off)", *emoteImages))
	}
	if *emoteScale != 0 && !(*emoteScale >= 0.25 && *emoteScale <= 8) {
		fatal(fmt.Errorf("-emote-scale must be 0 (auto) or between 0.25 and 8"))
	}
	if err != nil {
		fatal(err)
	}
	splashSpec := *splashFlag
	if splashSpec == "" {
		splashSpec = os.Getenv("NGCHAT_SPLASH")
	}
	opening, err := pickSplash(splashSpec, *noSplash || os.Getenv("NGCHAT_NO_SPLASH") != "")
	if err != nil {
		fatal(err)
	}
	// Prepare runs inside the TUI, so the splash plays first and a
	// first run's login is a form under the wordmark rather than bare
	// prompts before it. Everything it would print goes to that form.
	door := ui.NewDoor()
	tuiStore := auth.Store{Notices: door}
	logPath, err := runChat(ctx, chatOptions{
		env: env, site: site, door: door,
		emoteImages: *emoteImages == "auto",
		emoteScale:  *emoteScale,
		prepare: run.Options{
			Env: env, Store: tuiStore, Site: site, Notices: door, Debug: *debug,
			// The login leaves the jar authenticated, so the first mint
			// needs no further setup.
			Login: func(ctx context.Context) error {
				_, err := login(ctx, tuiStore, site, door, door)
				return err
			},
		},
		quiet: *quiet, debug: *debug, theme: look, lightTheme: lightLook, splash: opening,
		checkUpdate: os.Getenv("NGCHAT_NO_UPDATE_CHECK") == "",
		showTimes:   os.Getenv("NGCHAT_TIMES") != "",
	})
	abandoned := errors.Is(err, errAbandoned)
	switch {
	case err == nil:
		fmt.Println(exitLine(run.Channel, *debug))
	case !abandoned:
		report(err)
	}
	// After the error, so the path is the last line on the terminal on
	// every exit, where a user filing a report will look for it.
	if logPath != "" {
		fmt.Fprintln(os.Stderr, "ngchat: debug log written to", logPath)
	}
	switch {
	case abandoned:
		os.Exit(130)
	case err != nil:
		os.Exit(1)
	}
}

// credentialStore and revoker are what logout needs from auth.Store and
// *auth.Site, narrowed so the outcome matrix can be tested with fakes.
type credentialStore interface {
	Load(key string) (string, error)
	Delete(key string) error
	Migrate() (bool, error)
}

type revoker interface {
	CredentialKey() string
	SetRemember(value string)
	Logout(ctx context.Context) error
}

// logout revokes this device's remember token on the site, then clears
// every local copy, and returns the exit code. Local cleanup always
// runs, whatever the earlier steps did. The exit is zero only when the
// site revoked the cookie (or there was provably none to revoke) and
// both local backends are confirmed clear; the one downgrade is a
// keyring that could not be checked (ErrKeyringUnavailable) after the
// site has revoked the cookie, since whatever it may hold is dead then.
// Without that proof, an unreadable keyring may hold a live credential
// and the command says so and fails.
func logout(ctx context.Context, store credentialStore, site revoker,
	out, errOut io.Writer) int {
	key := site.CredentialKey()
	remember, loadErr := store.Load(key)
	stored := loadErr == nil
	revoked := false
	var revokeErr error
	if stored {
		site.SetRemember(remember)
		revokeErr = site.Logout(ctx)
		revoked = revokeErr == nil
	}

	clearErr := store.Delete(key)
	if _, err := store.Migrate(); err != nil {
		clearErr = errors.Join(clearErr, err)
	}

	code := 0
	if loadErr != nil && !errors.Is(loadErr, auth.ErrNotFound) {
		code = 1
		fmt.Fprintln(errOut, "ngchat: could not read the stored credential, "+
			"so nothing was revoked on the site:", loadErr)
	}
	if revokeErr != nil {
		code = 1
		fmt.Fprintln(errOut, "ngchat: the site did not revoke the cookie:",
			revokeErr)
		fmt.Fprintln(errOut, "ngchat: it stays valid there until you log "+
			"out again online or change your password")
	}
	switch {
	case clearErr == nil:
	case errors.Is(clearErr, auth.ErrKeyringUnavailable) && revoked:
		fmt.Fprintln(errOut, "ngchat:", clearErr)
	case errors.Is(clearErr, auth.ErrKeyringUnavailable):
		code = 1
		fmt.Fprintln(errOut, "ngchat:", clearErr)
		fmt.Fprintln(errOut, "ngchat: a credential it may hold was not "+
			"revoked; unlock it and run `ngchat logout` again")
	default:
		code = 1
		fmt.Fprintln(errOut, "ngchat: local credentials not fully cleared:",
			clearErr)
	}
	switch {
	case code != 0:
	case !stored:
		fmt.Fprintln(out, "no stored credentials")
	default:
		fmt.Fprintln(out, "logged out")
	}
	return code
}

// chatOptions carries what runChat needs from the flags and environment.
type chatOptions struct {
	emoteImages bool
	emoteScale  float64
	env         run.Env
	site        *auth.Site
	// prepare is the run.Prepare step, run on the TUI's Start; door is
	// the login form its Login and Notices write to.
	prepare run.Options
	door    *ui.Door
	quiet   bool
	debug   bool
	theme   theme.Theme
	// lightTheme replaces theme on a terminal that reports a light
	// background; zero when the user named a theme.
	lightTheme theme.Theme
	splash     splash.Effect // nil plays no opening animation
	// checkUpdate asks GitHub, at most daily, whether a newer release
	// is out (ADR 0011).
	checkUpdate bool
	showTimes   bool // NGCHAT_TIMES: timestamps on from launch
}

// pickTheme resolves NGCHAT_THEME. Empty is the default, with the light
// default as light to switch to once the terminal reports a light
// background; anything else must be a built-in name, listed in the
// error so the fix is on screen, and comes with no light to switch to,
// since a named theme is the user's choice whatever the background.
func pickTheme(name string) (look, light theme.Theme, err error) {
	if name == "" {
		return theme.Default(), theme.DefaultLight(), nil
	}
	t, ok := theme.Lookup(name)
	if !ok {
		return theme.Theme{}, theme.Theme{}, fmt.Errorf(
			"NGCHAT_THEME: unknown theme %q (themes: %s)",
			name, strings.Join(theme.Names(), ", "))
	}
	return t, theme.Theme{}, nil
}

// pickSplash resolves -splash / NGCHAT_SPLASH. Empty or "random" picks
// a random built-in effect; "none" or "off" (or disable=true) skips it.
func pickSplash(spec string, disable bool) (splash.Effect, error) {
	if disable {
		return nil, nil
	}
	switch s := strings.ToLower(strings.TrimSpace(spec)); s {
	case "", "random":
		return splash.Random(), nil
	case "none", "off":
		return nil, nil
	default:
		e, ok := splash.Lookup(s)
		if !ok {
			return nil, fmt.Errorf(
				"unknown splash %q (splashes: random, none, %s)",
				spec, strings.Join(splash.Names(), ", "))
		}
		return e, nil
	}
}

// runChat runs the client and the TUI until one of them ends. It returns
// the error for main to report rather than exiting itself, so the debug
// log is closed on every exit, including the signed-out one a user is
// most likely to report. logPath is the debug log it wrote, empty when
// none was opened; main prints it once the alt screen is gone and any
// error is on the terminal.
func runChat(ctx context.Context, opts chatOptions) (logPath string, err error) {
	var logger *slog.Logger
	if opts.debug {
		path, err := debugLogPath()
		if err != nil {
			return "", err
		}
		f, err := openDebugLog(path)
		if err != nil {
			return "", err
		}
		defer f.Close()
		logPath = path
		logger = slog.New(slog.NewTextHandler(f,
			&slog.HandlerOptions{Level: slog.LevelDebug}))
		logger.Info("ngchat start", "version", version, "ws", opts.env.WSURL)
	}

	// Closed once the program is gone, so a login still waiting on the
	// form returns instead of holding a goroutine past the screen.
	defer opts.door.Close()
	start := func() (*client.Client, error) {
		if _, err := run.Prepare(ctx, opts.prepare); err != nil {
			return nil, err
		}
		chat := client.New(run.ClientConfig(opts.env, opts.site, logger))
		go chat.Run(ctx)
		return chat, nil
	}

	// The program renders to stdout with the process environment, so
	// detecting from the same pair gets the profile it will downsample
	// to; ANSI-16 needs its own palette (theme.ForProfile).
	profile := colorprofile.Detect(os.Stdout, os.Environ())
	uiOpts := ui.Options{Channel: run.Channel, Quiet: opts.quiet,
		Theme: opts.theme.ForProfile(profile), Splash: opts.splash,
		Start: start, Door: opts.door, ShowTimes: opts.showTimes}
	if opts.emoteImages && os.Getenv("NO_COLOR") == "" &&
		profile == colorprofile.TrueColor && term.IsTerminal(int(os.Stdout.Fd())) {
		uiOpts.Images = emote.New()
		if uiOpts.Images != nil {
			uiOpts.Images.DisplayScale = opts.emoteScale
			uiOpts.Images.SetSource(ctx, opts.env.WSURL)
			defer uiOpts.Images.Close(os.Stdout)
		}
	}
	if opts.lightTheme.Name != "" {
		uiOpts.LightTheme = opts.lightTheme.ForProfile(profile)
	}
	if opts.checkUpdate && update.Eligible(version) {
		checker := update.New(version)
		uiOpts.UpdateNotice = func() string {
			return updateNotice(checker.Newer(ctx, version))
		}
	}
	prog := tea.NewProgram(ui.New(nil, uiOpts),
		tea.WithContext(ctx))
	final, err := prog.Run()
	if err != nil && ctx.Err() == nil {
		return logPath, err
	}
	if m, ok := final.(ui.Model); ok {
		for _, line := range m.Unshown() {
			fmt.Fprintln(os.Stderr, line)
		}
		if err := m.StartErr(); err != nil {
			return logPath, err
		}
		if m.Abandoned() {
			return logPath, errAbandoned
		}
		if m.SignedOut() {
			return logPath, errors.New(signedOutHint)
		}
		if notice := m.Denied(); notice != "" {
			return logPath, errors.New(notice)
		}
	}
	return logPath, nil
}

// errAbandoned is runChat's answer when the user quit before the run
// started, at the login form or while it was connecting. main exits
// 130 without a message, as an interrupted `ngchat login` does.
var errAbandoned = errors.New("quit before the run started")

// releasesURL is where a newer release's archives and notes are.
const releasesURL = "https://github.com/newgrounds-inc/ngchat-cli/releases"

// updateNotice phrases a newer release for the transcript, or "" when
// there is none. It fits one row at 80 columns: the visible text is the
// releases page without its scheme, so a terminal without OSC 8 still
// shows somewhere to go, and the link itself opens the release's notes.
func updateNotice(latest string) string {
	if latest == "" {
		return ""
	}
	page := strings.TrimPrefix(releasesURL, "https://")
	return fmt.Sprintf("ngchat %s is out · %s", latest,
		render.Hyperlink(releasesURL+"/tag/"+latest, page))
}

// exitLine is printed once the alt screen is gone after a run the user
// ended, so the terminal says what happened and where to go next. The
// -debug hint is left off a run that has one: its path follows.
func exitLine(channel string, debug bool) string {
	line := "left #" + channel + " · ngchat login/logout"
	if !debug {
		line += " · -debug for a log"
	}
	return line
}

// debugLogPath is the fixed location of the -debug log: the platform's
// per-user state directory, so it is never in the working directory a
// user might commit or share by accident. The path is fixed rather than
// per-run so a bug report can name it without a directory listing.
func debugLogPath() (string, error) {
	var base string
	switch {
	case os.Getenv("XDG_STATE_HOME") != "":
		base = os.Getenv("XDG_STATE_HOME")
	case runtime.GOOS == "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, "Library", "Logs")
	case runtime.GOOS == "windows":
		dir, err := os.UserConfigDir()
		if err != nil {
			return "", err
		}
		base = dir
	default:
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "ngchat", "debug.log"), nil
}

// openDebugLog replaces the log at path with a fresh one, creating its
// directory. Mode 0600: frames are redacted but chat text is still the
// user's private conversation. The old file is removed rather than
// truncated because OpenFile applies the mode only to a file it
// creates, so a copy left with a wider mode would keep it; anything at
// the path that is not a regular file (a symlink, a FIFO) is refused
// rather than written through. Windows has no mode bits; the per-user
// state directory's ACL is the boundary there.
func openDebugLog(path string) (*os.File, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("debug log: %w", err)
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("debug log: %s is not a regular file", path)
		}
		if err := os.Remove(path); err != nil {
			return nil, fmt.Errorf("debug log: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("debug log: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, fmt.Errorf("debug log: %w", err)
	}
	return f, nil
}

// exitLogin ends a failed login. An interrupt at a prompt is the user
// leaving, not a failure to report.
func exitLogin(ctx context.Context, err error) {
	if ctx.Err() != nil {
		os.Exit(130)
	}
	fatal(err)
}

// login runs the interactive flow through p, persists the remember
// cookie, and tells out who is logged in. `ngchat login` passes the
// terminal; the TUI passes its login form for both.
func login(ctx context.Context, store auth.Store, site *auth.Site,
	p auth.Prompter, out io.Writer) (auth.Session, error) {
	sess, err := auth.Login(ctx, site, p, out)
	if err != nil {
		return auth.Session{}, err
	}
	if err := store.Save(site.CredentialKey(), sess.Remember); err != nil {
		return auth.Session{}, fmt.Errorf("storing credential: %w", err)
	}
	fmt.Fprintf(out, "logged in as %s\n", render.Line(sess.User.Username))
	return sess, nil
}

// newTermPrompter reads login input from stdin, for `ngchat login`.
func newTermPrompter(ctx context.Context) termPrompter {
	return termPrompter{ctx: ctx, in: bufio.NewReader(os.Stdin),
		fd: int(os.Stdin.Fd())}
}

// termPrompter reads login input from the terminal, hiding secrets when
// stdin is a TTY and reading plain lines otherwise (piped input). Reads
// run on a goroutine so Ctrl-C (which cancels ctx) ends the prompt
// instead of restarting the blocked read; the abandoned reader is
// harmless because the flow aborts and the process exits.
type termPrompter struct {
	ctx context.Context
	in  *bufio.Reader
	fd  int
}

type readResult struct {
	text string
	err  error
}

func (p termPrompter) Line(prompt string) (string, error) {
	fmt.Print(prompt)
	ch := make(chan readResult, 1)
	go func() {
		line, err := p.in.ReadString('\n')
		if err != nil && line == "" {
			ch <- readResult{err: err}
			return
		}
		ch <- readResult{text: strings.TrimSpace(line)}
	}()
	return p.wait(ch, nil)
}

func (p termPrompter) Secret(prompt string) (string, error) {
	if !term.IsTerminal(p.fd) {
		return p.Line(prompt)
	}
	fmt.Print(prompt)
	// ReadPassword restores the terminal itself on a normal return; on
	// cancellation nothing else would, so keep the state to restore.
	state, err := term.GetState(p.fd)
	if err != nil {
		return "", err
	}
	ch := make(chan readResult, 1)
	go func() {
		raw, err := term.ReadPassword(p.fd)
		ch <- readResult{text: string(raw), err: err}
	}()
	text, err := p.wait(ch, func() { _ = term.Restore(p.fd, state) })
	fmt.Println()
	return text, err
}

// wait returns the read result or, if ctx ends first, ctx's error after
// running cleanup.
func (p termPrompter) wait(ch <-chan readResult, cleanup func()) (string, error) {
	select {
	case r := <-ch:
		return r.text, r.err
	case <-p.ctx.Done():
		if cleanup != nil {
			cleanup()
		}
		return "", p.ctx.Err()
	}
}

func usage() {
	fmt.Fprintf(os.Stderr, `ngchat — Newgrounds Chat in your terminal

usage:
  ngchat [flags]              join #general (asks for a login the first time)
  ngchat login                log in and store the remember cookie
  ngchat logout               log this device out on the site and clear the cookie

flags:
`)
	flag.PrintDefaults()
	fmt.Fprintf(os.Stderr, "\nkeys in chat (f1 or /keys shows them there too):\n%s\n",
		ui.KeyCard("  "))
	fmt.Fprintf(os.Stderr, `
environment:
  NGCHAT_WS_URL           chat WebSocket URL (default %s)
  NGCHAT_SITE_URL         site base URL (default %s)
  NGCHAT_ROUTING_COOKIE   extra cookie for the dev/staging proxy
  NGCHAT_NG_COOKIE        NG cookie header (bypasses the stored login)
  NGCHAT_THEME            color theme (default %s, or %s on a light
                          terminal); dark: %s;
                          light: %s
  NGCHAT_SPLASH           opening animation (default random; none, or one of:
                          %s)
  NGCHAT_NO_SPLASH        set to skip the opening animation
  NGCHAT_TIMES            set to show timestamps from launch (ctrl+t
                          toggles them)
  NGCHAT_NO_UPDATE_CHECK  set to stop the daily check for a newer release

Both URLs must be wss/https unless the host is loopback, and the chat
host must be on the site's domain. A login is stored per site, so
switching NGCHAT_SITE_URL never sends one site's cookie to another; log
in once per site.
`, run.DefaultWSURL, run.DefaultSiteURL, theme.Default().Name,
		theme.DefaultLight().Name, themeNames(false), themeNames(true),
		strings.Join(splash.Names(), ", "))
}

// themeNames lists the built-in themes of one kind for the help text.
func themeNames(light bool) string {
	var names []string
	for _, name := range theme.Names() {
		if t, _ := theme.Lookup(name); t.Light == light {
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// fatal reports the error and exits 1.
func fatal(err error) {
	report(err)
	os.Exit(1)
}

// report prints the error to stderr. The entry-gate notice carries
// styling from the renderer, which Lip Gloss v2 no longer downsamples
// at render time, so the writer does it for the terminal at hand.
func report(err error) {
	_, _ = lipgloss.Fprintln(os.Stderr, "ngchat:", err)
}
