# M7: Rilis v1.0

Status: **asumsi dikonfirmasi 2026-12-13 (semua sesuai rekomendasi)** · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Nara Clipper v1.0 bisa dipasang orang lain tanpa bantuan kami:

1. situs proyek (Astro) berisi dokumentasi pasang (CLI, satu mesin, server + worker), referensi skema resep, dan panduan kontribusi;
2. image publik (server, web, worker CPU, worker CUDA) yang ditandatangani, lengkap dengan SBOM;
3. backup/restore database yang teruji, dan backup otomatis sebelum migrasi;
4. pemeriksaan keamanan atas token, URL bertanda tangan, dan sandbox unduhan, dengan temuan yang diperbaiki;
5. skenario E2E Fase 1 lulus di CI dengan worker CPU dan fixture pendek;
6. catatan rilis + tag `v1.0.0`.

Rujukan:
- PRD §8.1 baris M7; §1 tabel deployment (Situs proyek: Astro, M7).
- PRD "Operasional & pemeliharaan (Fase 1)": Distribusi, Backup & restore (restore hanya Super Admin), Update (semver), Keamanan rilis (SECURITY.md, pemindaian dependensi + image, SBOM + cosign), Upgrade aman (backup otomatis sebelum migrasi, expand → contract), Rahasia & konfigurasi.
- PRD §6.7 paragraf keamanan: URL unggah 15 menit, URL unduh worker 60 menit, token worker hanya di `/worker/*`, sandbox unduhan dengan batas ukuran dan waktu.
- PRD §8.2 skenario Fase 1 dan §8.3 baris "E2E Fase 1" (lulus di CI dengan worker CPU dan fixture pendek), "Transfer berkas", "Offline".

## 2. Temuan di kode

- **Sudah ada:**
  - `SECURITY.md` (kanal laporan GitHub; isinya masih "belum ada rilis").
  - `README.md`, `CONTRIBUTING.md`, `CLA.md`.
  - CI `.github/workflows/ci.yml` dengan job `be`, `fe`, `engine` (build image CPU tanpa push), `repo` (schema-check, SPDX, lisensi), dan `e2e` (Playwright). `govulncheck` sudah ada di `make lint`.
  - `docker-compose.prod.yml` berisi postgres, redis, api, migrate (profil tools), web (nginx 8080), dan worker (`build: engine`, profil worker). Semua image di-*build* lokal, tidak di-*pull*. MinIO belum ada; S3 diisi lewat `be/.env.production`.
  - Dockerfile tersedia untuk `be`, `fe/apps/admin`, `engine` (CPU), dan `engine/Dockerfile.cuda`.
  - `scripts/worker-e2e.sh` menjalankan API + worker sungguhan, tetapi hanya secara lokal, belum di CI.
  - Sandbox unduhan yt-dlp: batas durasi, ukuran (`--max-filesize` + cek ulang), waktu (6 jam), tolak playlist/live.
  - Belum ada tag git; versi API diisi lewat build arg `VERSION`.
- **Belum ada:**
  - situs Astro;
  - workflow rilis (push image, SBOM, cosign, pemindaian image);
  - skrip backup/restore, dan backup sebelum migrasi;
  - catatan rilis / CHANGELOG;
  - E2E worker di CI.
- **Selisih dengan PRD:**
  - URL bertanda tangan untuk worker berumur 2 jam (`jobs/application/worker.go` `urlTTL`), padahal PRD menyebut 60 menit. Dipilih 2 jam supaya URL tidak kedaluwarsa sebelum sewa job habis; lihat A5.
- **Bawaan dari M5/M6:**
  - penyapu artefak yatim;
  - halaman admin boilerplate masih berbahasa Inggris;
  - nama image publik untuk perintah pasang worker;
  - form provider AI belum ditanam di Pengaturan clipper;
  - antrean adil untuk retry/rerun.

## 3. Asumsi (perlu dikonfirmasi)

