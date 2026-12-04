package main

import (
	"fmt"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	xansi "github.com/charmbracelet/x/ansi"

	"github.com/newgrounds-inc/ngchat-cli/internal/splash"
	"github.com/newgrounds-inc/ngchat-cli/internal/theme"
)

const (
	galleryFrameRate = 33 * time.Millisecond
	galleryHold      = 1200 * time.Millisecond
)

type galleryTick time.Time

type galleryModel struct {
	effects  []splash.Effect
	themes   []string
	effectIx int
	themeIx  int
	auto     bool

	profile colorprofile.Profile
	base    splash.Art
	art     splash.Art
	fits    bool
	width   int
	height  int
	start   time.Time
	elapsed time.Duration
}

func runSplashGallery(initialSplash, initialTheme string) error {
	m, err := newGalleryModel(initialSplash, initialTheme)
	if err != nil {
		return err
	}
	_, err = tea.NewProgram(m).Run()
	return err
}

func newGalleryModel(initialSplash, initialTheme string) (galleryModel, error) {
	effects := splash.All()
	themes := theme.Names()

	effectIx := 0
	switch s := strings.ToLower(strings.TrimSpace(initialSplash)); s {
	case "", "random", "none", "off":
	default:
		e, ok := splash.Lookup(s)
		if !ok {
			return galleryModel{}, fmt.Errorf("unknown splash %q (splashes: %s)",
				initialSplash, strings.Join(splash.Names(), ", "))
		}
		for i, cand := range effects {
			if cand.Name() == e.Name() {
				effectIx = i
				break
			}
		}
	}

	themeIx := 0
	if initialTheme != "" {
		t, ok := theme.Lookup(initialTheme)
		if !ok {
			return galleryModel{}, fmt.Errorf("unknown theme %q (themes: %s)",
				initialTheme, strings.Join(themes, ", "))
		}
		for i, name := range themes {
			if name == t.Name {
				themeIx = i
				break
			}
		}
	} else {
		def := theme.Default().Name
		for i, name := range themes {
			if name == def {
				themeIx = i
				break
			}
		}
	}

	return galleryModel{
		effects:  effects,
		themes:   themes,
		effectIx: effectIx,
		themeIx:  themeIx,
		auto:     true,
		profile:  colorprofile.Detect(os.Stdout, os.Environ()),
		base:     splash.Wordmark(),
		start:    time.Now(),
	}, nil
}

func (m galleryModel) Init() tea.Cmd {
	return tea.Tick(galleryFrameRate, func(t time.Time) tea.Msg {
		return galleryTick(t)
	})
}

func (m galleryModel) currentTheme() theme.Theme {
	th, _ := theme.Lookup(m.themes[m.themeIx])
	return th.ForProfile(m.profile)
}

func (m galleryModel) currentEffect() splash.Effect {
	return m.effects[m.effectIx]
}

func (m *galleryModel) restart(now time.Time) {
	m.start = now
	m.elapsed = 0
}

func (m galleryModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.art, m.fits = splash.Fit(m.base, m.width-2, m.height-4)
		return m, nil

	case galleryTick:
		now := time.Time(msg)
		m.elapsed = now.Sub(m.start)
		if m.auto && m.elapsed >= m.currentEffect().Duration()+galleryHold {
			m.effectIx = (m.effectIx + 1) % len(m.effects)
			m.restart(now)
		}
		return m, tea.Tick(galleryFrameRate, func(t time.Time) tea.Msg {
			return galleryTick(t)
		})

	case tea.KeyPressMsg:
		switch msg.String() {
		case "q", "esc", "ctrl+c":
			return m, tea.Quit
		case "n", "right", "enter":
			m.effectIx = (m.effectIx + 1) % len(m.effects)
			m.restart(time.Now())
		case "p", "left":
			m.effectIx = (m.effectIx - 1 + len(m.effects)) % len(m.effects)
			m.restart(time.Now())
		case "r", "space", " ":
			m.restart(time.Now())
		case "a":
			m.auto = !m.auto
		case "t":
			m.themeIx = (m.themeIx + 1) % len(m.themes)
		}
		return m, nil
	}
	return m, nil
}

func (m galleryModel) View() tea.View {
	v := tea.NewView(m.content())
	v.AltScreen = true
	v.WindowTitle = "ngchat splash gallery · " + m.currentEffect().Name()
	return v
}

func (m galleryModel) content() string {
	if m.width <= 0 || m.height <= 0 {
		return ""
	}
	th := m.currentTheme()
	pal := splash.FromTheme(th)
	eff := m.currentEffect()

	autoState := "off"
	if m.auto {
		autoState = "on"
	}
	status := fmt.Sprintf("[%d/%d] %s (%s) · theme: %s · auto: %s",
		m.effectIx+1, len(m.effects), eff.Name(), eff.Duration(),
		th.Name, autoState)
	hints := "n/p next/prev · space replay · a auto · t theme · q quit"

	maxW := max(1, m.width-2)
	center := lipgloss.NewStyle().Width(m.width).Align(lipgloss.Center)
	statusLine := center.Render(lipgloss.NewStyle().Foreground(th.Primary).
		Render(xansi.Truncate(status, maxW, "…")))
	hintsLine := center.Render(lipgloss.NewStyle().Faint(true).
		Render(xansi.Truncate(hints, maxW, "…")))

	if !m.fits {
		msg := center.Render("terminal too small for splash wordmark")
		return lipgloss.Place(m.width, m.height-2, lipgloss.Center, lipgloss.Center, msg) +
			"\n" + statusLine + "\n" + hintsLine
	}

	stageRows := m.height - 3
	artX := max(0, (m.width-m.art.W)/2)
	artRow := max(0, (stageRows-m.art.Rows())/2)
	stage := splash.Stage{W: m.width, Rows: stageRows, ArtX: artX, ArtRow: artRow}
	lines := eff.Frame(m.art, stage, pal, m.elapsed)

	return strings.Join(lines, "\n") + "\n\n" + statusLine + "\n" + hintsLine
}
