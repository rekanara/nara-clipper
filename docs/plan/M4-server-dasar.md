# M4: Server dasar

Status: **asumsi dikonfirmasi 2026-12-11 (semua sesuai rekomendasi)** · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Server Go siap menerima sumber video tanpa pernah meneruskan byte video:

- satu workspace dengan `tenant_id` + RLS;
- sesi unggah multipart yang bisa dilanjutkan, langsung ke penyimpanan;
- sumber dari unggahan atau tautan YouTube (dengan konfirmasi izin + audit), deduplikasi, masa simpan, dan penyapu penyimpanan;
- pengaturan provider AI;
- wizard pemasangan pertama + `naraclipper doctor` yang lebih lengkap;
- Masuk dengan Google (OIDC) opsional;
- OpenAPI + client TypeScript.

Rujukan: §2 (peran Fase 1), §3 status `sources`, §4.1, §4.18 + feature flags, §5.3 `Source`, §5.4 (`ai_providers`, `upload_sessions`, `audit_logs`), §5.5 invarian 13, 14, 18, §6.1 modul `source` / `ai` / `platform`, §6.5 Fase 1 (Unggahan, Tautan sumber, Siklus penyimpanan, Pemasangan pertama, Masuk & data, Skala server, Batas & keamanan web), §6.7 (Unggahan, Sumber, pengaturan), §8.1 M4, §8.3 (Hak konten, Transfer berkas, Isolasi tenant Fase 1).

Di luar M4: tabel `jobs`, worker, dan tugas unduh YouTube (M5). Sumber dari tautan tetap `DOWNLOADING` sampai worker ada. Proses klip, SSE, ZIP, dan halaman unggah (M6). Token pribadi `/tokens` (M6, bersama alur CLI ke server).

## 2. Temuan boilerplate

| Area | Kondisi | Dampak |
|---|---|---|
| Tenant | Tidak ada; tabel `user`, `role`, `audit_log`, `app_setting`, dll. global | Tabel baru Nara Clipper membawa `tenant_id` + RLS; identitas tetap global (A2) |
| DB user | Compose memakai `app`, superuser pemilik tabel. **Superuser selalu melewati RLS**, juga dengan `FORCE` | Perlu peran runtime non-superuser (A1) |
| Transaksi | `postgres.DB.Do` + `Q(ctx)` (sqlc), tx dibawa di ctx | Pengaturan `app.tenant_id` dipasang di awal tx |
| Storage | minio-go, kunci `{fitur}/{public\|private}/…`, `SignedURL` GET, nil-safe | Tambah fitur `sources` (private), multipart presign (`Core`) |
| Settings | Satu dokumen `app_setting` (+ zod di contracts) | Masa simpan + feature flag ditambahkan ke dokumen ini |
| Audit | `kernel.Auditor.Record(...)` | Konfirmasi izin tautan dicatat di sini |
| Crypto | AES-GCM dengan `REFRESH_TOKEN_PEPPER` untuk 2FA | Kunci provider AI memakai kunci aplikasi tersendiri yang bisa dirotasi (A8) |
| Super Admin | Di-seed dari env `SUPER_ADMIN_*` | Wizard hanya dipakai bila belum ada pengguna (A9) |
| OpenAPI & TS | `openapi.json` ditulis tangan + test cakupan rute; kontrak TS = skema zod tulisan tangan di `@app/contracts`, client per fitur di `apps/admin/src/features` | A10 |
| CI | Job Go memakai `postgres_test`; belum ada MinIO | Tambah service MinIO di CI untuk test unggahan |

## 3. Asumsi