**A1. Situs proyek.** App Astro baru di `fe/apps/site` (paket `site`) dengan Starlight sebagai tema dokumentasi. Isinya:
- beranda proyek berwarna Nara, memakai token `--nc-*` dan logo;
- halaman docs: Mulai cepat, Pasang CLI, Satu mesin (`docker compose`), Server + worker GPU terpisah (tanpa IP publik), Konfigurasi (env), Backup & restore, Upgrade, Referensi skema resep (dibuat otomatis dari `schema/recipe/*.json` saat build), Kontribusi (mengambil `CONTRIBUTING.md`), Keamanan;
- bahasa: dokumen berbahasa Inggris dulu karena audiens open source global, beranda ID + EN. Terjemahan penuh dokumen ke ID ditunda.
- Deploy: build statis. Tempat hosting (GitHub Pages atau lainnya) ditentukan nanti; M7 hanya menyediakan artefak `dist/` dan job CI build. Workflow Pages siap tetapi nonaktif sampai repo publik.

**A2. Image publik & registry.**
- Image di GHCR:
  - `ghcr.io/rekanara/nara-clipper-server` (API + migrate + seed);
  - `ghcr.io/rekanara/nara-clipper-web` (nginx + admin);
  - `ghcr.io/rekanara/nara-clipper-worker` (CPU);
  - `ghcr.io/rekanara/nara-clipper-worker:<v>-cuda`.
- Workflow `release.yml` dipicu tag `v*.*.*`:
  - build multi-arch, yaitu amd64 + arm64 untuk server/web/worker CPU dan amd64 saja untuk CUDA;
  - push;
  - SBOM (syft, SPDX JSON) dilampirkan ke GitHub Release dan sebagai attestation;
  - tanda tangan cosign keyless (OIDC GitHub);
  - pemindaian Trivy yang gagal bila ada temuan HIGH/CRITICAL yang bisa diperbaiki;
  - GitHub Release dibuat dari `CHANGELOG.md`.
- Tag `latest` hanya untuk rilis stabil.
- `docker-compose.prod.yml` beralih ke `image:` (dengan `build:` tetap ada sebagai cadangan). Perintah pasang worker di dashboard memakai nama image ini.

**A3. Pemindaian di CI biasa.** Job `security` baru di `ci.yml` yang berjalan per PR:
- `govulncheck` (sudah ada di `make lint`);
- `pnpm audit --prod --audit-level high`;
- `pip-audit` untuk engine (lewat `uv export`);
- Trivy fs (dependensi + misconfig Dockerfile).

Semuanya gagal bila ada HIGH/CRITICAL. Dependabot diaktifkan untuk gomod, npm, pip, docker, dan github-actions (mingguan).

**A4. Backup & restore.**
- Subcommand server baru:
  - `api backup --out FILE`: `pg_dump` format custom, ditambah berkas meta (versi app, versi migrasi goose, waktu).
  - `api restore --in FILE --confirm`: memeriksa versi migrasi lalu `pg_restore --clean`. Restore hanya lewat CLI di mesin server; siapa pun yang punya akses shell ke server dianggap setara Super Admin. Tidak ada restore lewat dashboard.
- Image server membawa `postgresql-client`.
- Backup otomatis sebelum migrasi: `api migrate` menjalankan backup ke `BACKUP_DIR` (bawaan `/backups`, volume compose) bila ada migrasi yang belum diterapkan, dan menyimpan 5 berkas terakhir. Flag `--no-backup` mematikannya.
- Backup terjadwal: service `backup` di compose (profil `tools`) dengan contoh cron di dokumentasi. Penjadwal di dalam server tidak dibuat.
- Penyimpanan S3: dokumentasi menyarankan versioning bucket. Kami tidak membackup objek.
- Test: e2e Go `backup → ubah data → restore → data kembali`, ditambah skrip `scripts/backup-restore-test.sh` yang dijalankan di CI.

**A5. Pemeriksaan keamanan.** Review terstruktur yang dicatat di `docs/security-review-v1.md` (temuan, keputusan, perbaikan). Cakupannya:
- **Token:** token worker hanya di `/worker/*` dan token pengguna tidak berlaku di sana. Ditambah test untuk hash at rest, rotasi/cabut, rate limit, cookie refresh (`HttpOnly`, `Secure`, `SameSite`), JWT exp, dan 2FA.
- **URL bertanda tangan:**
  - unggah 15 menit (sudah);
  - unduh pengguna diperiksa TTL-nya;
  - URL worker turun dari 2 jam ke 60 menit sesuai PRD, sementara URL baru diterbitkan ulang di heartbeat/klaim bila sewa diperpanjang. Bila itu terlalu rumit, alternatifnya tetap 2 jam dan selisihnya dicatat di decisions.
  - Key terikat tenant dan job.
