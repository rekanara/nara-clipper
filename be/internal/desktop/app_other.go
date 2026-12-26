// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

//go:build !windows && !(darwin && cgo)

package desktop

import "log/slog"

// RunApp without a window: Linux has no desktop app, and cmd/api is also the
// server binary, which must not pull in a GUI toolkit.
func RunApp(_ *Launcher, _ func(), run func(*App) error) {
	_ = run(&App{&printed{show: func(u string) {
		if err := OpenURL(u); err != nil {
			slog.Error("open browser", "err", err)
		}
	}}})
}
