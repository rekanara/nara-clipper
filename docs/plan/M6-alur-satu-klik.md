# M6: Alur satu klik

Status: **asumsi dikonfirmasi 2026-12-13 (semua sesuai rekomendasi)** · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Pengguna bisa menjalankan alur Fase 1 lengkap dari dashboard:

1. unggah video atau tempel tautan YouTube, pakai pengaturan bawaan, tekan **Buat klip**;
2. lihat progres per tahap secara langsung (SSE, polling sebagai cadangan), bisa membatalkan;
3. buka halaman hasil: klip urut skor dengan pemutar, unduh MP4 per klip dan ZIP semua klip (MP4 + SRT + resep), ulangi klip yang gagal;
4. ulangi dengan pengaturan lain tanpa transkrip ulang, hapus proses, lihat riwayat;
5. semua dalam antarmuka ID + EN dan tema Nara Clipper (gelap bawaan, terang setara).

Rujukan:
- PRD §4.0 (alur satu klik), §4.6 (hasil & unduhan), §3 status `clip_runs` dan `run_clips`.
- PRD §6.5 Fase 1: proses sebagai satu kesatuan, progres langsung, pembatalan, ulangi, unduhan ZIP, siklus penyimpanan (ZIP 7 hari, hapus proses menghapus hasil), skala server (LISTEN/NOTIFY), berhenti rapi (SSE ditutup dengan sinyal sambung ulang).
- PRD §6.7 baris Proses: `GET /runs/:id/events`, `POST /runs/:id/rerun`, `DELETE /runs/:id`, `GET /runs/:id/clips`, `POST /run-clips/:id/retry`, `POST /runs/:id/bundle`.
- PRD §6.8 layout "Aplikasi clipper"; §8.3 test "Hasil sebagian", test ketahanan 6.5 "ZIP", "Ulangi", "Dua instance server", "Berhenti rapi".
- `docs/DESIGN.md` + layar `Main`, `Proses`, `Hasil`, `HP-Hasil`, `Riwayat`, `Worker`, `Pengaturan` (gelap dan terang).
- Keputusan tertunda: D8 (i18n di M6), D9 (token desain lewat `@theme` Tailwind v4).

## 2. Temuan di kode

- **Sudah ada (M4/M5):**
  - `POST /runs` (Idempotency-Key), `GET /runs`, `GET /runs/:id` (RunView + progres berbobot + URL unduh bertanda tangan per klip), `POST /runs/:id/cancel`.
  - Analisis dipakai ulang per sumber, jadi run kedua di sumber yang sama sudah tidak mentranskrip ulang.
  - Klaim job memfilter `kind` sesuai `capabilities.kinds` worker, sehingga kind baru `bundle.zip` aman untuk worker lama.
  - `fe/apps/admin/src/features/sources/upload.ts`: unggahan multipart yang bisa dilanjutkan (logika saja, belum ada UI).
  - Validasi tautan YouTube di `source/domain`.
  - Halaman Workers/Jobs gaya admin (M5).
- **Belum ada:**
  - UI clipper (form, progres, hasil, riwayat).
  - SSE, rerun, hapus run, retry klip, bundle ZIP.
  - i18n di dashboard: semua teks admin berbahasa Inggris, tanpa pustaka i18n.
  - Token `--nc-*` belum dipakai. `@app/ui/styles/globals.css` memetakan variabel shadcn dari `theme.css` milik app.
  - Font Outfit.
- **Boilerplate:**
  - Sesi memakai access token bearer di memori. `EventSource` tidak bisa mengirim header, jadi SSE perlu fetch-stream.
  - Belum ada tempat menyimpan preferensi pengguna (tema/bahasa) di akun.

## 3. Asumsi (perlu dikonfirmasi)

