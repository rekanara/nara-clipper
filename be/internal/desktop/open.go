// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// OpenURL hands url to the default browser (or a folder to the file manager).
func OpenURL(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	hideWindow(cmd)
	return cmd.Start()
}

// One launcher per user: the first listens on a control port (written to
// launcher.port) and a second start just asks it to open the dashboard. The
// key from secrets.env (owner-only) keeps other accounts on the computer out.
// ponytail: two launches in the same instant can both start; a lock file
// fixes that if it ever shows up.

const keyHeader = "X-Nara-Launcher-Key"

// Forward asks a running launcher to open the dashboard; false when none answers.
func (l *Launcher) Forward() bool { return l.call("/open") }

// Quit asks a running launcher to stop and waits (up to a minute) until it
// has stopped the database too. True when no launcher is left running.
func (l *Launcher) Quit() bool {
	if !l.call("/quit") {
		return !fileExists(l.Path("launcher.port"))
	}
	for i := 0; i < 600 && fileExists(l.Path("launcher.port")); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	return !fileExists(l.Path("launcher.port"))
}

func (l *Launcher) call(path string) bool {
	b, err := os.ReadFile(l.Path("launcher.port"))
	if err != nil {
		return false
	}
	port, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		return false
	}
	req, _ := http.NewRequest(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+path, nil)
	req.Header.Set(keyHeader, l.Secrets["DESKTOP_LAUNCHER_KEY"])
	res, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == http.StatusNoContent
}

// Listen serves the control port until ctx ends: POST /open runs open,
// POST /quit runs quit (the smoke test, the uninstaller).
func (l *Launcher) Listen(ctx context.Context, open, quit func()) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	port := strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	if err := os.WriteFile(l.Path("launcher.port"), []byte(port), 0o600); err != nil {
		ln.Close()
		return err
	}
	key := []byte(l.Secrets["DESKTOP_LAUNCHER_KEY"])
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fn := map[string]func(){"/open": open, "/quit": quit}[r.URL.Path]
		if r.Method != http.MethodPost || fn == nil || subtle.ConstantTimeCompare([]byte(r.Header.Get(keyHeader)), key) != 1 {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		go fn()
		w.WriteHeader(http.StatusNoContent)
	})}
	go func() {
		<-ctx.Done()
		_ = srv.Close() // launcher.port goes when everything has stopped (Done)
	}()
	if err := srv.Serve(ln); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Done marks the launcher stopped: Quit is waiting for this.
func (l *Launcher) Done() { _ = os.Remove(l.Path("launcher.port")) }

// ReleasesURL is where the update notice points.
const ReleasesURL = "https://github.com/rekanara/nara-clipper/releases/latest"

// NewerRelease reports the latest published version when it is newer than
// current ("1.2.0"). Any failure means no notice: it is only a hint.
func NewerRelease(ctx context.Context, current string) (string, bool) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/rekanara/nara-clipper/releases/latest", nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nara-clipper-desktop")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", false
	}
	defer res.Body.Close()
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&rel) != nil {
		return "", false
	}
	latest := strings.TrimPrefix(rel.Tag, "v")
	return latest, newer(latest, current)
}

// newer compares dotted versions numerically: 1.10.0 > 1.9.2. A version
// that does not parse (a dev build) never counts as newer or older.
func newer(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	if len(pa) != 3 || len(pb) != 3 {
		return false
	}
	for i := range 3 {
		x, err1 := strconv.Atoi(pa[i])
		y, err2 := strconv.Atoi(pb[i])
		if err1 != nil || err2 != nil {
			return false
		}
		if x != y {
			return x > y
		}
	}
	return false
}
