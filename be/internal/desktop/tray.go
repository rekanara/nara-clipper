// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	_ "embed"
	"log/slog"
	"runtime"

	"fyne.io/systray"
)

var (
	//go:embed icons/tray-template.png
	templateIcon []byte // macOS menu bar: black + alpha, tinted by the system
	//go:embed icons/tray.ico
	colorIcon []byte // Windows tray
)

// Tray is the menu: status, open, update notice, folders, quit.
type Tray struct {
	status, open, update *systray.MenuItem
}

// TrayActions are what the menu items do.
type TrayActions struct {
	Open, OpenData, OpenLogs, Update, Quit func()
}

// RunTray takes over the calling goroutine (macOS needs the main thread)
// until Quit; ready runs once the icon is up.
func RunTray(a TrayActions, ready func(*Tray)) {
	systray.Run(func() {
		if runtime.GOOS == "darwin" {
			systray.SetTemplateIcon(templateIcon, templateIcon)
		} else {
			systray.SetIcon(colorIcon)
		}
		systray.SetTooltip("Nara Clipper")
		t := &Tray{}
		t.status = systray.AddMenuItem("Starting…", "")
		t.status.Disable()
		t.open = systray.AddMenuItem("Open Nara Clipper", "Open the dashboard in your browser")
		t.open.Disable()
		t.update = systray.AddMenuItem("", "")
		t.update.Hide()
		systray.AddSeparator()
		data := systray.AddMenuItem("Open data folder", "Videos, clips, database and backups")
		logs := systray.AddMenuItem("Open logs folder", "")
		systray.AddSeparator()
		quit := systray.AddMenuItem("Quit Nara Clipper", "Stop the app and its database")
		on := func(m *systray.MenuItem, fn func()) {
			go func() {
				for range m.ClickedCh {
					fn()
				}
			}()
		}
		on(t.open, a.Open)
		on(t.update, a.Update)
		on(data, a.OpenData)
		on(logs, a.OpenLogs)
		on(quit, func() {
			quit.Disable()
			t.Status("Stopping…")
			a.Quit()
		})
		go ready(t)
	}, nil)
}

// A nil *Tray (headless) logs instead.

// Status shows one line of state at the top of the menu.
func (t *Tray) Status(s string) {
	if t == nil {
		slog.Info("desktop status", "status", s)
		return
	}
	t.status.SetTitle(s)
}

// Ready enables Open once the dashboard answers.
func (t *Tray) Ready() {
	if t != nil {
		t.open.Enable()
	}
}

// Offer shows the update notice.
func (t *Tray) Offer(version string) {
	if t != nil {
		t.update.SetTitle("Version " + version + " is available")
		t.update.Show()
	}
}

// QuitTray ends RunTray.
func QuitTray() { systray.Quit() }
