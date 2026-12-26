// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
)

// App is what the user sees of the launcher: a window with the dashboard and
// a tray / menu bar icon (M12, D58), or plain lines on stdout (headless).
type App struct{ ui ui }

type ui interface {
	status(string)
	ready(link func() string, busy func() bool)
	open()
	offer(version string)
}

// Status shows one line of state at the top of the menu.
func (a *App) Status(s string) { a.ui.status(s) }

// Ready loads the dashboard once it answers. link mints a one-time sign-in
// link; busy says whether quitting now would interrupt clips.
func (a *App) Ready(link func() string, busy func() bool) { a.ui.ready(link, busy) }

// Open brings the dashboard to the front.
func (a *App) Open() { a.ui.open() }

// Offer shows the update notice in the menu.
func (a *App) Offer(version string) { a.ui.offer(version) }

// Headless prints instead of showing anything (the smoke test).
func Headless() *App { return &App{&printed{show: func(u string) { fmt.Println("open:", u) }}} }

type printed struct {
	show func(url string)
	link func() string
}

func (p *printed) status(s string) { slog.Info("desktop status", "status", s) }
func (p *printed) offer(string)    {}
func (p *printed) ready(link func() string, _ func() bool) {
	p.link = link
	p.open()
}
func (p *printed) open() { p.show(p.link()) }

// pageMessage reads what the dashboard asked its window to do (posted by
// fe/apps/admin/src/lib/app-window.ts). Only the dashboard itself may ask,
// and only for https pages, so a stray page cannot open files or programs.
func pageMessage(origin, dashboard, msg string) (verb, arg string) {
	from, err1 := url.Parse(origin)
	home, err2 := url.Parse(dashboard)
	if err1 != nil || err2 != nil || home.Host == "" || from.Host != home.Host {
		return "", ""
	}
	msg, ok := strings.CutPrefix(msg, "nara:")
	if !ok {
		return "", ""
	}
	verb, arg, _ = strings.Cut(msg, ":")
	switch verb {
	case "ready", "signin":
		return verb, ""
	case "open":
		if u, err := url.Parse(arg); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
			return verb, u.String()
		}
	case "reveal":
		if arg != "" && arg != "." && arg != ".." && !strings.ContainsAny(arg, `/\`) {
			return verb, arg
		}
	}
	return "", ""
}

// placement is where the window was when it last closed (window.json).
type placement struct {
	X, Y, Width, Height int
	Maximised           bool
}

const minWidth, minHeight = 420, 480

func (l *Launcher) placement() placement {
	p := placement{Width: 1280, Height: 820}
	if b, err := os.ReadFile(l.Path("window.json")); err == nil {
		var saved placement
		if json.Unmarshal(b, &saved) == nil && saved.Width >= minWidth && saved.Height >= minHeight {
			return saved
		}
	}
	return p
}

func (l *Launcher) savePlacement(p placement) {
	if b, err := json.Marshal(p); err == nil {
		_ = os.WriteFile(l.Path("window.json"), b, 0o600)
	}
}
