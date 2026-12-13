// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (c) 2026 Rekanara
import starlight from "@astrojs/starlight";
import { defineConfig } from "astro/config";

const repo = "https://github.com/rekanara/nara-clipper";
const base = process.env.BASE_PATH ?? "/";

// SITE_URL / BASE_PATH let the same build serve a custom domain or a GitHub Pages subpath.
export default defineConfig({
  site: process.env.SITE_URL ?? "https://rekanara.github.io",
  base,
  integrations: [
    starlight({
      title: "Nara Clipper",
      description: "Open source clip engine: long videos in, vertical clips with word-by-word captions out.",
      logo: {
        dark: "./src/assets/nara-clipper-lockup-color-on-dark.svg",
        light: "./src/assets/nara-clipper-lockup-color-on-light.svg",
        replacesTitle: true,
      },
      favicon: "/favicon.svg",
      head: [{ tag: "link", attrs: { rel: "icon", href: `${base.replace(/\/$/, "")}/favicon.ico`, sizes: "any" } }],
      social: [{ icon: "github", label: "GitHub", href: repo }],
      editLink: { baseUrl: `${repo}/edit/main/fe/apps/site/` },
      customCss: ["./src/styles/nara.css"],
      components: { ThemeProvider: "./src/components/ThemeProvider.astro" },
      sidebar: [
        { label: "Start", items: ["docs/getting-started", "docs/install-cli"] },
        {
          label: "Deploy",
          items: ["docs/single-machine", "docs/server-and-worker", "docs/configuration", "docs/backup-restore", "docs/upgrading"],
        },
        { label: "Reference", items: [{ label: "Recipe schema", link: "/docs/reference/recipe-schema/" }] },
        { label: "Project", items: ["docs/contributing", "docs/security"] },
      ],
    }),
  ],
});