| # | Asumsi | Status |
|---|---|---|
| A1 | **RLS ditegakkan lewat peran runtime non-superuser.**<br>• Migrasi membuat peran `nara_app` (NOLOGIN), memberi hak DML ke semua tabel + default privileges, dan `GRANT nara_app TO current_user`.<br>• Pool pgx server menjalankan `SET ROLE nara_app` di `AfterConnect`. Migrasi dan seed tetap jalan sebagai pemilik.<br>• Policy: `tenant_id = current_setting('app.tenant_id')::uuid`. Tanpa konteks tenant, query **gagal** (sesuai test 8.3). | ✅ dikonfirmasi |
| A2 | **Cakupan tenant.**<br>• Tabel baru Nara Clipper (`source`, `upload_session`, `ai_provider`, dan semua tabel M5–M6) punya `tenant_id` + RLS.<br>• Tabel identitas dan instalasi boilerplate (`user`, `role`, token, `app_setting`, `audit_log`, …) tetap global, karena satu akun boleh di banyak workspace (PRD §2). `audit_log` mendapat kolom `tenant_id` nullable.<br>• Workspace bawaan dibuat migrasi dengan UUID tetap. Semua pengguna Fase 1 bekerja di workspace itu (middleware memasang tenant ke ctx). | ✅ dikonfirmasi |
| A3 | **Konteks sistem.**<br>• Penyapu dan (nanti) antrean worker berjalan per tenant: daftar workspace dibaca dari tabel `workspace` (global), lalu tiap workspace diproses dengan konteks tenant-nya.<br>• Tidak ada jalan pintas yang mematikan RLS.<br>• Penyapu dan penjadwal memakai `pg_try_advisory_lock` supaya hanya satu instance server yang menjalankannya. | ✅ dikonfirmasi |
| A4 | **Unggahan multipart.**<br>• `POST /uploads {filename, size, sha256}` membuat multipart S3 langsung di kunci sumber akhir. Bagian 16 MB, maks 10 GB (bisa diatur), sesi kedaluwarsa 24 jam.<br>• `POST /uploads/:id/parts/:n/url {sha256}` memberi URL PUT presigned (15 menit) yang mewajibkan header `x-amz-checksum-sha256` bagian itu.<br>• `GET /uploads/:id` mengembalikan bagian yang sudah ada di S3 (untuk melanjutkan).<br>• `POST /uploads/:id/complete` menyusun bagian dari `ListObjectParts`; ukuran total harus sama.<br>• `DELETE` = abort.<br>• Hash keseluruhan dari klien dicatat; verifikasi isi dilakukan worker saat `media.prepare` (M5), karena server tidak pernah membaca byte video. | ✅ dikonfirmasi |
| A5 | **Sumber.**<br>• `POST /sources {upload_id}`: deduplikasi per workspace berdasarkan sha256. Bila sumber `READY`/`ANALYZED` dengan hash sama sudah ada, sumber itu dikembalikan dan objek baru dihapus.<br>• `POST /sources/from-url {url, rights_confirmed: true}`: hanya `https` ke `youtube.com`, `www.`/`m.`/`music.youtube.com`, `youtu.be`, dengan ID video valid. Tanpa `rights_confirmed` → 422 dan tidak ada yang dibuat. Konfirmasi dicatat di audit (URL, waktu, pengguna, IP).<br>• Dedup tautan berdasarkan ID video. Status `DOWNLOADING` sampai M5.<br>• Satu unduhan berjalan per pengguna. | ✅ dikonfirmasi |
| A6 | **Feature flag & masa simpan** di dokumen pengaturan instalasi: `features.urlDownload` (on), `features.llmMoments` (on), `sourceRetentionDays` 30, `resultRetentionDays` 90, `uploadMaxBytes` 10 GB.<br>• Flag tingkat workspace menyusul di Fase 2.<br>• `urlDownload` off → `/sources/from-url` 403. | ✅ dikonfirmasi |
| A7 | **Penyapu** (tiap 15 menit, advisory lock):<br>• abort sesi unggah kedaluwarsa dan multipart S3 yatim di bawah `sources/`;<br>• sumber melewati `expires_at` → objek dihapus, status `ARCHIVED` (baris tetap ada);<br>• objek di `sources/` tanpa baris DB yang berumur > 24 jam dihapus.<br>Pemakaian penyimpanan (jumlah ukuran di DB) tampil di info sistem; peringatan bila > 80% dari `STORAGE_QUOTA_GB` (opsional). Hasil render dan ZIP ikut disapu mulai M5–M6. | ✅ dikonfirmasi |
| A8 | **Provider AI per workspace** (`ai_provider`): protokol `openai`/`claude`, base URL, kunci API, model per tugas (`moments`, `transcribe`).<br>• Kunci dienkripsi AES-GCM dengan `APP_ENCRYPTION_KEYS` (daftar `id:base64`, yang pertama aktif, yang lama tetap bisa mendekripsi, untuk rotasi). API hanya mengembalikan 4 karakter terakhir.<br>• `GET/PUT /ai-providers` dengan permission `workspace.settings`.<br>• Kunci diteruskan ke worker di payload tugas (M5) lewat HTTPS. | ✅ dikonfirmasi |
| A9 | **Pemasangan pertama.**<br>• `GET /setup` memberi status: perlu Super Admin? DB, penyimpanan (tulis/baca/hapus objek uji), worker (belum ada → "belum ada worker", M5).<br>• `POST /setup` membuat Super Admin **hanya bila belum ada pengguna**, dan wajib `setup_token` yang dicetak di log server saat start. Ini mencegah orang lain merebut instalasi baru yang terbuka ke internet.<br>• Halaman wizard minimal di dashboard (dirapikan dengan token desain di M6).<br>• `naraclipper doctor` ditambah: encoder H.264, filter `zscale`, model di cache (YuNet, whisper), ruang disk, GPU/CUDA, kredensial LLM bila dikonfigurasi, dan koneksi ke server (`--server URL` → `GET /api/v1/health`), masing-masing dengan langkah perbaikan. | ✅ dikonfirmasi |
| A10 | **OpenAPI & client TS mengikuti boilerplate**: endpoint baru ditulis di `openapi.json` (test cakupan rute tetap jadi penjaga), skema zod di `@app/contracts`, dan client per fitur di `apps/admin/src/features`. Tanpa generator. | ✅ dikonfirmasi |
| A11 | **Masuk dengan Google (OIDC)**, aktif bila `GOOGLE_CLIENT_ID/SECRET` diisi.<br>• Pakai `coreos/go-oidc` + `x/oauth2` (Apache/BSD), dengan PKCE + `state` + `nonce`; hanya email terverifikasi.<br>• Akun yang emailnya sudah ada ditautkan. Akun baru hanya dibuat bila domain email ada di `GOOGLE_ALLOWED_DOMAINS` (kosong = tidak ada pendaftaran baru).<br>• Setelah itu memakai sesi/refresh token boilerplate yang sama; 2FA boilerplate tetap berlaku. | ✅ dikonfirmasi |
| A12 | **Permission baru** di katalog `internal/policy`: `source.upload`, `source.view`, `workspace.settings`.<br>• Peran bawaan baru **"Clipper"** (semua pengguna biasa Fase 1) mendapat `source.*`. Super Admin mendapat semua.<br>• Akun dari Google/wizard selain Super Admin mendapat peran Clipper. | ✅ dikonfirmasi |
| A13 | **Test** (e2e Go, Postgres + MinIO sungguhan; test MinIO dilewati bila `TEST_MINIO_ENDPOINT` kosong, CI menyalakannya):<br>• **RLS:** query tanpa tenant gagal, tenant A tidak melihat baris B.<br>• **Unggahan:** putus lalu lanjut, checksum bagian salah ditolak S3, sesi kedaluwarsa dibersihkan.<br>• **Sumber:** dedup; tautan non-YouTube / alamat internal / tanpa `rights_confirmed` ditolak tanpa membuat apa pun; audit tercatat.<br>• **Penyapu:** yang kedaluwarsa/yatim terhapus, yang dirujuk aman; dua instance → sekali jalan.<br>• **Wizard:** sekali pakai + token. **OIDC:** dengan provider palsu. **Kunci AI:** terenkripsi, tidak pernah dikembalikan.<br>• **Transfer berkas:** tidak ada endpoint yang menerima body video (batas body server tetap kecil). | ✅ dikonfirmasi |

