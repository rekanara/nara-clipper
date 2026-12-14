# M0 — Baca PRD & audit boilerplate

Status: **dieksekusi** (asumsi dikonfirmasi 2026-12-11) · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Menyiapkan fondasi repositori Nara Clipper di atas boilerplate `govite-fullstack`, tanpa fitur produk. Rujukan:

- §1 Aturan kerja untuk agent (A, B, B2, C)
- §8.1 kriteria terima M0: struktur repo (server Go, dashboard Vite, paket Python `naraclipper`, `schema/recipe/` + pembangkit Pydantic/Go/TS), `docker compose` dasar, AGPL-3.0 + header berkas, `CONTRIBUTING.md`, `CLA.md` + bot CLA, video fixture kecil + set uji bahasa Indonesia awal, kerangka evaluasi (set emas kecil + skrip metrik 6.4), CI hijau (Go, Python, web, cek JSON Schema, cek lisensi dependensi)
- §8.4 larangan (lisensi dependensi, tidak ada model ML/aset berhak cipta di repo)
- §9 nama paket/perintah/image/repo, CLA ringan

## 2. Temuan dari boilerplate

| Area | Kondisi sekarang | Dampak ke M0 |
|---|---|---|
| Lisensi | `LICENSE` MIT (Rekanara) | Ganti ke AGPL-3.0 (asumsi A2) |
| Go module | `module govite`, ±200 berkas Go mengimpor `govite/...` | Rename atau tidak (A3) |
| Nama | README/AGENTS.md "govite-fullstack", `fe/package.json` `govite-fe` | Ganti branding ke Nara Clipper |
| Arsitektur BE | Fitur per `internal/<feature>` 4 lapis (`domain`/`application`/`infrastructure`/`interface/http`), wiring di `internal/server/wire.go`, sqlc + goose, RBAC lewat `rbac.Guarded`, policy di `internal/policy` + `make gen` ke `fe/packages/contracts` | Modul Nara Clipper (`source`, `jobs`, `recipe`, …) nanti mengikuti pola ini (M4+) |
| Storage | MinIO/S3 via `platform/storage`, sudah ada presigned GET | Cukup untuk M4; presigned PUT/multipart ditambah di M4 |
| Antrean/cleanup | Cleanup harian dengan advisory lock Postgres | Pola advisory lock dipakai ulang untuk penyapu (M4) |
| Multi-tenant | Tidak ada `tenant_id`/RLS | Ditambah di M4 (bukan M0), dicatat di `decisions.md` |
| i18n | Admin berteks Inggris tanpa i18n; BE punya `messageInd` | PRD minta ID+EN; ditangani M6, dicatat di `decisions.md` |
| FE | pnpm workspace, React 19, TanStack Router, Tailwind v4, shadcn di `@app/ui`, contracts zod | Token desain `tokens.css` masuk lewat `@theme` Tailwind v4, bukan `tailwind.preset.cjs` (v3) — dikerjakan M6 |
| Compose | Root `docker-compose.yml` hanya infra dev (postgres 5434/5436, redis, mailpit, MinIO) | M0 tidak mengubah; compose produksi (server+worker+dashboard) di M5/M7 (A6) |
| CI | `.github/workflows/ci.yml`: job `be` (lint, govulncheck, e2e, build), `fe` (audit, lint, typecheck, test, build), `e2e` Playwright; trigger push `main` + PR | Tambah job `engine`, `schema`, `licenses` |
| Python | Belum ada | Dibuat dari nol |
| Fitur boilerplate tak terpakai | Midtrans webhook, announcements, FCM push | Dibiarkan (aturan "jangan menulis ulang boilerplate") (A12) |

## 3. Asumsi

Status: menunggu / dikonfirmasi / ditolak.