**A1. Struktur aplikasi.** Aplikasi clipper memakai shell admin yang sudah ada, dengan sidebar baru:
- enam item sesuai DESIGN §4.3: Buat klip, Proses, Hasil, Riwayat, Worker, Pengaturan;
- grup "Admin" yang bisa dilipat, untuk halaman boilerplate (pengguna, peran, audit, dll.) dan hanya tampil sesuai izin;
- `/` setelah masuk mengarah ke Buat klip.

Rute:
- `/app/new`: Buat klip.
- `/app/runs/$id`: satu halaman. Selama run berjalan, isinya tampilan Proses; setelah selesai, berganti ke tampilan Hasil.
- Item nav "Proses" membuka run aktif terakhir dan "Hasil" membuka run selesai terakhir. Bila belum ada, keduanya diarahkan ke Riwayat.
- `/app/runs`: Riwayat.
- `/app/workers`: Worker, kartu per worker + perintah pasang.
- `/app/settings`: Pengaturan clipper (model AI, bawaan klip, penyimpanan).

Halaman admin Workers/Jobs dari M5 tetap ada di grup Admin.

**A2. Tema.** Variabel shadcn di `theme.css` admin dipetakan ke token `--nc-*` (`docs/tokens/tokens.css` disalin ke `@app/ui`), lewat `@theme` Tailwind v4 sesuai D9. Hasilnya:
- seluruh dashboard, termasuk halaman boilerplate, ikut berwarna Nara;
- bawaan gelap, `data-theme="light"` untuk mode terang;
- Outfit ditambahkan lewat `@fontsource-variable/outfit` (OFL-1.1);
- radius kartu dan tombol mengikuti DESIGN §4.1.

Pilihan tema dan bahasa disimpan di `localStorage` (bawaan: ikut sistem atau browser), bukan per akun. Penyimpanan per akun menyusul di Fase 2 bersama profil. Ini menyimpang dari DESIGN §8 ("disimpan per akun") dan dicatat di decisions.

**A3. i18n.**
- Kamus bertipe buatan sendiri: `fe/apps/admin/src/i18n/{id,en}.ts`, `useT()`, format angka/tanggal/durasi lewat `Intl`. Tanpa pustaka baru.
- Kunci EN harus lengkap sama dengan ID; dicek `tsc` lewat tipe.
- Bahasa bawaan dari `navigator.language`: `id*` → ID, selain itu EN.
- Pesan galat API memakai `messageInd` bila bahasa ID.
- Cakupan M6: shell, Masuk, dan semua layar clipper diterjemahkan penuh. Halaman admin boilerplate (pengguna, peran, audit, pengumuman, webhook, API key, info sistem) tetap berbahasa Inggris dan diterjemahkan bertahap di M7. Ini dicatat sebagai penyimpangan dari D8.

**A4. Progres langsung (SSE).**
- `GET /runs/:id/events` mengirim event `run` berisi `RunView` lengkap (status, progres, tahap, klip) setiap ada perubahan, paling sering 1× per detik, plus komentar keepalive tiap 15 detik.
- Pemicu: setiap perubahan run/klip/job menulis `pg_notify('nara_run', run_id)` di tx yang sama.
- Setiap instance API punya satu koneksi `LISTEN` yang membagi event ke pelanggan SSE lokal. Dengan begitu event sampai ke klien di instance mana pun.
- Saat server mati, stream ditutup dengan `retry: 2000` agar klien menyambung ulang.
- Dashboard memakai `fetch` + `ReadableStream` dengan header Authorization (EventSource tidak bisa mengirim bearer), dan sambung ulang otomatis. Bila stream gagal 3× berturut-turut, dashboard beralih ke polling `GET /runs/:id` tiap 3 detik.
- Tahap aktif dan angka nyata (bagian transkrip ke-n dari N, klip ke-n dari N) ditambahkan ke `RunView` sebagai `stages[]`.