## 4. Langkah kerja

1. Migrasi: `nara_app` + grants, `workspace` (+ baris bawaan), `source`, `upload_session`, `ai_provider`, `audit_log.tenant_id`; RLS + policy. Query sqlc.
2. Platform: `SET ROLE` di pool, tenant di ctx + `set_config` di `DB.Do`, middleware tenant, advisory lock helper, kunci enkripsi berotasi, storage multipart + presign PUT dengan checksum.
3. Modul `source` (domain/application/infrastructure/http): unggahan, sumber, dedup, validasi tautan, audit.
4. Modul `ai` (provider) dan perluasan `settings` (flag, masa simpan).
5. Penyapu (`platform` scheduler) + info pemakaian penyimpanan.
6. Setup wizard (BE + halaman FE), OIDC Google (BE + tombol di halaman login).
7. Policy + `make gen` + seed peran Clipper; OpenAPI; zod contracts + client FE.
8. `naraclipper doctor` diperluas.
9. CI: MinIO service; test; `docs/decisions.md`.

## 5. Berkas/modul yang disentuh

- **Baru:** `be/internal/source/…`, `be/internal/ai/…`, `be/internal/setup/…`, `be/internal/platform/postgres/migrations/00003_*.sql`, `queries/source.sql` dll., `be/internal/platform/scheduler` (sweeper), `fe/apps/admin/src/features/setup`, `fe/apps/admin/src/features/ai`, zod di `fe/packages/contracts`.
- **Diubah:** `platform/postgres` (tenant tx, SET ROLE), `platform/storage` (multipart), `platform/config` (env baru), `policy`, `settings`, `auth` (OIDC: penambahan, bukan penulisan ulang), `server/wire.go`, `openapi.json`, `server_test.go` (TRUNCATE), `engine/src/naraclipper/cli` (doctor), `.github/workflows/ci.yml`, `.env.example`, `docker-compose.yml`.

