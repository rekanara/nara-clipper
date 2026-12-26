// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

package desktop

import (
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// webviewInstalled looks for the WebView2 runtime where Microsoft documents
// it. Windows 11 ships it; the installer adds it on Windows 10 (M12 A7).
func webviewInstalled() bool {
	const id = `Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, at := range []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\` + id},
		{registry.CURRENT_USER, `Software\` + id},
	} {
		k, err := registry.OpenKey(at.root, at.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("pv")
		k.Close()
		if err == nil && v != "" && v != "0.0.0.0" {
			return true
		}
	}
	return false
}

// WebView2 saves to Downloads and shows its own list with "Open folder".
func onDownload(func(string)) {}
func revealDownload(string)   {}

func dockIcon(bool) {} // the taskbar follows the window by itself

// ask shows a Yes/No box; Windows words the buttons.
func ask(title, text, _, _ string) bool {
	t, _ := windows.UTF16PtrFromString(title)
	b, _ := windows.UTF16PtrFromString(text)
	r, _ := windows.MessageBox(0, b, t, windows.MB_YESNO|windows.MB_ICONQUESTION|windows.MB_SETFOREGROUND)
	return r == 6 // IDYES
}
