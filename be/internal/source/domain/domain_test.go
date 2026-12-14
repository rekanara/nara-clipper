// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package domain

import "testing"

func TestParseYouTube(t *testing.T) {
	ok := map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":     "dQw4w9WgXcQ",
		"https://youtube.com/watch?v=dQw4w9WgXcQ&t=42s":   "dQw4w9WgXcQ",
		"https://m.youtube.com/watch?v=dQw4w9WgXcQ":       "dQw4w9WgXcQ",
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ":   "dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ?si=abc":             "dQw4w9WgXcQ",
		"https://www.youtube.com/shorts/dQw4w9WgXcQ":      "dQw4w9WgXcQ",
		"https://www.youtube.com/live/dQw4w9WgXcQ":        "dQw4w9WgXcQ",
		"  https://WWW.YouTube.com/watch?v=dQw4w9WgXcQ  ": "dQw4w9WgXcQ",
	}
	for in, want := range ok {
		id, canon, err := ParseYouTube(in)
		if err != nil || id != want || canon != "https://www.youtube.com/watch?v="+want {
			t.Errorf("%q: got %q %q %v", in, id, canon, err)
		}
	}
	bad := []string{
		"http://www.youtube.com/watch?v=dQw4w9WgXcQ",          // not https
		"https://www.youtube.com:8443/watch?v=dQw4w9WgXcQ",    // port
		"https://user:pw@www.youtube.com/watch?v=dQw4w9WgXcQ", // credentials
		"https://evil.com/watch?v=dQw4w9WgXcQ",
		"https://youtube.com.evil.com/watch?v=dQw4w9WgXcQ",
		"https://127.0.0.1/watch?v=dQw4w9WgXcQ",
		"https://169.254.169.254/latest/meta-data",
		"https://www.youtube.com/playlist?list=PL123",
		"https://www.youtube.com/watch?v=short",
		"https://youtu.be/../../etc/passwd",
		"file:///etc/passwd",
		"",
	}
	for _, in := range bad {
		if _, _, err := ParseYouTube(in); err != ErrURLNotAllowed {
			t.Errorf("%q: accepted", in)
		}
	}
}

func TestParts(t *testing.T) {
	for size, want := range map[int64]int{1: 1, PartSize: 1, PartSize + 1: 2, 3 * PartSize: 3} {
		if got := Parts(size); got != want {
			t.Errorf("Parts(%d) = %d, want %d", size, got, want)
		}
	}
}
