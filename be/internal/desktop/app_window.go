// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

//go:build windows || (darwin && cgo)

package desktop

import (
	_ "embed"
	"encoding/json"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

var (
	//go:embed icons/tray-template.png
	templateIcon []byte // macOS menu bar: black + alpha, tinted by the system
	//go:embed icons/tray.ico
	colorIcon []byte // Windows tray
)

const splash = `<!doctype html><meta name="color-scheme" content="dark"><title>Nara Clipper</title>
<body style="margin:0;height:100vh;display:grid;place-items:center;background:#0d0f0e;color:#c9cfcc;font:16px system-ui">
<p role="status">Starting Nara Clipper…</p>`

// window is the app with its own window (Wails: WKWebView or WebView2).
//
// Everything that touches the UI is queued on the main thread, never waited
// for: while quitting, the main thread itself waits for the launcher to stop.
type window struct {
	l    *Launcher
	app  *application.App
	win  *application.WebviewWindow
	quit func()

	windowed bool     // false: no WebView2, the browser is used
	waiting  []func() // onWindow calls made before the window exists; main thread only

	state, openItem, browserItem, update *application.MenuItem

	link     atomic.Pointer[func() string]
	busy     atomic.Pointer[func() bool]
	home     atomic.Pointer[string] // the dashboard's address
	loaded   atomic.Bool            // the dashboard ran in the window
	signedIn time.Time              // last sign-in link given to the window
	quitting atomic.Bool
	finished chan struct{} // run returned: everything has stopped
}

// RunApp takes over the calling goroutine (macOS needs the main thread) until
// the app quits. run does the work; quit must make it return.
func RunApp(l *Launcher, quit func(), run func(*App) error) {
	w := &window{l: l, quit: quit, finished: make(chan struct{})}
	w.app = application.New(application.Options{
		Name:                        "Nara Clipper",
		Description:                 "Turns long videos into vertical clips",
		Logger:                      slog.Default(), // on macOS it starts with its Dock icon; hide() removes it
		DisableDefaultSignalHandler: true,           // desktopCmd has its own
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true, WebviewUserDataPath: l.Path("webview"),
			AdditionalBrowserArgs: strings.Fields(os.Getenv("NARA_WEBVIEW_ARGS")), // desktop/window.py steers the window
		},
		ShouldQuit: w.shouldQuit,
		RawMessageHandler: func(_ application.Window, msg string, from *application.OriginInfo) {
			if home := w.home.Load(); home != nil && from != nil {
				w.message(pageMessage(from.Origin, *home, msg))
			}
		},
		ErrorHandler: func(err error) { slog.Error("app window", "err", err) },
	})
	w.menus()
	if webviewInstalled() {
		w.windowed = true
		application.InvokeAsync(w.newWindow) // first in line, so later calls find it
	} else {
		slog.Warn("WebView2 is not installed; the dashboard opens in the browser")
	}
	go func() {
		if err := run(&App{w}); err != nil && !w.quitting.Load() {
			w.failed()
		}
		w.quitting.Store(true)
		close(w.finished)
		w.app.Quit() // on macOS this exits the process
	}()
	if err := w.app.Run(); err != nil {
		slog.Error("app window", "err", err)
		quit()
		<-w.finished
	}
}

func (w *window) menus() {
	if runtime.GOOS == "darwin" { // also gives the page copy, paste and undo
		m := w.app.NewMenu()
		m.AddRole(application.AppMenu)
		m.AddRole(application.EditMenu)
		view := m.AddSubmenu("View")
		for _, r := range []application.Role{application.Reload, application.ResetZoom, application.ZoomIn, application.ZoomOut, application.ToggleFullscreen} {
			view.AddRole(r)
		}
		m.AddRole(application.WindowMenu)
		w.app.Menu.Set(m)
		w.app.Event.OnApplicationEvent(events.Mac.ApplicationShouldHandleReopen, func(*application.ApplicationEvent) { w.open() })
	}
	m := w.app.NewMenu()
	add := func(label string, fn func()) *application.MenuItem {
		return m.Add(label).OnClick(func(*application.Context) { fn() })
	}
	w.state = m.Add("Starting…").SetEnabled(false)
	w.openItem = add("Open Nara Clipper", w.open)
	w.browserItem = add("Open in browser", w.browser).SetEnabled(false)
	w.update = add("", func() { _ = OpenURL(ReleasesURL) }).SetHidden(true)
	m.AddSeparator()
	add("Open data folder", func() { _ = OpenURL(w.l.Data) })
	add("Open logs folder", func() { _ = OpenURL(w.l.Path("logs")) })
	m.AddSeparator()
	add("Quit Nara Clipper", w.app.Quit)
	tray := w.app.SystemTray.New()
	tray.SetMenu(m)
	if runtime.GOOS == "darwin" {
		tray.SetTemplateIcon(templateIcon)
	} else {
		tray.SetIcon(colorIcon)
		tray.OnClick(w.open) // a left click opens, a right click shows the menu
	}
	tray.SetTooltip("Nara Clipper")
}

