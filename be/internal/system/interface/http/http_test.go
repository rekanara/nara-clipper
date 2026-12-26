// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package http

import "testing"

// The names must match what desktop/build.py publishes.
func TestUpdateURL(t *testing.T) {
	const dl = "https://github.com/rekanara/nara-clipper/releases/download/v1.4.0/nara-clipper-1.4.0-"
	for _, c := range []struct {
		goos    string
		desktop bool
		want    string
	}{
		{"darwin", true, dl + "macos-arm64.dmg"},
		{"windows", true, dl + "windows-x64.exe"},
		{"linux", true, releases + "/tag/v1.4.0"},
		{"linux", false, upgradeGuide},
	} {
		if got := updateURL("1.4.0", c.goos, c.desktop); got != c.want {
			t.Errorf("%s desktop=%v: %s", c.goos, c.desktop, got)
		}
	}
}
