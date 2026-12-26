// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs

//go:build cgo

package desktop

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -mmacosx-version-min=13.0
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#include <stdbool.h>
#include <stdlib.h>
void naraDockIcon(bool show);
bool naraAsk(const char *title, const char *text, const char *yes, const char *no);
char *naraDownloads(void);
*/
import "C"

import (
	"os/exec"
	"path/filepath"
	"unsafe"
)

var downloaded = func(string) {}

// onDownload registers what runs after a download: with the file's name in
// the Downloads folder, or "" when it failed.
func onDownload(fn func(name string)) { downloaded = fn }

//export naraDownloaded
func naraDownloaded(name *C.char) { downloaded(C.GoString(name)) }

func webviewInstalled() bool { return true }

// dockIcon shows the app in the Dock while its window is open (M12 A4).
// Main thread only.
func dockIcon(show bool) { C.naraDockIcon(C.bool(show)) }

// ask shows a two-button dialog; true for yes. Main thread only.
func ask(title, text, yes, no string) bool {
	args := [4]*C.char{C.CString(title), C.CString(text), C.CString(yes), C.CString(no)}
	defer func() {
		for _, a := range args {
			C.free(unsafe.Pointer(a))
		}
	}()
	return bool(C.naraAsk(args[0], args[1], args[2], args[3]))
}

// revealDownload selects a file of the Downloads folder in Finder.
func revealDownload(name string) {
	dir := C.naraDownloads()
	defer C.free(unsafe.Pointer(dir))
	_ = exec.Command("open", "-R", filepath.Join(C.GoString(dir), name)).Start()
}