**A5. ZIP (`bundle.zip`).**
- `POST /runs/:id/bundle` menghitung `bundle_hash` = sha256 atas (id klip, kunci video, hash resep) dari semua klip `READY`. Bila ZIP dengan hash itu sudah ada, server membalas `200 {status: READY, url}`. Bila belum, server membuat job `bundle.zip` (dedup per hash) dan membalas `202 {status: PENDING}`; dashboard menunggu lewat SSE.
- Worker mengunduh MP4 + SRT tiap klip lewat URL bertanda tangan, menulis `clip-NN.mp4`, `clip-NN.srt` dan `clip-NN.recipe.json`, lalu mengunggah `bundle.zip` ke `renders/private/<tenant>/<run>/bundle-<hash>.zip`.
- Klip gagal tidak ikut. ZIP lama otomatis tidak dipakai saat ada klip berubah (diulang).
- ZIP dihapus penyapu setelah 7 hari atau saat run dihapus.

**A6. Ulangi klip gagal.** `POST /run-clips/:id/retry`:
- hanya untuk klip `FAILED`;
- klip kembali ke `PENDING`, dibuat job `render.final` baru, dan run kembali ke `RENDERING` lalu selesai lagi lewat `finishIfDone`;
- bila resep klip itu tidak valid (`RECIPE_INVALID`), retry ditolak `409`.

**A7. Ulangi dengan pengaturan lain.** `POST /runs/:id/rerun` (body = pengaturan baru, header `Idempotency-Key`) membuat run baru di sumber dan analisis yang sama.
- Durasi, jumlah atau bahasa berubah: job `moments.suggest` dijalankan lagi.
- Hanya rasio atau gaya caption yang berubah: `moments.suggest` dijalankan dengan input `candidates` dari run asal, sehingga mesin melewati pemilihan momen (tanpa LLM) dan hanya membangun ulang resep untuk rasio/gaya baru. Setelah itu render.
- Transkrip dan analisis tidak pernah diulang.

Resep tetap dibuat mesin, bukan ditambal server, karena crop reframe bergantung pada jejak wajah di analisis.

**A8. Hapus proses.** `DELETE /runs/:id`:
- run yang masih aktif dibatalkan dulu;
- baris `run_clip` dan `clip_run` dihapus, objek render dan ZIP dihapus dari storage;
- analisis dan sumber tetap ada;
- tercatat di audit.

Hasil yang tidak dipakai (satu klip) tidak dihapus terpisah di M6; cukup tidak diunduh.

**A9. Bawaan klip.** Settings mendapat `clipDefaults {clips, minMs, maxMs, aspect, style, language}`, diisi dari nilai PRD (10, 30–60 dtk, 9:16, `karaoke-tebal`, otomatis).
- `POST /runs` tanpa field memakai bawaan ini (sekarang memakai konstanta di domain).
- Form Buat klip memakai bawaan ini dan bisa diubah per proses.
- Pengaturan clipper (`/app/settings`) menyatukan: model AI (form `ai-providers` yang ada), bawaan klip, masa simpan, dan batas unggah/tautan.

**A10. Endpoint tambahan PRD.**
- `GET /runs/:id/clips` ditambahkan dengan isi sama seperti `clips` di RunView.
- `GET /sources/:id/moments` dan `GET /recipes/:id` tidak ditambahkan di M6, karena halaman hasil sudah menerima resep lewat klip; keduanya menyusul bila dibutuhkan editor Fase 2.
- Daftar run tetap memakai paginasi offset boilerplate, bukan cursor (keputusan boilerplate).

**A11. Pemutar & HP.**
- Pemutar memakai `<video>` native dengan URL bertanda tangan.
- Thumbnail memakai frame pertama video (`preload="metadata"`); belum ada gambar poster terpisah.
- Halaman hasil satu kolom di bawah ~900 px (layar `HP-Hasil`).