- **Sandbox unduhan:**
  - container worker berjalan sebagai non-root, `read_only` root FS + tmpfs/volume kerja, `cap_drop: ALL`, `no-new-privileges`, batas memori/CPU di contoh compose;
  - yt-dlp dipanggil tanpa shell dan dengan `--`;
  - URL non-HTTP(S) dan host privat (SSRF) ditolak di server sebelum job dibuat.
- **Lainnya:** header keamanan nginx, CORS, ukuran body, dan validasi config saat start (wajib-kosong = menolak jalan, dicek ulang).
- Dijalankan juga skill `/security-review` atas diff Fase 1. Semua temuan HIGH diperbaiki di M7; MEDIUM ke bawah boleh dicatat sebagai issue.

**A6. E2E Fase 1 di CI.** Job `e2e-worker` baru di `ci.yml`:
- postgres + MinIO sebagai services;
- image worker CPU di-*build* di job yang sama;
- `scripts/worker-e2e.sh` dengan fixture pendek (≈60–90 dtk, berbahasa Indonesia, dibuat dari aset berlisensi bebas yang sudah ada di repo atau dihasilkan TTS + kartu warna bila belum ada), memakai model `tiny`.

Skenario yang dibuktikan:
- unggah → Buat klip;
- progres;
- klip 9:16 + SRT;
- ZIP;
- rerun 15–30 dtk tanpa transkrip ulang;
- worker dimatikan di tengah render lalu dinyalakan lagi (skrip ditambah langkah kill/restart).

Jalur CLI: `naraclipper auto` tanpa `--llm` dengan `HF_HUB_OFFLINE=1` + model dari cache, dalam job yang sama.

Jalur YouTube tidak diuji di CI karena bergantung pada jaringan dan ToS. Dashboard dan Playwright tetap mencakup form tautan. Skenario 90 menit + 10 klip + GPU terpisah dijalankan manual sekali sebelum tag, dan hasilnya dicatat di §9.

**A7. Versi & rilis.**
- Semver. Versi tunggal untuk server, engine, dan web, disimpan di berkas `VERSION` di root. `make version-check` memastikan `engine/pyproject.toml`, `fe/apps/admin/package.json`, dan build arg sama.
- Engine juga dipublikasikan ke PyPI? **Tidak di M7**: pasang CLI lewat `uv tool install git+https://…@v1.0.0` atau image. PyPI ditunda.
- `CHANGELOG.md` format Keep a Changelog. Catatan rilis v1.0.0 merangkum M0–M7.
- SECURITY.md diperbarui ("didukung: rilis terbaru + satu minor sebelumnya").
- **Tag `v1.0.0` tidak dibuat di M7 tanpa izin.** Semua kesiapan rilis dikerjakan di `dev-zidanfath`. Tag dan merge ke `main` menunggu perintah eksplisit karena masih berlaku "jangan ke main dulu". Workflow rilis diuji lewat `workflow_dispatch` dalam mode dry-run (build + SBOM + scan, tanpa push/sign).

**A8. Contoh compose produksi.**
- MinIO ditambahkan sebagai service opsional (profil `storage`) beserta pembuatan bucket otomatis, supaya `docker compose up` di satu mesin benar-benar lengkap.
- `.env.example` produksi dengan nilai wajib ditandai.
- Satu perintah mulai cepat: `cp .env.example .env && docker compose --profile storage --profile worker up -d`, lalu wizard setup (M4).

**A9. Bawaan M5/M6 yang ikut M7.**
- Diambil:
  - **(a)** nama image publik di perintah pasang worker;
  - **(b)** penyapu artefak yatim, yaitu objek di storage tanpa baris DB yang lebih tua dari 24 jam, dijalankan dari `Tick` yang sudah ada.
