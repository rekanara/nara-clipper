// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package infrastructure

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"1.2.0", "1.1.9", true}, {"1.10.0", "1.9.0", true}, {"1.1.0", "1.1.0", false}, {"1.0.9", "1.1.0", false}, {"1.2.0", "dev", false}, {"", "1.1.0", false}} {
		if got := newer(c.a, c.b); got != c.want {
			t.Errorf("newer(%s, %s) = %v", c.a, c.b, got)
		}
	}
}

func TestReleasesAsksOnceAndSurvivesFailure(t *testing.T) {
	calls, status := 0, http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls++
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"tag_name":"v1.4.0"}`))
	}))
	defer srv.Close()
	ctx := context.Background()

	r := &Releases{Current: "1.3.1", url: srv.URL}
	gone, cancel := context.WithCancel(ctx)
	cancel() // a closed tab must not spoil the answer for the others
	if a, b := r.Newer(gone), r.Newer(ctx); a != "1.4.0" || b != "1.4.0" || calls != 1 {
		t.Fatalf("got %q, %q after %d calls", a, b, calls)
	}
	status, r.next = http.StatusForbidden, time.Time{}
	if got := r.Newer(ctx); got != "1.4.0" || calls != 2 {
		t.Fatalf("after a failure: %q, %d calls", got, calls)
	}
	if r.Newer(ctx); calls != 2 {
		t.Fatal("asked again right after a failure")
	}
	for _, v := range []string{"", "dev"} {
		if got := (&Releases{Current: v, url: srv.URL}).Newer(ctx); got != "" || calls != 2 {
			t.Fatalf("a %q build asked for releases", v)
		}
	}
}
