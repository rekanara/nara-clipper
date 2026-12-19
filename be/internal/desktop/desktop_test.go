// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	"context"
	"os"
	"runtime"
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

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.2.0", "1.1.9", true}, {"1.10.0", "1.9.0", true}, {"1.1.0", "1.1.0", false}, {"1.0.9", "1.1.0", false}, {"1.2.0", "dev", false}} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}