- Ditunda ke Fase 2:
  - **(c)** terjemahan halaman admin boilerplate;
  - **(d)** form provider AI di Pengaturan clipper (sudah bisa lewat halaman admin);
  - **(e)** antrean adil untuk retry/rerun.

**A10. Test.**
- Go:
  - e2e backup/restore;
  - test token worker vs endpoint pengguna (sudah ada, diperiksa ulang);
  - test SSRF tautan;
  - test TTL URL;
  - test penyapu yatim.
- CI: job `security`, `e2e-worker`, `site` (build Astro + cek tautan), `release` dry-run.
- Engine: test yang ada ditambah langkah kill/restart di worker e2e.
- Verifikasi penuh seperti M6, ditambah build situs.

## 4. Langkah

1. Berkas `VERSION`, `make version-check`, `CHANGELOG.md`, pembaruan SECURITY.md.
2. Backup/restore: subcommand, `postgresql-client` di image, backup sebelum migrasi, e2e test, skrip CI.
3. Pemeriksaan keamanan: review, perbaikan (TTL URL worker, SSRF, hardening container worker), `docs/security-review-v1.md`.
4. Penyapu artefak yatim.
5. Compose produksi: image GHCR, MinIO opsional, hardening, `.env.example`.
6. CI: job `security`, Dependabot, `e2e-worker` (fixture + kill/restart + CLI offline).
7. `release.yml` (multi-arch, SBOM, cosign, Trivy, GitHub Release) + dry-run.
8. Situs Astro `fe/apps/site`: beranda, docs, referensi skema otomatis, job CI build.
9. Perintah pasang worker memakai image publik.
10. Docs: decisions, AGENTS.md, README (tautan situs dan mulai cepat), plan §9.
11. Verifikasi penuh, commit, push ke `dev-zidanfath`.

## 5. Berkas yang disentuh

- Baru:
  - `VERSION`, `CHANGELOG.md`;
  - `.github/workflows/release.yml`, `.github/dependabot.yml`;
  - `fe/apps/site/**`;
  - `be/cmd/api` (subcommand backup/restore), `be/internal/platform/postgres/backup.go`;
  - `scripts/backup-restore-test.sh`;
  - `docs/security-review-v1.md`;
  - fixture e2e.
- Diubah:
  - `SECURITY.md`, `README.md`;
  - `.github/workflows/ci.yml`;
  - `docker-compose.prod.yml`, `be/Dockerfile`, `engine/Dockerfile*`;
  - `be/internal/jobs/application/worker.go` (TTL / terbit ulang URL);
  - `be/internal/source` (SSRF);
  - `jobs` `Tick` (penyapu yatim);
  - FE `workers-page` (perintah pasang);
  - `scripts/worker_e2e.py` (kill/restart);
  - `docs/decisions.md`, `AGENTS.md`.

## 6. Skema & resep

Skema resep tidak berubah. Kemungkinan tidak ada migrasi DB; bila penyapu yatim butuh indeks, akan dibuat migrasi expand-only.

## 7. Risiko

- **Ukuran image CUDA (>5 GB) dan build multi-arch yang lambat di runner gratis.** Mitigasi: CUDA hanya amd64 dan dibangun hanya saat tag.
- **Trivy menemukan CVE di base image yang belum ada perbaikannya.** Mitigasi: gagal hanya bila ada perbaikan (`--ignore-unfixed`); `.trivyignore` dengan alasan.
- **Waktu job E2E worker di CI.** Transkrip model tiny + render bisa memakan 5–10 menit; diberi batas waktu 30 menit.
- **Fixture berbahasa Indonesia berlisensi bebas** harus kecil dan jelas asal-usulnya, dicatat di `docs/eval` / NOTICE.
- **cosign/GHCR butuh repo publik atau izin paket.** Dry-run membuktikan langkah build/SBOM/scan; sign + push baru terbukti saat tag pertama.

## 8. Konfirmasi

