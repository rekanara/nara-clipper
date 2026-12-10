# Nara Clipper: paket spesifikasi & desain Fase 1

Isi paket ini adalah bahan untuk membangun **Nara Clipper**, mesin klip video open source (AGPL-3.0) untuk klipper dan agensi kampanye berbayar per view.

| Isi | Keterangan |
|---|---|
| `PRD-Nara-Clipper.md` | Spesifikasi Build lengkap (9 bagian): lingkup, peran, alur, fitur per fase, model data, arsitektur & API, ketahanan mesin dan sistem, laporan, milestone M0–M7, test, larangan, keputusan. Diagram ditulis sebagai Mermaid |
| `DESIGN.md` | Panduan desain: prinsip, token warna gelap/terang, tipografi, layout, komponen, status, logo, aksesibilitas, daftar layar |
| `tokens/` | `tokens.css` (CSS variables + utilitas dasar, mode terang lewat `data-theme="light"`), `tokens.ts`, `tokens.json`, `tailwind.preset.cjs` (opsional) |
| `logo/` | Logo SVG semua varian, PNG, ikon aplikasi, favicon. Lihat `logo/README.md` |
| `design-html/` | 16 layar Fase 1 (8 gelap + 8 terang) sebagai HTML mandiri. Buka `design-html/index.html` di browser. Kontrol pengaturan di layar Buat klip bisa diklik |
| `design-source/` | Berkas sumber canvas desain (`*.dc.html` + `canvas.json`), termasuk papan 4 arah logo |

Tautan hidup:

- PRD: https://claude.ai/artifact/U3BrXYxTfe27cZTmq9Mj9E
- Canvas desain: https://claude.ai/artifact/UWWYWtDgM4AdAaZsRjQde7

## Cara pakai untuk AI coding agent

1. Baca `PRD-Nara-Clipper.md` sampai habis, lalu ikuti **Aturan kerja untuk agent** di bagian 1 (plan di `docs/plan/`, asumsi dikonfirmasi sebelum eksekusi).
2. Salin `tokens/tokens.css` ke dashboard Vite dan impor sekali di entry. Komponen hanya memakai `var(--nc-…)`, tidak menulis hex langsung.
3. Salin `logo/favicon.svg`, `logo/favicon.ico`, dan `logo/png/apple-touch-icon-180.png` ke folder publik dashboard dan situs Astro.
4. Jadikan `design-html/` acuan tampilan per layar, dan `DESIGN.md` acuan aturan. Bila berbeda, `DESIGN.md` yang dipakai. Untuk perilaku fitur, PRD yang dipakai.

Font: Outfit dan Inter (Google Fonts, SIL Open Font License). Semua judul, nama, dan angka di layar contoh adalah data contoh.