**A12. Test.**
- **Go e2e:** SSE (event datang setelah heartbeat, juga lewat instance kedua dengan LISTEN/NOTIFY), bundle (hash, reuse, invalidasi setelah retry klip), retry klip, rerun (tidak ada job transcribe/prepare baru; mode `candidates`), hapus run (objek storage terhapus), `clipDefaults`.
- **Engine pytest:** stage `bundle.zip` dan `moments.suggest` dengan `candidates`.
- **Vitest:** kelengkapan kamus, format angka/durasi ID/EN, parser SSE.
- **Playwright:** form Buat klip (unggah fixture kecil, kirim run, halaman run tampil dengan tahap), ganti bahasa dan tema, Riwayat. Proses klip sungguhan tidak dijalankan di Playwright.
- **`scripts/worker-e2e.sh`** diperluas: run → ZIP diunduh dan isinya dicek (mp4/srt/json per klip) → rerun dengan durasi 15–30 dtk dicek tanpa job transkrip baru → retry klip.

## 4. Langkah

1. **Migrasi `00005`:**
   - `clip_run.bundle_hash`, `bundle_key`, `bundle_at`;
   - `clip_run.parent_run_id` (rerun);
   - `jobs` kind baru `bundle.zip`;
   - trigger atau `pg_notify` di query yang mengubah run/klip/job.
2. **Server:**
   - `jobs/application`: `Bundle`, `RetryClip`, `Rerun`, `DeleteRun`, `stages` di RunView, input `candidates` di payload moments;
   - `jobs/infrastructure/events.go` (LISTEN + hub);
   - HTTP SSE;
   - OpenAPI, kode galat dan `messageInd`;
   - `clipDefaults` di settings;
   - penyapu ZIP 7 hari.
3. **Engine:**
   - `worker/stage.py`: `bundle.zip`;
   - `moments.suggest` dengan `candidates` (lewati pemilihan);
   - test.
4. **FE dasar:**
   - token `--nc-*` + Outfit di `@app/ui`, pemetaan shadcn, sakelar tema;
   - i18n (`useT`, kamus, `Intl`, pemilih bahasa);
   - shell + sidebar baru + Masuk diterjemahkan.
5. **FE layar:**
   - Buat klip (area unggah berarsir, tautan + centang izin, pengaturan, run terakhir);
   - Proses (persen besar, lima tahap, batal, kandidat momen);
   - Hasil (kartu klip, Unduh MP4, ZIP, ulangi klip, ulangi dengan pengaturan lain, hapus);
   - Riwayat (tabel + filter status);
   - Worker (kartu + perintah pasang);
   - Pengaturan clipper.
6. Test (A12), docs (decisions, plan §9, AGENTS.md), verifikasi penuh, commit dan push ke `dev-zidanfath`.

## 5. Berkas yang disentuh

- **BE:**
  - `internal/platform/postgres/{migrations/00005_runs_m6.sql,queries/jobs.sql,store/*}`;
  - `internal/jobs/**`;
  - `internal/settings/domain`;
  - `internal/source/application/sweeper.go`;
  - `internal/platform/{docs/openapi.json,httpx/envelope.go}`;
  - `internal/server/{wire.go,server.go,jobs_test.go,server_test.go}`.
- **Engine:** `worker/stage.py`, `core/moments/*` (jalur `candidates`), `tests/test_worker.py`.
- **FE:**
  - `packages/ui/src/styles/*` (token, font);
  - `packages/contracts/src/{jobs.ts,admin.ts}`;
  - `apps/admin/src/{i18n/**,features/clipper/**,features/shell/**,routes/app.*}`;
  - halaman Masuk;
  - `apps/e2e/tests/*`.
- **Script/docs:**
  - `scripts/worker_e2e.py`;
  - `docs/decisions.md`, plan ini, `AGENTS.md`;
  - `scripts/check-licenses.py` bila Outfit butuh entri.

## 6. Skema & resep