Dikonfirmasi 2026-12-13 lewat picker:
- A1: Starlight, docs EN, beranda ID+EN, Pages nonaktif sampai repo publik.
- A4: CLI `backup`/`restore --confirm` + backup otomatis sebelum migrate (simpan 5), jadwal via cron.
- A5: URL worker 60 menit + terbit ulang lewat heartbeat; SSRF guard; hardening container worker.
- A2, A3, A6–A10: sesuai rekomendasi. Tag `v1.0.0` dan merge ke `main` menunggu izin eksplisit.

## 9. Catatan eksekusi

Dikerjakan 2026-12-13 di `dev-zidanfath`. Tag `v1.0.0` dan merge ke `main` belum dibuat (menunggu izin).

- **Backup/restore (D44):**
  - `api backup|restore` dan backup otomatis sebelum `migrate`.
  - Image server pindah ke Alpine + klien pg17, dengan `apk upgrade` dan cross-compile untuk arm64.
  - Bukti: `TestBackupRestore` (Go, PG16), lalu `scripts/backup-restore-test.sh` dengan image sungguhan: PASS, restore ditolak tanpa `--confirm`.
- **Keamanan:** detail di `docs/security-review-v1.md`.
  - Diperbaiki:
    - HIGH: X-Forwarded-For yang bisa dipalsukan;
    - MEDIUM: batas percobaan TOTP (ada test);
    - MEDIUM: CSP untuk origin storage (dirender dari `STORAGE_ORIGIN`);
    - URL worker 60 menit (D45).
  - SSRF sudah tertutup sejak M4. Temuan LOW dicatat sebagai diterima atau ditunda.
- **Penyapu artefak yatim (D46):** `TestSweeper` diperluas.
- **Versi (D47):** `VERSION` 1.0.0, `make version-check`, `EngineLine` naik ke 1.0. Analisis dari engine 0.1 tidak dipakai ulang.
- **CI:**
  - job `security`: govulncheck, pnpm audit, pip-audit, Trivy fs;
  - job `images`: build 3 image, Trivy, backup-restore test;
  - job `e2e-worker` dan `site`.
- **Rilis:** `release.yml` (multi-arch, SBOM, cosign, Trivy, GitHub Release dari CHANGELOG, dry-run bawaan), `pages.yml` (manual saja), Dependabot.
- **Compose produksi:**
  - image GHCR, MinIO dengan profil `storage` + init bucket, service `backup`;
  - worker diperketat: read-only, `cap_drop`, non-root;
  - web pakai nginx-unprivileged (8080);
  - `.env.example` di root.
- **Situs:** `fe/apps/site` dengan Starlight (D48), 13 halaman, termasuk referensi skema resep.

Verifikasi:
- **Go:** lint, govulncheck bersih, semua test `-race` (PG16 + MinIO).
- **Engine:** ruff, mypy, pytest 133.
- **FE:** lint, typecheck, test (contracts 15, admin 22), build, build situs.
- **Playwright:** 5/5.
- **Repo:** spdx, lisensi, version-check, actionlint.
- **Pemindaian image:** Trivy server/web/worker tanpa HIGH/CRITICAL yang bisa diperbaiki.
- **Worker e2e nyata (image CPU 1.0.0, diperketat):**
  - ZIP;
  - rerun 1:1 dan 15–30 dtk tanpa analisis ulang (3/3);
  - worker dibunuh lalu dinyalakan lagi, job SUCCEEDED pada percobaan ke-2;
  - CLI offline menghasilkan 1 klip;
  - hasil: PASS.

Batasan yang diketahui:
- Fixture e2e 6 detik tanpa ucapan. Repo tidak memuat video Indonesia berlisensi bebas. Akibatnya:
  - kill terjadi saat job CLAIMED, belum benar-benar di tengah render;
  - skenario 90 menit + 10 klip + worker GPU terpisah masih harus dijalankan manual sebelum tag.
- Worker yang di-restart menunggu sewa lamanya habis (`WORKER_BUSY`, ±100 dtk) sebelum bisa klaim lagi. Hasilnya tetap benar. Pelepasan job saat register ulang ditunda karena terbentur RLS untuk worker bersama.
- Push ke GHCR, cosign, dan attestation baru terbukti pada tag pertama. Build multi-arch dan CUDA belum dijalankan lokal.