| # | Asumsi | Status |
|---|---|---|
| A1 | **Struktur folder**: `be/` dan `fe/` tetap; tambah `engine/` (paket Python `naraclipper`, subpaket `core`, `worker`, `cli`), `schema/recipe/` (JSON Schema), `eval/` (skrip metrik + manifest set emas), `fixtures/` (video & audio uji kecil). | dikonfirmasi |
| A2 | **Lisensi**: seluruh repo jadi **AGPL-3.0-only** (bukan `-or-later`) supaya Rekanara tetap memegang kendali versi lisensi untuk lisensi komersial terpisah. Header `SPDX-License-Identifier: AGPL-3.0-only` + `Copyright (c) 2026 Rekanara Digital Labs` di semua berkas sumber (Go, TS/TSX, Python, SQL, shell); berkas generated dikecualikan. CI memeriksa header. | dikonfirmasi |
| A3 | ~~**Go module tetap `govite`** di M0 (rename menyentuh ±200 berkas tanpa manfaat fungsional). Rename ke `github.com/rekanara/nara-clipper/be` bisa dilakukan terpisah bila diinginkan.~~ Jawaban: rename sekarang ke `github.com/rekanara/nara-clipper/be` (D2). | ditolak |
| A4 | **Skema resep di M0 = kerangka v1**: JSON Schema draft 2020-12 berisi field top-level dari contoh PRD §5.2 dengan tipe dasar; validasi lengkap dan invarian 5.5 dikerjakan di M2. Pembangkit: `datamodel-code-generator` → Pydantic v2 (`engine/src/naraclipper/core/recipe/generated.py`), `go-jsonschema` → struct Go (`be/internal/recipe/domain/generated.go`), `json-schema-to-typescript` → `fe/packages/contracts/src/recipe.generated.ts`. Satu perintah `make schema` di root; CI gagal bila hasil bangkitan berbeda dari yang di-commit. | dikonfirmasi |
| A5 | **Tooling Python**: Python 3.12, `uv` + `pyproject.toml` (build backend `hatchling`), `ruff` (lint + format), `mypy --strict`, `pytest`. CLI memakai `argparse` stdlib (tanpa dependensi tambahan); di M0 hanya `naraclipper --version` dan `naraclipper doctor` kerangka (cek FFmpeg ≥ 6). | dikonfirmasi |
| A6 | **Compose**: root `docker-compose.yml` tetap infra dev saja di M0. `docker compose up` satu-mesin (server, worker CPU, PostgreSQL, MinIO, dashboard) dibuat di M5 setelah worker ada, dan dipoles di M7. | dikonfirmasi |
| A7 | **Video fixture**: dua jenis, total ≤ 2 MB di-commit. (a) Sintetis dari skrip FFmpeg `fixtures/make.sh` (testsrc, nada, potongan adegan, rotasi, VFR) untuk test probe/normalisasi/render. (b) Satu klip pendek ber-wajah dan ber-ucapan dari footage CC0/CC-BY, lisensinya dicatat di `fixtures/LICENSES.md`, untuk test wajah & transkrip. | dikonfirmasi |
| A8 | **Set uji bahasa Indonesia awal**: 20–30 klip audio pendek dari **Mozilla Common Voice Indonesia (CC0)** + transkrip rujukannya, ditambah daftar kasus normalisasi angka/singkatan ("25rb" → 25.000, "1,2jt" → 1.200.000) sebagai data uji. Klip campur bahasa yang lebih realistis disediakan tim belakangan. | dikonfirmasi |
| A9 | **Kerangka evaluasi**: `eval/` berisi skrip WER per bahasa (`jiwer`), selisih timestamp kata (median, p90), dan stub Precision@10 & "klip terpotong di tengah kalimat"; manifest set emas kecil (5 video) berisi URL + lisensi + checksum, video **tidak** di-commit, diunduh ke cache. Hasil ditulis ke `docs/eval/`. Di M0 skrip jalan pada data contoh; baseline WER sebenarnya diukur di M1. | dikonfirmasi |
| A10 | **CLA**: `CLA.md` (CLA ringan sesuai §9) + GitHub Action `contributor-assistant/github-action` yang menyimpan tanda tangan di branch `cla-signatures` repo ini. Butuh secret `PERSONAL_ACCESS_TOKEN` yang di-set admin repo. | dikonfirmasi |
| A11 | **Cek lisensi dependensi** di CI: Go `go-licenses`, Python `pip-licenses`, pnpm `license-checker-rseidelsohn`. Allowlist: MIT, BSD-2/3-Clause, Apache-2.0, ISC, MPL-2.0, LGPL-2.1+/3.0, GPL-3.0, AGPL-3.0, CC0-1.0, Unlicense, 0BSD, Python-2.0, BlueOak-1.0.0, Zlib. Dependensi di luar daftar menggagalkan CI kecuali dikecualikan eksplisit di berkas allowlist dengan alasan. | dikonfirmasi |
| A12 | **Fitur boilerplate yang tidak relevan** (Midtrans, announcements, FCM) dibiarkan apa adanya; tidak dihapus di M0. | dikonfirmasi |
| A13 | **Branding** di M0 hanya dokumen & nama paket: README root, `AGENTS.md` judul, `fe/package.json` name → `nara-clipper-fe`. Tema Nara Clipper (token mint, logo, favicon) di dashboard masuk M6. | dikonfirmasi |
| A14 | **CI trigger** tetap push ke `main` + PR; pekerjaan di `dev-zidanfath` masuk lewat PR ke `main`. | dikonfirmasi |

## 4. Langkah kerja

