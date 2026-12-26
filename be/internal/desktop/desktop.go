// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

// Package desktop is the launcher of the desktop app (M9b, D53): one process
// that keeps Postgres, the API and a worker running on this computer and shows
// the dashboard in its own window, with a tray / menu bar icon (M12, D58).
//
// Everything the app writes lives in one data folder; everything it ships
// (Postgres, the dashboard, the engine, FFmpeg) lives next to the binary.
package desktop

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

// Launcher holds where things are; see Open.
type Launcher struct {
	Data      string            // per-user data folder
	Resources string            // what the installer ships
	Secrets   map[string]string // secrets.env, generated on first run
}

func (l *Launcher) Path(elem ...string) string {
	return filepath.Join(append([]string{l.Data}, elem...)...)
}

// DataDir is %LOCALAPPDATA%\NaraClipper on Windows and
// ~/Library/Application Support/NaraClipper on macOS. NARA_DATA_DIR overrides.
func DataDir() (string, error) {
	if d := os.Getenv("NARA_DATA_DIR"); d != "" {
		return filepath.Abs(d)
	}
	if runtime.GOOS == "windows" {
		if d := os.Getenv("LOCALAPPDATA"); d != "" {
			return filepath.Join(d, "NaraClipper"), nil
		}
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "NaraClipper"), nil
}

// ResourcesDir is Contents/Resources inside a macOS .app, else the folder of
// the binary. NARA_RESOURCES overrides (development).
func ResourcesDir() (string, error) {
	if d := os.Getenv("NARA_RESOURCES"); d != "" {
		return filepath.Abs(d)
	}
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return "", err
	}
	dir := filepath.Dir(exe)
	if filepath.Base(dir) == "MacOS" {
		return filepath.Join(filepath.Dir(dir), "Resources"), nil
	}
	return dir, nil
}

// secretSpecs are generated once and kept in secrets.env (owner-only). Adding
// one later is safe: only missing keys are generated.
var secretSpecs = map[string]func() string{
	"JWT_ACCESS_SECRET":    func() string { return random(32) },
	"REFRESH_TOKEN_PEPPER": func() string { return random(32) },
	"APP_ENCRYPTION_KEYS":  func() string { return "d1:" + base64.StdEncoding.EncodeToString(randomBytes(32)) },
	"DB_PASSWORD":          func() string { return random(24) },
	"DESKTOP_WORKER_TOKEN": func() string { return "ncw_" + random(32) },
	"DESKTOP_LAUNCHER_KEY": func() string { return random(32) },
}

func randomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return b
}

func random(n int) string { return hex.EncodeToString(randomBytes(n)) }

// Open creates the data folder and loads (or makes) the secrets.
func Open() (*Launcher, error) {
	data, err := DataDir()
	if err != nil {
		return nil, err
	}
	res, err := ResourcesDir()
	if err != nil {
		return nil, err
	}
	l := &Launcher{Data: data, Resources: res}
	for _, d := range []string{"db", "media", "models", "cache", "logs", "backups"} {
		if err := os.MkdirAll(l.Path(d), 0o700); err != nil {
			return nil, err
		}
	}
	file := l.Path("secrets.env")
	l.Secrets, err = godotenv.Read(file)
	if err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("read %s: %w", file, err)
	}
	if l.Secrets == nil {
		l.Secrets = map[string]string{}
	}
	changed := false
	for k, gen := range secretSpecs {
		if l.Secrets[k] == "" {
			l.Secrets[k], changed = gen(), true
		}
	}
	if changed {
		keys := make([]string, 0, len(l.Secrets))
		for k := range l.Secrets {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var b strings.Builder
		b.WriteString("# Nara Clipper desktop secrets. Generated on first run; do not share.\n")
		for _, k := range keys {
			fmt.Fprintf(&b, "%s=%s\n", k, l.Secrets[k])
		}
		if err := os.WriteFile(file, []byte(b.String()), 0o600); err != nil {
			return nil, err
		}
	}
	return l, nil
}

// Ports are the local ports of the database, the API and the file server: the
// ones of the last start when they are still free, else new ones. The page
// keeps the theme, the language and resumable uploads per address, so a new
// API port would forget them.
func (l *Launcher) Ports() (ports [3]int, err error) {
	file := l.Path("ports.json")
	if b, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(b, &ports) // unreadable: all new
	}
	for i := range ports {
		ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(ports[i]))
		if err != nil {
			if ln, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
				return ports, err
			}
		}
		defer ln.Close() // all held until the end, so they differ
		ports[i] = ln.Addr().(*net.TCPAddr).Port
	}
	b, _ := json.Marshal(ports)
	return ports, os.WriteFile(file, b, 0o600)
}

// tool finds a shipped program: Resources/<dir>/<name>, then NARA_<ENV>_DIR,
// then PATH (development machines with Homebrew Postgres).
func (l *Launcher) tool(dir, envDir, name string) string {
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	for _, d := range []string{os.Getenv(envDir), filepath.Join(l.Resources, dir)} {
		if d == "" {
			continue
		}
		if p := filepath.Join(d, name); fileExists(p) {
			return p
		}
	}
	return name // exec resolves it on PATH
}

func fileExists(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}

// TrimLog empties a log that grew past 20 MB, so logs never fill a disk.
// ponytail: truncation, not rotation; rotate if people need older lines.
func TrimLog(path string) {
	if fi, err := os.Stat(path); err == nil && fi.Size() > 20<<20 {
		_ = os.Truncate(path, 0)
	}
}