## 6. Perubahan skema

- **Database (migrasi goose baru):**
  - `workspace(id, name, created_at)`.
  - `source(id, tenant_id, owner_id, kind UPLOAD|URL, url, video_id, sha256, size_bytes, filename, duration_ms, status, storage_key, rights_confirmed_by/at, expires_at, error, created_at, updated_at)` + unik `(tenant_id, sha256)` dan `(tenant_id, video_id)` untuk dedup.
  - `upload_session(id, tenant_id, owner_id, storage_key, s3_upload_id, size_bytes, part_size, sha256, status, expires_at, created_at)`.
  - `ai_provider(tenant_id PK, protocol, base_url, api_key_enc, key_id, models jsonb, updated_at)`.
  - `audit_log.tenant_id uuid NULL`.
  - Peran `nara_app` + RLS.
- **Resep:** tidak ada perubahan.

## 7. Test & kriteria terima

Lihat A13. Ditambah: `make lint test test-e2e`, FE `lint typecheck test build`, dan `TestOpenAPICoversRuntimeRoutes` hijau.

## 8. Risiko

- **`SET ROLE` di managed Postgres:** user migrasi harus bisa `CREATE ROLE` (umumnya bisa di RDS/Cloud SQL). Bila tidak, admin membuat peran itu manual; caranya didokumentasikan.
- **Test boilerplate yang memakai pool langsung untuk tabel global** tidak terpengaruh. Tabel tenant wajib lewat `DB.Do` dengan konteks tenant; repo yang lupa akan gagal keras (sengaja).
- **`x-amz-checksum-sha256` di presigned PUT** butuh MinIO/S3 versi baru; diuji di compose dan CI.
- **Pemakaian penyimpanan** dihitung dari DB, bukan dari bucket; objek di luar kendali aplikasi tidak terhitung.

## 9. Catatan eksekusi