1. Catat keputusan yang dikonfirmasi + perbedaan PRD vs boilerplate (tenant/RLS, i18n, Tailwind v4, compose) di `docs/decisions.md`.
2. Lisensi: ganti `LICENSE` ke teks AGPL-3.0; skrip `scripts/spdx.sh` (tambah header + mode `--check`); jalankan sekali ke semua berkas sumber.
3. `CONTRIBUTING.md` (setup per lapisan, perintah verifikasi, aturan skema resep & lisensi), `CLA.md`, `SECURITY.md` kerangka, workflow `.github/workflows/cla.yml`.
4. `engine/`: `pyproject.toml`, `src/naraclipper/{__init__,core,worker,cli}`, `naraclipper --version`, `naraclipper doctor` (cek FFmpeg), test pytest, konfigurasi ruff & mypy.
5. `schema/recipe/v1.schema.json` + contoh valid/tidak valid di `schema/recipe/examples/`; `Makefile` root target `schema` yang menjalankan ketiga pembangkit; test validasi contoh di Python, Go, dan TS.
6. `fixtures/`: `make.sh`, fixture kecil, `LICENSES.md`; set uji Indonesia di `fixtures/id-testset/` (manifest + transkrip; audio diunduh skrip bila > batas ukuran).
7. `eval/`: skrip metrik + manifest set emas + `docs/eval/README.md`.
8. CI: job `engine` (uv sync, ruff, mypy, pytest), `schema` (regenerasi + `git diff --exit-code` + validasi contoh), `licenses` (tiga checker + cek SPDX). Pastikan semua job hijau di PR.
9. Branding minimal (A13), README root diganti ringkasan Nara Clipper + cara setup per lapisan.

## 5. Berkas/modul yang disentuh

- Baru: `engine/**`, `schema/recipe/**`, `eval/**`, `fixtures/**`, `Makefile` (root), `CONTRIBUTING.md`, `CLA.md`, `SECURITY.md`, `docs/decisions.md`, `.github/workflows/cla.yml`, `scripts/spdx.sh`, `scripts/check-licenses.sh`, `be/internal/recipe/domain/generated.go`, `fe/packages/contracts/src/recipe.generated.ts`
- Diubah: `LICENSE`, `README.md`, `AGENTS.md`, `CLAUDE.md`, `.github/workflows/ci.yml`, `fe/package.json`, `fe/packages/contracts/src/index.ts`, header SPDX di semua berkas sumber yang ada

## 6. Perubahan skema

- Database: **tidak ada** di M0.
- Resep: kerangka `schema_version: 1` (A4). Belum ada data tersimpan, jadi migrator belum dibutuhkan; mekanisme migrator (`core.recipe.migrate`) dibuat kosong di M2.

## 7. Test & kriteria terima

- `make schema` idempoten; CI gagal bila hasil bangkitan tidak sinkron.
- Contoh resep valid lolos dan contoh tidak valid ditolak di Python, Go, dan TS dengan jalur field.
- `uv run pytest`, `ruff check`, `mypy --strict` hijau; `naraclipper doctor` melaporkan FFmpeg ada/tidak dengan kode keluar sesuai.
- Skrip WER menghasilkan angka pada data contoh dan menulis ke `docs/eval/`.
- Cek SPDX dan cek lisensi dependensi hijau.
- Job CI lama (`be`, `fe`, `e2e`) tetap hijau.

## 8. Risiko

- **Relisensi MIT → AGPL**: aman karena seluruh kode milik Rekanara, tapi salinan lama yang sudah publik tetap MIT.
- **Dependensi berlisensi abu-abu** di ekosistem ML (misalnya model pyannote, Silero) muncul di M1; allowlist dan pemisahan "kode vs model" harus jelas sejak M0.
- **Pembangkit Go dari JSON Schema** kurang matang untuk `oneOf`/union; bila tidak memadai, struct Go ditulis tangan + test kesetaraan terhadap skema (akan diajukan sebagai asumsi baru).
- **Ukuran repo**: fixture video harus tetap kecil; yang besar lewat manifest + unduhan.
- **CLA bot** butuh PAT dari admin org; tanpa itu job CLA gagal di PR eksternal.

## 9. Catatan eksekusi

- Semua keputusan permanen dicatat di `docs/decisions.md` (D1–D12).
- **Belum lengkap**: klip ber-wajah & ber-ucapan (A7 bagian b), audio set uji Indonesia (A8), dan video set emas (A9). Common Voice sekarang diunduh lewat akun Mozilla Data Collective, dan mesin ini tidak punya TTS, jadi sumbernya perlu dipilih/diunduh tim. Strukturnya sudah ada (`fixtures/id-testset/manifest.json`, `eval/manifest.json`) dengan status `pending`.
- CI hijau baru terbukti setelah PR ke `main` (workflow hanya jalan di push `main` dan PR). Semua pemeriksaan sudah dijalankan lokal.
- Secret `PERSONAL_ACCESS_TOKEN` untuk bot CLA perlu dipasang admin repo.
