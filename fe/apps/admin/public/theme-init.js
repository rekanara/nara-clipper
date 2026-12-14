// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara Digital Labs
// Applies the stored theme before first paint; ThemeProvider takes over after.
;(function () {
  var t = localStorage.getItem("theme")
  if (t !== "light" && t !== "dark")
    t = matchMedia("(prefers-color-scheme: light)").matches ? "light" : "dark"
  var r = document.documentElement
  r.dataset.theme = t
  r.classList.add(t)
  var l = localStorage.getItem("locale")
  r.lang =
    l === "id" || l === "en" ? l : /^id/i.test(navigator.language) ? "id" : "en"
})()
