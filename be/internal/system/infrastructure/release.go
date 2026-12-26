// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package infrastructure

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const latestReleaseAPI = "https://api.github.com/repos/rekanara/nara-clipper/releases/latest"

// Releases looks up the latest published version and remembers the answer.
type Releases struct {
	Current string // the running version; a dev build never asks
	url     string // tests only

	mu     sync.Mutex
	latest string
	next   time.Time
}

// Newer returns the latest version when it is newer than Current, else "".
// GitHub is asked at most once a day, or an hour after a failure. A failure
// keeps the last answer: the notice is only a hint.
func (r *Releases) Newer(ctx context.Context) string {
	if _, ok := parseVersion(r.Current); !ok {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if now := time.Now(); now.After(r.next) {
		// The answer is for everyone, so a caller that leaves must not cancel it.
		if v, err := r.fetch(context.WithoutCancel(ctx)); err == nil {
			r.latest, r.next = v, now.Add(24*time.Hour)
		} else {
			r.next = now.Add(time.Hour)
		}
	}
	if newer(r.latest, r.Current) {
		return r.latest
	}
	return ""
}

func (r *Releases) fetch(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	url := r.url
	if url == "" {
		url = latestReleaseAPI
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "nara-clipper")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return "", errors.New("latest release: " + res.Status)
	}
	var rel struct {
		Tag string `json:"tag_name"`
	}
	if err := json.NewDecoder(res.Body).Decode(&rel); err != nil {
		return "", err
	}
	return strings.TrimPrefix(rel.Tag, "v"), nil
}

// newer compares versions numerically: 1.10.0 > 1.9.2. One that does not
// parse never counts as newer or older.
func newer(a, b string) bool {
	x, ok1 := parseVersion(a)
	y, ok2 := parseVersion(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}
	return false
}

func parseVersion(s string) (v [3]int, ok bool) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return v, false
		}
		v[i] = n
	}
	return v, true
}