- **Bukti dari test** (`be/internal/server/nara_test.go`, Postgres + MinIO sungguhan, server berjalan sebagai `nara_app`):
  - **RLS:** query tanpa tenant gagal; tenant A dan B masing-masing hanya melihat barisnya; insert/update ke tenant lain ditolak `WITH CHECK`; tenant tidak terbawa setelah commit.
  - **Unggahan:**
    - Satu bagian terunggah, lalu status unggahan menunjukkan `uploadedParts: [1]` (bisa dilanjutkan).
    - `complete` dengan bagian yang kurang ditolak `UPLOAD_INCOMPLETE`.
    - Bagian dengan checksum salah ditolak penyimpanan (400).
    - Checksum komposit palsu ditolak `UPLOAD_CHECKSUM_MISMATCH`.
    - Abort menutup sesi.
    - Pengguna lain tidak bisa melihat sesi.
    - Berkas > batas ditolak `UPLOAD_TOO_LARGE`; body sebesar video ditolak batas body server.
  - **Sumber:**
    - Sumber `READY` punya `expiresAt` dan tidak membocorkan kunci penyimpanan.
    - Membuat ulang dari unggahan yang sama, atau mengunggah berkas yang sama, mengembalikan sumber yang sama (dedup sebelum unggah).
    - Tautan: tanpa `rightsConfirmed`, alamat internal, non-YouTube, atau playlist ditolak dan tidak ada baris yang dibuat.
    - Tautan valid → `DOWNLOADING` dengan URL kanonik. Audit mencatat URL, IP, user agent, waktu, dan tenant.
    - Video yang sama dengan bentuk URL lain didedup; unduhan kedua ditolak `DOWNLOAD_IN_PROGRESS`; flag mati → 403.
  - **Penyapu:** sesi kedaluwarsa dibatalkan; sumber lewat masa simpan diarsip dan objeknya dihapus; objek yatim > 24 jam dihapus; objek yang masih dirujuk aman; saat instance lain memegang lock, penyapu melewati putaran itu. Pemakaian penyimpanan tampil di `/system/status`.
  - **Wizard:** token salah → 403; admin pertama dibuat sekali (kedua → 409); setelah itu hasil pemeriksaan tidak lagi publik; Super Admin punya semua permission baru.
  - **Provider AI:** kunci tersimpan sebagai ciphertext yang bisa didekripsi keyring; tidak pernah dikembalikan atau masuk audit; kosong → hapus, tidak dikirim → tetap; validasi protokol/URL/tugas.
  - **Google OIDC** (provider palsu dengan JWKS + PKCE): akun baru di domain yang diizinkan → peran Clipper + cookie sesi; akun password yang sudah ada ditautkan tanpa duplikat; domain lain, email belum terverifikasi, state palsu, dan nonce salah → `/login?error=…` tanpa sesi.
  - **Lainnya:** semua test e2e boilerplate tetap hijau dengan pool `nara_app` dan `-race`. Test unit: keyring (rotasi, kunci dibuang, ciphertext diubah), `ParseYouTube`, `Parts`.
- **FE:**
  - Client unggah (`features/sources/upload.ts`) dengan test: checksum komposit sama dengan server, lanjut hanya bagian yang kurang, dedup tanpa unggah, bagian yang ditolak penyimpanan tidak diulang. Test ini sempat menangkap bug retry 4xx.
  - Halaman `/setup`, halaman Provider AI, bagian pengaturan "Clips & storage", tombol "Sign in with Google", serta `/login?error|challenge`.
  - E2E Playwright: semua halaman (termasuk Provider AI) dan `/setup` setelah terpasang.
- **`naraclipper doctor`:** memeriksa ffmpeg, encoder, zscale, GPU, model di cache, ruang disk, kredensial LLM, dan `--server URL`. Tiap temuan diberi langkah perbaikan; hanya `fail` yang membuat exit 1.
- **Perbedaan dari plan:**
  - Permission `sources.view/create` + `aiProviders.manage`, bukan `source.upload/workspace.settings` (D27).
  - Model provider AI hanya untuk tugas `moments`; transkripsi tetap lokal di Fase 1.
  - Peran Clipper adalah peran sistem.
  - Status `UPLOADING` tidak dipakai (D26).
  - Penyapuan multipart yatim terbatas di MinIO (D31).
- **Belum dikerjakan (sesuai rencana):** `GET /sources/:id/analysis`, worker, dan unduhan YouTube sungguhan (M5). Tampilan unggah dan daftar sumber (M6).
- **Catatan lingkungan:** port 5436/9100 di mesin ini dipakai proyek lain (`naraclip-homeless-media`). Test dijalankan di container terpisah (5446/9110) dan data proyek itu tidak disentuh.
