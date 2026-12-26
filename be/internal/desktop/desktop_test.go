// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	"context"
	"net"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOpenKeepsSecrets(t *testing.T) {
	t.Setenv("NARA_DATA_DIR", t.TempDir())
	a, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	for k := range secretSpecs {
		if a.Secrets[k] == "" {
			t.Fatalf("%s not generated", k)
		}
	}
	fi, err := os.Stat(a.Path("secrets.env"))
	// Windows has no Unix modes; the folder under %LOCALAPPDATA% is per user.
	if err != nil || (runtime.GOOS != "windows" && fi.Mode().Perm() != 0o600) {
		t.Fatalf("secrets.env: %v %v", fi.Mode(), err)
	}
	b, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range a.Secrets {
		if b.Secrets[k] != v {
			t.Fatalf("%s changed on second start", k)
		}
	}
}

func TestSingleInstance(t *testing.T) {
	t.Setenv("NARA_DATA_DIR", t.TempDir())
	l, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	if l.Forward() {
		t.Fatal("forwarded with no launcher running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	opened := make(chan struct{}, 1)
	go func() {
		_ = l.Listen(ctx, func() { opened <- struct{}{} }, func() { cancel(); time.Sleep(50 * time.Millisecond); l.Done() })
	}()
	for i := 0; i < 50 && !fileExists(l.Path("launcher.port")); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !l.Forward() {
		t.Fatal("second start did not reach the first")
	}
	select {
	case <-opened:
	case <-time.After(2 * time.Second):
		t.Fatal("first launcher did not open the dashboard")
	}
	other := *l
	other.Secrets = map[string]string{"DESKTOP_LAUNCHER_KEY": "wrong"}
	if other.Forward() || other.call("/quit") {
		t.Fatal("control port accepted a wrong key")
	}
	if !l.Quit() || ctx.Err() == nil {
		t.Fatal("quit did not stop the launcher")
	}
}

func TestPortsStay(t *testing.T) {
	t.Setenv("NARA_DATA_DIR", t.TempDir())
	l, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	a, err := l.Ports()
	if err != nil || a[0] == 0 || a[0] == a[1] || a[1] == a[2] || a[0] == a[2] {
		t.Fatalf("ports %v %v", a, err)
	}
	if b, _ := l.Ports(); b != a {
		t.Fatalf("ports changed: %v then %v", a, b)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(a[1]))
	if err != nil {
		t.Skip("another program took the port")
	}
	defer ln.Close()
	if b, err := l.Ports(); err != nil || b[1] == a[1] || b[0] != a[0] {
		t.Fatalf("taken port kept: %v then %v (%v)", a, b, err)
	}
}

func TestPageMessage(t *testing.T) {
	const home = "http://127.0.0.1:4000/api/v1/auth/desktop?t=x"
	for _, c := range []struct{ origin, msg, verb, arg string }{
		{"http://127.0.0.1:4000/app/new", "nara:ready", "ready", ""},
		{"http://127.0.0.1:4000", "nara:open:https://github.com/a?b=c:d", "open", "https://github.com/a?b=c:d"},
		{"http://127.0.0.1:4000", "nara:reveal:clip-01 (1).mp4", "reveal", "clip-01 (1).mp4"},
		{"http://127.0.0.1:4001", "nara:ready", "", ""}, // another program's page
		{"https://evil.example", "nara:open:https://github.com", "", ""},
		{"", "nara:ready", "", ""},
		{"http://127.0.0.1:4000", "nara:open:file:///Applications/Calculator.app", "", ""},
		{"http://127.0.0.1:4000", "nara:open:http://127.0.0.1:4000", "", ""},
		{"http://127.0.0.1:4000", "nara:open:https://user@evil.example", "", ""},
		{"http://127.0.0.1:4000", "nara:reveal:../../.ssh/id_rsa", "", ""},
		{"http://127.0.0.1:4000", `nara:reveal:..\x`, "", ""},
		{"http://127.0.0.1:4000", "nara:quit", "", ""},
		{"http://127.0.0.1:4000", "ready", "", ""},
	} {
		if v, a := pageMessage(c.origin, home, c.msg); v != c.verb || a != c.arg {
			t.Errorf("%q from %q: got %q %q", c.msg, c.origin, v, a)
		}
	}
}

// cmd/api is also the server: its Linux image must not carry the window.
func TestServerHasNoWindow(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "../../cmd/api")
	cmd.Env = append(os.Environ(), "GOOS=linux", "CGO_ENABLED=0")
	out, err := cmd.Output()
	if err != nil {
		t.Skipf("go list: %v", err)
	}
	if strings.Contains(string(out), "wailsapp") {
		t.Fatal("the Linux server links Wails")
	}
}