func (w *window) newWindow() {
	p := w.l.placement()
	opt := application.WebviewWindowOptions{
		Title: "Nara Clipper", HTML: splash,
		Width: p.Width, Height: p.Height, MinWidth: minWidth, MinHeight: minHeight,
		BackgroundColour:   application.NewRGB(13, 15, 14),
		ZoomControlEnabled: true,
	}
	if p.Maximised {
		opt.StartState = application.WindowStateMaximised
	}
	w.win = w.app.Window.NewWithOptions(opt)
	// Closing only hides: clips keep being made (M12 A3).
	w.win.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		if !w.quitting.Load() {
			e.Cancel()
			w.hide()
		}
	})
	onDownload(func(name string) { w.tell("nara:download", name) })
	if !p.Maximised && (p.X != 0 || p.Y != 0) {
		// Not through the options: their size leaves out the title bar, the
		// remembered one has it, and the window would grow on every start.
		w.win.SetBounds(application.Rect{X: p.X, Y: p.Y, Width: p.Width, Height: p.Height})
	}
	w.open()
	for _, fn := range w.waiting {
		fn()
	}
	w.waiting = nil
}

// onWindow queues fn on the main thread, after the window is there: while
// WebView2 starts, Windows already runs what else is queued.
func (w *window) onWindow(fn func()) {
	application.InvokeAsync(func() {
		if w.win == nil {
			w.waiting = append(w.waiting, fn)
			return
		}
		fn()
	})
}

// tell sends an event to the dashboard.
func (w *window) tell(event, detail string) {
	d, _ := json.Marshal(detail)
	w.onWindow(func() {
		w.win.ExecJS(`window.dispatchEvent(new CustomEvent("` + event + `",{detail:` + string(d) + `}))`)
	})
}

func (w *window) hide() {
	w.keepPlacement()
	w.win.ExecJS(`document.querySelectorAll("video,audio").forEach((m)=>m.pause())`)
	w.win.Hide()
	dockIcon(false)
}

func (w *window) keepPlacement() {
	p := w.l.placement()
	if p.Maximised = w.win.IsMaximised(); !p.Maximised && !w.win.IsFullscreen() && !w.win.IsMinimised() {
		b := w.win.Bounds()
		p.X, p.Y, p.Width, p.Height = b.X, b.Y, b.Width, b.Height
	}
	w.l.savePlacement(p)
}

func (w *window) open() {
	if !w.windowed {
		w.browser()
		return
	}
	w.onWindow(func() {
		if w.quitting.Load() {
			return
		}
		dockIcon(true)
		w.win.Show()
		if w.win.IsMinimised() {
			w.win.UnMinimise()
		}
		if !w.onScreen() {
			w.win.Center()
		}
		w.win.Focus()
	})
}

// onScreen is false when the monitor the window was on is gone.
func (w *window) onScreen() bool {
	b, screens := w.win.Bounds(), w.app.Screen.GetAll()
	for _, s := range screens {
		if a := s.WorkArea; b.X < a.X+a.Width-60 && b.X+b.Width > a.X+60 && b.Y < a.Y+a.Height-60 && b.Y+b.Height > a.Y+60 {
			return true
		}
	}
	return len(screens) == 0
}

func (w *window) browser() {
	if link := w.link.Load(); link != nil {
		if err := OpenURL((*link)()); err != nil {
			slog.Error("open browser", "err", err)
		}
	}
}

func (w *window) ready(link func() string, busy func() bool) {
	first := link()
	w.link.Store(&link)
	w.busy.Store(&busy)
	w.home.Store(&first)
	application.InvokeAsync(func() { w.browserItem.SetEnabled(true) })
	if !w.windowed {
		_ = OpenURL(first)
		return
	}
	w.onWindow(func() { w.win.SetURL(first) })
	time.AfterFunc(time.Minute, func() {
		if !w.loaded.Load() && !w.quitting.Load() {
			slog.Error("the dashboard did not load in the window; opening the browser")
			w.browser()
		}
	})
}

// message does what the dashboard asked for; see pageMessage.
func (w *window) message(verb, arg string) {
	switch verb {
	case "ready":
		if !w.loaded.Swap(true) {
			slog.Info("dashboard loaded in the app window")
		}
	case "open":
		_ = OpenURL(arg)
	case "reveal":
		revealDownload(arg)
	case "signin": // the session ended while the window was open
		w.onWindow(func() {
			if time.Since(w.signedIn) > 10*time.Second { // never a loop
				w.signedIn = time.Now()
				w.win.SetURL((*w.link.Load())())
			}
		})
	}
}

func (w *window) status(s string) { application.InvokeAsync(func() { w.state.SetLabel(s) }) }

func (w *window) offer(version string) {
	application.InvokeAsync(func() { w.update.SetLabel("Version " + version + " is available").SetHidden(false) })
}

// failed keeps the menu up, so the logs can be opened, until the user quits.
func (w *window) failed() {
	w.status("Could not start. Open the logs folder for details.")
	application.InvokeAsync(func() {
		if ask("Nara Clipper could not start", "The logs say what went wrong.", "Open logs", "Close") {
			_ = OpenURL(w.l.Path("logs"))
		}
	})
	for !w.quitting.Load() {
		time.Sleep(200 * time.Millisecond)
	}
}

// shouldQuit answers every way of quitting (menu, Cmd+Q, logout, --quit) on
// the main thread. It waits until the database has stopped, so a logout does
// not cut it off, and so UI calls made meanwhile must not wait for this thread.
func (w *window) shouldQuit() bool {
	if !w.quitting.Load() {
		if busy := w.busy.Load(); busy != nil && (*busy)() &&
			!ask("Quit Nara Clipper?", "A video is still being processed. It continues when you open the app again.", "Quit", "Cancel") {
			return false
		}
		w.quitting.Store(true)
		w.quit()
	}
	if w.win != nil && w.win.IsVisible() {
		w.hide() // also remembers where it was
	}
	select {
	case <-w.finished:
	case <-time.After(time.Minute):
		slog.Error("the app did not stop within a minute")
	}
	return true
}