- Skema resep **tidak berubah**. `candidates` adalah input job, bukan bagian resep.
- Migrasi DB hanya menambah kolom (aman untuk rollback ke N−1, yang mengabaikan kolom baru).

## 7. Risiko

- **Koneksi SSE:** stream yang lama terbuka menahan koneksi. Hub per instance memakai satu koneksi `LISTEN` saja, bukan satu per klien. Di belakang proxy, buffering harus dimatikan (`X-Accel-Buffering: no`).
- **Tema global:** halaman boilerplate bisa terlihat janggal dengan radius besar. Radius besar hanya dipakai komponen clipper; komponen shadcn memakai skala yang dekat dengan DESIGN.
- **Ukuran pekerjaan FE:** ini milestone UI terbesar. Bila waktunya mepet, layar Pengaturan clipper bisa sementara menautkan ke halaman Settings/AI provider yang ada.

## 8. Konfirmasi

2026-12-13, lewat picker di chat:
- A3: clipper + shell dulu, kamus sendiri.
- A2: tema global + localStorage.
- A7: pakai kandidat lama.
- Lainnya: konfirmasi semua.

## 9. Catatan eksekusi

2026-12-13.

- **Server:**
  - Migrasi `00005`: `parent_run_id`, kolom bundle, trigger `nara_run_notify`.
  - `jobs/infrastructure.Hub` (satu `LISTEN` per instance), SSE `GET /runs/:id/events`.
  - Endpoint baru: `GET /runs/:id/clips`, `POST /runs/:id/rerun`, `DELETE /runs/:id`, `POST /runs/:id/bundle`, `POST /run-clips/:id/retry`.
  - `GET /runs?status=` mengembalikan ringkasan (nama sumber, durasi, jumlah klip); `RunView.stages`/`bundle`.
  - `clipDefaults` di Settings dan `/settings/public`; job kind `bundle.zip`; reaper menghapus ZIP berumur 7 hari.
- **Engine:** stage `bundle.zip`; `moments.suggest` dengan `candidates` melewati pemilihan momen.
- **Dashboard:**
  - Token `--nc-*` + Outfit secara global, tema gelap/terang (localStorage), i18n ID/EN (kamus bertipe, `Intl`).
  - Shell baru: enam menu clipper + grup Admin.
  - Layar Buat klip, Proses/Hasil (`/app/runs/$id`), Riwayat, Worker, Pengaturan; klien SSE fetch-stream dengan polling sebagai cadangan.
- **Bukti:**
  - Go: `TestRunResults`. Mencakup SSE (termasuk instance kedua lewat NOTIFY), ZIP (dedup, payload, READY), filter riwayat, retry klip (juga penolakan `RECIPE_INVALID`), rerun dengan kandidat (tanpa LLM) dan dengan durasi baru (tanpa analisis ulang), hapus (objek storage hilang, `RUN_ACTIVE`), bawaan Settings, `/settings/public`. Suite penuh lulus dengan `-race`.
  - Engine: `test_bundle_zips_clips_and_recipes`, `test_suggest_with_candidates_skips_selection`.
  - Worker nyata (`scripts/worker-e2e.sh`): klip 1080x1920; isi ZIP `clip-01.{mp4,srt,recipe.json}`; rerun 1:1 menghasilkan klip 1080x1080 dengan momen yang sama; rerun 15–30 dtk; jumlah job analisis tetap 3/3; worker exit 0.
  - Vitest (parser SSE, pemetaan status, kamus) dan Playwright 5/5.
- **Penyimpangan:** D39–D43. Tema dan bahasa disimpan di localStorage (A2). Halaman admin boilerplate tetap berbahasa Inggris sampai M7 (A3).
- **Ditunda:**
  - AI provider hanya ditautkan dari Pengaturan clipper, belum ditanam;
  - penyapu artefak yatim (M7);
  - retry dan rerun belum melewati penerimaan antrean adil;
  - nama image worker publik untuk perintah pasang (M7).
