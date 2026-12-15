# M5: Worker & antrean

Status: **asumsi dikonfirmasi 2026-12-11 (semua sesuai rekomendasi)** · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Server bisa menjalankan satu proses klip dari sumber sampai klip ter-render lewat worker jarak jauh:

- antrean `jobs` di PostgreSQL dengan sewa, retry, dan pembatalan;
- kontrak worker `/worker/v1/*` dengan token worker;
- orkestrasi tahap per proses (`clip_runs`);
- antrean adil per pengguna;
- penolakan worker yang versinya tidak cocok;
- loop worker di mesin inti, image Docker CPU dan CUDA;
- pemantauan sederhana, health, dan log terstruktur.

Worker cukup punya HTTPS keluar ke server dan penyimpanan; tidak perlu IP publik.

Rujukan PRD:
- §2: peran Worker, worker milik workspace vs worker bersama.
- §3: status `clip_runs`, `run_clips`, `jobs`.
- §4.15 (Fase 1), §4.1 (tautan YouTube lewat yt-dlp).
- §5.1 (antrean di PostgreSQL, RLS, jalur worker bersama), §5.3 (`Worker`, `Job`, `Analysis`, query claim).
- §5.5 invarian 7.
- §6.1: modul `jobs` adalah satu-satunya penulis status tugas; outbox Fase 1.
- §6.2 kontrak worker, §6.3 `worker`, §6.4 tahap & cache.
- §6.5 Fase 1: Proses sebagai satu kesatuan, Progres, Pembatalan, Antrean adil, Kecocokan worker, Pemantauan, Skala server, Berhenti rapi, Kapasitas.
- §6.7 Worker & Tugas, §8.1 M5.
- Test §6.5: Idempotensi, Pembatalan, Antrean adil, Versi worker, Berhenti rapi, Dua instance server, Lanjut dari titik gagal, Tautan.

Di luar M5 (masuk M6):
- SSE progres dan LISTEN/NOTIFY (M5 cukup menyediakan progres lewat `GET /runs/:id`);
- form "Buat klip" dan halaman hasil;
- `bundle.zip`, hapus proses, ulangi per klip dari UI;
- antarmuka ID/EN.

Kuota menit per workspace masuk Fase 2.

## 2. Temuan

| Area | Kondisi | Dampak |
|---|---|---|
| Antrean boilerplate | Tidak ada antrean (tanpa asynq/river); tugas internal server berjalan sebagai goroutine `Background` dengan advisory lock (penyapu M4) | `jobs` dibangun baru; reaper sewa dan penerima proses ikut pola penyapu |
| Tenant | Semua tabel Nara Clipper memakai RLS lewat `nara_app` + `app.tenant_id`; tanpa jalan pintas (D24) | Claim lintas tenant harus memakai jalur khusus (A4) |
| Health/metrics | `/health`, `/health/ready`, `/metrics` sudah ada di modul `system` | Ditambah metrik antrean, bukan endpoint baru |
| Log | `slog` JSON | Atribut `run_id`/`job_id`/`worker_id` |
| Mesin: analisis | `analyze.run` menjalankan semua tahap dalam satu proses dengan cache lokal per tahap/potongan (`NARACLIPPER_CACHE`) | Cache lokal hanya melanjutkan pekerjaan di mesin yang sama. Lanjut lintas worker butuh artefak tahap di penyimpanan, sehingga `analyze` dipecah jadi fungsi per tahap (A1) |
| Mesin: momen/render | `moments.pick(analysis_dir)`, `recipe.build`, `render.render(recipe, work.mp4)` berbasis berkas | Cocok dibungkus sebagai tugas; masukan diunduh ke direktori kerja |
| Mesin: worker | Paket `naraclipper.worker` masih kosong | Diisi di M5 |
| Sumber URL | Status `DOWNLOADING` tanpa pekerja (M4) | `source.download` dibuat saat sumber URL dibuat |
| Docker | Hanya infra di compose; `docker-compose.prod.yml` tanpa worker | Image worker baru + layanan worker CPU |

## 3. Asumsi

| # | Asumsi | Status |
|---|---|---|
| A1 | **Jenis tugas mengikuti nama PRD dengan beberapa tahap ringan digabung.**<br>• `source.download`.<br>• `media.prepare`: probe, normalisasi, proxy, VAD, rencana potongan, sinyal audio, dan irisan audio per potongan.<br>• `analysis.transcribe`: satu tugas per potongan.<br>• `analysis.vision`: berjalan paralel dengan transkrip.<br>• `analysis.align`: gabung potongan, filter halusinasi, normalisasi angka.<br>• `moments.suggest`: momen + resep per klip.<br>• `render.final`: satu tugas per klip.<br>`analysis.vad` dan `analysis.signals` digabung ke `media.prepare`, karena keduanya butuh audio penuh yang sudah ada di sana; menjadikannya tugas terpisah berarti mengunduh ulang ratusan MB. `bundle.zip` masuk M6.<br>• Artefak tiap tahap disimpan di penyimpanan `analysis/private/<tenant>/<analysis_id>/…`. Dengan begitu potongan yang selesai tidak diulang walau workernya berganti (test "Lanjut dari titik gagal").<br>• `analyze.run` dipecah jadi fungsi per tahap; CLI `analyze`/`auto` tetap memakai komposisi lokal yang sama. | ✅ dikonfirmasi |
| A2 | **Proses klip masuk M5 di sisi server; UI-nya M6.**<br>• Tabel `analysis` (unik `source_id + engine_version`, dipakai ulang lintas proses), `clip_run` (pengaturan beku, `idempotency_key` unik per pemilik), dan `run_clip` (rentang, judul, resep jsonb, kunci MP4/SRT, status, galat).<br>• `POST /runs` (header `Idempotency-Key`), `GET /runs`, `GET /runs/:id` (status, progres berbobot per tahap, klip, peringatan), dan `POST /runs/:id/cancel`.<br>• Orkestrator di modul `jobs` membuat tugas tahap berikutnya dalam transaksi yang sama dengan `complete`. Bila analisis untuk sumber dan versi mesin itu sudah `READY`, proses langsung ke `SELECTING`.<br>• Resep divalidasi server dengan JSON Schema (modul `recipe`) sebelum disimpan. | ✅ dikonfirmasi |
| A3 | **Token worker.**<br>• `POST /workers {name, shared?}` (permission `workers.manage`) membuat worker dan mengembalikan token `ncw_<32 byte base64url>` **sekali saja**. DB hanya menyimpan sha256-nya.<br>• Worker memakai header `Authorization: Bearer ncw_…`.<br>• Middleware JWT menolak token worker, dan rute `/worker/v1` menolak JWT (invarian 7).<br>• `DELETE /workers/:id` mencabut token; sewa yang sedang dipegang kembali ke antrean.<br>• `shared=true` (hanya Super Admin) berarti worker bersama untuk semua workspace. Selain itu, worker hanya untuk workspace pembuatnya. | ✅ dikonfirmasi |
| A4 | **Jalur antrean lintas tenant tanpa mematikan RLS.**<br>• `worker` adalah tabel instalasi (global, `tenant_id` nullable).<br>• `jobs` punya `tenant_id` + RLS seperti tabel lain.<br>• Claim membaca daftar workspace yang boleh dilayani worker itu, lalu mencoba claim per workspace dalam konteks tenant-nya (round-robin dari workspace terakhir). Fase 1 hanya punya satu workspace, jadi cukup satu query.<br>• `ponytail:` dengan banyak workspace, ini N query per claim. Jalan pindahnya: fungsi `SECURITY DEFINER` khusus claim, bila Fase 2 butuh. | ✅ dikonfirmasi |
| A5 | **Antrean adil.**<br>• Proses baru berstatus `QUEUED` dan baru "diterima" (tugas pertamanya dibuat) bila proses aktif pemiliknya < `runsPerUser` (default 2) dan proses aktif instalasi < `runsPerInstall` (default 20). Keduanya ada di pengaturan instalasi.<br>• Penerimaan dijalankan saat proses dibuat atau selesai, plus di penjadwal (advisory lock).<br>• Urutan claim: `priority + menit_menunggu/10 DESC, created_at`. Tugas yang lama menunggu naik sendiri.<br>• Tugas `source.download` untuk tautan yang dibuat tanpa proses tetap tunduk pada batas satu unduhan per pengguna (M4). | ✅ dikonfirmasi |
| A6 | **Sewa, retry, dan batal.**<br>• Sewa 60 detik; worker mengirim heartbeat tiap 10 detik.<br>• Reaper (tiap 15 detik, advisory lock) mengembalikan tugas yang sewanya habis ke `QUEUED` dengan `attempts+1`.<br>• Retry dengan jeda `30s·2^(attempts−1)` (kolom `run_after`), `max_attempts` 3. Setelah itu `FAILED` + galat tersimpan + event `job.failed`. Proses jadi `FAILED`, kecuali `render.final`: hanya klip itu yang gagal, proses jadi `DONE_WITH_WARNINGS`.<br>• Galat mesin dengan kode fatal (`E_MEDIA_UNSUPPORTED`, `E_TOO_SHORT`, `RECIPE_INVALID`) tidak diulang.<br>• Batal: tugas yang masih antre langsung `CANCELED`. Balasan heartbeat untuk tugas berjalan berisi `cancel: true`, worker menghentikan subproses dan membersihkan direktori kerja. `complete` yang datang setelah batal atau dari pemegang sewa lama ditolak `409 JOB_LEASE_LOST` dan hasilnya dibuang.<br>• Analisis yang sudah `READY` tetap disimpan. | ✅ dikonfirmasi |
| A7 | **Kecocokan worker.**<br>• `register` mengirim `engine_version`, `schema_versions`, `gpu`, `vram_gb`, `encoders`, `models`, dan `kinds`.<br>• Server menyimpan versi mesin minimal (konstanta = versi mesin di repo, 0.1.x) dan skema resep yang didukung (`[1]`). Di luar itu → `426 WORKER_VERSION_UNSUPPORTED` dengan pesan versi minimal.<br>• Fase 1 tidak mencocokkan model: worker mengunduh model sendiri dengan checksum (sudah ada sejak M1). Claim hanya mencocokkan `kind` dengan `kinds` worker.<br>• Worker tanpa heartbeat/claim > 60 detik dianggap offline (event `worker.offline` sekali per transisi). | ✅ dikonfirmasi |
| A8 | **Unduh YouTube lewat `SourceAdapter` yt-dlp di worker.**<br>• Dependensi Python `yt-dlp` (Unlicense); dijalankan di subproses dengan `--no-playlist`, batas ukuran, dan batas durasi dari pengaturan.<br>• Durasi diperiksa dari metadata **sebelum** unduhan. Server tidak bisa tahu durasi tanpa menghubungi YouTube, jadi penolakan durasi terjadi di tugas `source.download` (gagal `E_DOWNLOAD_FAILED`, tanpa retry), bukan sebelum tugas dibuat. Penyimpangan dari test "Tautan" ini dicatat di decisions. Penolakan domain/URL tetap terjadi sebelum tugas dibuat (M4).<br>• Hasil diunggah lewat URL PUT bertanda tangan. Worker melaporkan sha256 + ukuran, lalu server menjalankan dedup M4 seperti unggahan. | ✅ dikonfirmasi |
| A9 | **Loop worker** `naraclipper worker --server URL --token …` (token juga lewat env `NARACLIPPER_WORKER_TOKEN`).<br>• Satu tugas sekaligus per proses worker; kapasitas ditambah dengan menjalankan lebih banyak worker.<br>• Bila tidak ada tugas, worker menunggu 2→10 detik (backoff).<br>• Setiap tahap berjalan di subproses lewat `cache.isolated`. Thread heartbeat tiap 10 detik.<br>• SIGTERM: berhenti claim, selesaikan tugas berjalan bila diperkirakan selesai < 2 menit, atau lepas sewa (`/fail` dengan `released: true`, tidak menambah `attempts`).<br>• HTTP lewat `httpx` (sudah terpasang lewat `anthropic`, dijadikan dependensi eksplisit).<br>• `--health-addr` (opsional) membuka `GET /health` lokal untuk healthcheck Docker. | ✅ dikonfirmasi |
| A10 | **Image Docker.**<br>• `engine/Dockerfile`: CPU, Debian trixie-slim (FFmpeg 7.1), `uv sync --frozen`.<br>• `engine/Dockerfile.cuda`: `nvidia/cuda:12.x-cudnn-runtime` Ubuntu 24.04 (FFmpeg 6.1 dengan NVENC).<br>• Model tidak dimasukkan ke image; diunduh saat pertama dipakai ke volume `NARACLIPPER_MODELS`.<br>• `docker-compose.prod.yml` mendapat satu layanan `worker` CPU.<br>• CI membangun image CPU (tanpa push). Image CUDA hanya dicek bisa dibangun secara manual; publikasi image di M7. | ✅ dikonfirmasi |
| A11 | **Outbox minimal.**<br>• Tabel `outbox_event(id, tenant_id, type, payload, created_at, dispatched_at)` ditulis di transaksi yang sama untuk event Fase 1: `run.*`, `source.ready`, `analysis.completed`, `recipe.rendered`, `job.failed`, `worker.offline`.<br>• Belum ada konsumen sampai webhook Fase 3. Dispatcher M5 hanya menandai `dispatched_at` dan mencatat ke log; SSE M6 akan memakai NOTIFY. | ✅ dikonfirmasi |
| A12 | **Pemantauan.**<br>• `GET /workers` (status online/offline, versi, kemampuan, tugas berjalan), `GET /jobs` (filter status/kind/run), `POST /jobs/:id/retry|cancel`.<br>• `/metrics`: panjang antrean per kind, durasi per tahap, jumlah galat.<br>• Peringatan di `/system/status` bila ada tugas menunggu > 30 menit atau tidak ada worker online.<br>• Dashboard: halaman **Workers** (daftar, buat token sekali tampil, hapus) dan **Jobs** (daftar, retry/batal) yang sederhana; dirapikan dengan token desain di M6.<br>• Permission baru: `workers.manage`, `jobs.view`, `jobs.manage`, `runs.create`, `runs.view`. Peran Clipper mendapat `runs.*`. | ✅ dikonfirmasi |
| A13 | **Payload & penyimpanan.**<br>• Payload claim berisi URL GET/PUT bertanda tangan (berlaku sepanjang sewa + 1 jam), parameter tahap, dan untuk `moments.suggest` konfigurasi LLM workspace termasuk kunci API yang didekripsi (hanya lewat HTTPS ke worker pemegang sewa, tidak pernah dicatat di log).<br>• Hasil `complete` hanya berupa penunjuk berkas + ukuran + hash. Server memverifikasi objeknya ada (`Stat`) sebelum menerima. | ✅ dikonfirmasi |
| A14 | **Test.**<br>• **E2E Go** (Postgres + MinIO terisolasi) dengan worker palsu lewat HTTP: claim/sewa/reaper, retry + jeda + batas, batal (antre & berjalan, hasil terlambat dibuang), idempotensi `POST /runs`, antrean adil (10 vs 1), versi worker ditolak, token worker ditolak di endpoint pengguna dan JWT di `/worker`, isolasi tenant worker workspace, dua instance (reaper/penerima sekali jalan), lanjut dari potongan ke-7.<br>• **Engine pytest**: fungsi tahap, loop worker dengan server palsu (cancel, SIGTERM, release).<br>• **Integrasi ujung ke ujung** `scripts/worker-e2e.sh`: server + MinIO + worker Python sungguhan + video fixture → proses `DONE` dengan klip MP4 di penyimpanan (whisper `tiny`, momen heuristik). Dijalankan lokal dan sebagai job CI terpisah.<br>• Worker di jaringan lain disimulasikan dengan container worker di jaringan Docker terpisah yang hanya bisa keluar ke server. | ✅ dikonfirmasi |

## 4. Langkah kerja

1. Migrasi `00004`: `worker`, `jobs` (+ RLS, indeks claim parsial `WHERE status='QUEUED'`), `analysis`, `clip_run`, `run_clip`, `outbox_event`; query sqlc.
2. Modul `jobs` (domain/application/infrastructure/http):
   - antrean: enqueue, claim, heartbeat, complete, fail, release, reaper;
   - orkestrator tahap;
   - penerima proses (antrean adil);
   - worker registry + token;
   - outbox.
3. Rute `/worker/v1/*` (auth token worker), `/workers`, `/jobs`, `/runs`; policy + `make gen` + seed peran; OpenAPI; pesan `messageInd`.
4. Hubungkan `source.download` ke sumber URL (M4); penyapu ikut menghapus artefak analisis/render yatim.
5. Mesin:
   - pecah `analyze` jadi fungsi tahap;
   - `SourceAdapter` yt-dlp;
   - `naraclipper.worker` (client, loop, heartbeat, cancel, SIGTERM, health);
   - CLI `worker`; `doctor --server` memeriksa token worker.
6. Dockerfile CPU + CUDA, layanan worker di compose prod, build CPU di CI.
7. FE: kontrak zod + client + halaman Workers/Jobs.
8. Test (A14), `scripts/worker-e2e.sh`, `docs/decisions.md`, AGENTS.md.

## 5. Berkas/modul yang disentuh

- **Baru:**
  - `be/internal/jobs/…`
  - `be/internal/platform/postgres/migrations/00004_jobs.sql`, `queries/jobs.sql`
  - `engine/src/naraclipper/worker/*.py`, `engine/src/naraclipper/core/sources.py` (yt-dlp)
  - `engine/Dockerfile`, `engine/Dockerfile.cuda`
  - `scripts/worker-e2e.sh`
  - `fe/apps/admin/src/features/{workers,jobs}`, `fe/packages/contracts/src/jobs.ts`
- **Diubah:**
  - `be/internal/source` (enqueue unduhan, sumber dari hasil unduhan)
  - `policy`, `settings` (batas antrean), `system` (metrik, peringatan)
  - `server/wire.go`, `openapi.json`, `server_test.go` (TRUNCATE)
  - `engine/src/naraclipper/core/analyze.py`, `cli/__init__.py`, `pyproject.toml`
  - `docker-compose.prod.yml`, `.github/workflows/ci.yml`

## 6. Perubahan skema

- **Database (migrasi goose baru):**
  - `worker(id, tenant_id NULL, name, token_hash UNIQUE, capabilities jsonb, engine_version, status, last_seen_at, created_by, created_at, revoked_at)`.
  - `jobs(id, tenant_id, kind, payload jsonb, priority, status, worker_id, lease_until, run_after, attempts, max_attempts, run_id, stage, chunk_index, dedup_key UNIQUE, progress, error, result jsonb, created_at, updated_at)` + RLS.
  - `analysis(id, tenant_id, source_id, engine_version, status, prefix, language, chunks, created_at)`, unik `(source_id, engine_version)`, + RLS.
  - `clip_run(id, tenant_id, owner_id, source_id, analysis_id, idempotency_key, settings jsonb, status, progress, warnings jsonb, error, created_at, started_at, finished_at)`, unik `(owner_id, idempotency_key)`, + RLS.
  - `run_clip(id, tenant_id, run_id, rank, start_ms, end_ms, score, title, reason, hashtags, recipe jsonb, status, video_key, srt_key, error, warnings)` + RLS.
  - `outbox_event` + RLS.
- **Resep:** tidak ada perubahan skema. Worker yang tidak mendukung skema v1 ditolak.
- **Pengaturan instalasi:** `queue.runsPerUser` (2), `queue.runsPerInstall` (20), `urlMaxDurationMin` (180), `urlMaxBytes` (4 GB).

## 6.1 Kontrak worker (rinci, dipakai Go dan mesin)

**Dasar.** Semua rute di `/worker/v1` (di luar `/api/v1`), dengan header `Authorization: Bearer ncw_…`. Balasan memakai envelope boilerplate `{data, status, error?}`. Galat: `401 WORKER_UNAUTHORIZED`, `426 WORKER_VERSION_UNSUPPORTED`, `409 JOB_LEASE_LOST`, `409 WORKER_BUSY`.

**Endpoint.** Satu proses worker = satu token = paling banyak satu tugas.

| Endpoint | Body | `data` balasan |
|---|---|---|
| `POST /register` | `{engine_version, schema_versions:[1], kinds:[…], gpu, vram_gb, encoders:[…], models:[…]}` | `{worker_id, heartbeat_s:10, lease_s:60}` |
| `POST /claim` | `{}` | `null` (tidak ada tugas) atau `Job` |
| `POST /jobs/:id/heartbeat` | `{progress: 0..1}` | `{lease_until, cancel}` |
| `POST /jobs/:id/uploads` | `{files:[nama]}` | `{urls:{nama: put_url}}` |
| `POST /jobs/:id/complete` | `{result:{…}}` | `null` |
| `POST /jobs/:id/fail` | `{code, message, released?}` | `null` |

Detail per endpoint:
- **`/register`:** dipanggil saat start. Juga memperbarui `last_seen`.
- **`/claim`:** memperbarui `last_seen`.
- **`/jobs/:id/heartbeat`:** `cancel=true` berarti worker harus berhenti dan memanggil `/fail {code:"CANCELED"}`.
- **`/jobs/:id/uploads`:** nama `^[a-z0-9][a-z0-9._-]{0,63}$`; server memetakan ke kunci keluaran tugas (lihat tabel di bawah).
- **`/jobs/:id/complete`:** server `Stat` setiap berkas keluaran yang wajib.
- **`/jobs/:id/fail`:**
  - `code` adalah kode galat mesin (`E_*`), `RECIPE_INVALID`, `CANCELED`, atau `INTERNAL`.
  - `released=true` (SIGTERM) mengembalikan tugas ke antrean tanpa menghitung percobaan.
  - Kode fatal tidak diulang: `E_MEDIA_UNSUPPORTED`, `E_TOO_SHORT`, `E_DOWNLOAD_FAILED` (yang membawa `retryable:false`), `RECIPE_INVALID`.

**`Job`:** `{id, kind, lease_until, run_id?, inputs:{nama: get_url}, params:{…}}`. Worker mengunduh setiap `inputs` ke direktori kerja dengan nama yang sama.

| kind | inputs | params | keluaran (`uploads`) | `result` |
|---|---|---|---|---|
| `source.download` | – | `{url, max_duration_s, max_bytes}` | `source` | `{sha256, size_bytes, duration_ms, filename, title}` |
| `media.prepare` | `source` | `{chunk_ms, overlap_ms}` | `work.mp4`, `proxy.mp4`, `media.json`, `chunks.json`, `signals.json`, `audio-NNN.npy` per potongan | `{chunks, duration_ms, warnings:[…]}` |
| `analysis.transcribe` | `audio-NNN.npy` | `{index, span:[a,b], language, model}` | `segments-NNN.json` | `{}` |
| `analysis.vision` | `work.mp4`, `media.json` | `{scene_threshold}` | `scenes.json`, `faces.json` | `{warnings:[…]}` |
| `analysis.align` | `chunks.json`, `media.json`, `segments-000.json`…, | `{model}` | `transcript.json` | `{language, warnings:[…]}` |
| `moments.suggest` | `media.json`, `transcript.json`, `signals.json`, `scenes.json`, `faces.json`, `work.mp4` (sejak M8, untuk deteksi pembicara aktif) | `{clips, min_ms, max_ms, aspect, style, layout, language, llm:{protocol, base_url, api_key, model}\|null}` (`layout` sejak M8: `auto\|speaker\|stack\|full`) | – | `{clips:[{rank, start_ms, end_ms, score, title, reason, hashtags, method, recipe}], warnings:[…]}` |
| `render.final` | `work.mp4` | `{recipe, encoder?}` | `clip.mp4`, `clip.srt` | `{duration_ms, size_bytes, warnings:[…]}` |

Catatan per kolom:
- **`media.prepare`:**
  - `chunks.json` = `{speech:[[a,b]…], chunks:[[a,b]…]}`.
  - `audio-NNN.npy` = irisan float32 16 kHz potongan ke-N.
  - `media.json` membawa `sha256` sumber dan `engine_version`, sama seperti keluaran `analyze`.
- **`analysis.align`:** menggabungkan potongan, memfilter halusinasi, menormalkan angka. Bila ucapan < 1 detik, transkrip kosong + `E_NO_SPEECH`.
- **`moments.suggest`:**
  - Bila `llm` null, momen memakai heuristik.
  - Resep dibangun dengan `recipe.build` (`auto_frame`, judul, hashtag, bahasa).
  - Moment ID masuk ke provenance.

**Kunci penyimpanan:**
- Analisis: `analysis/private/<tenant>/<analysis_id>/<nama>`.
- Render: `renders/private/<tenant>/<run_id>/<clip_id>/<nama>`.
- Unduhan: kunci sumber M4.

**Status proses dari tahap:**

| Tahap | Status proses |
|---|---|
| sumber `DOWNLOADING` atau `media.prepare` | `PREPARING` |
| transkrip (vision paralel) | `TRANSCRIBING` |
| `align` (dan vision belum selesai) | `ANALYZING` |
| `moments.suggest` | `SELECTING` |
| `render.final` | `RENDERING` |

Bobot progres: siapkan 15, transkrip 45, analisis 10, pilih 5, render 25.

## 7. Risiko

- **Transfer artefak:** `work.mp4` diunduh ulang oleh tiap tugas vision/render di worker yang berbeda. Worker menyimpan cache lokal per kunci objek, jadi worker yang sama tidak mengunduh dua kali.
- **Model whisper:** worker baru mengunduh model besar saat tugas transkrip pertama. Sewa diperpanjang selama unduhan, karena heartbeat berjalan di thread terpisah.
- **yt-dlp:** YouTube sering berubah; versi yt-dlp dipin dan diperbarui lewat Renovate/dependabot. Kegagalan unduhan jadi `E_DOWNLOAD_FAILED` dengan pesan jelas.
- **Ukuran milestone:** besar. Bila perlu dipotong, image CUDA dan halaman dashboard paling aman digeser ke M6.

## 8. Konfirmasi

2026-12-11, lewat picker di chat:
- A1: per tahap + artefak di S3.
- A4: loop per workspace.
- A8: batas durasi diperiksa di tugas download.
- Asumsi lainnya: dikonfirmasi semua, termasuk image CUDA dan halaman dashboard tetap di M5.

## 9. Catatan eksekusi

2026-12-12.

- Server: modul `internal/jobs` (domain, application, infrastructure, http), migrasi `00004_jobs.sql`, 16 rute di OpenAPI, izin `runs.*`, `workers.manage`, `jobs.*`, status antrean di `/system/status` dan `/metrics`.
- Engine: `naraclipper worker` (client, loop, stage), analisis dipecah per tahap, `core/sources.py` (yt-dlp), image `engine/Dockerfile` dan `Dockerfile.cuda`, service worker di `docker-compose.prod.yml`.
- Dashboard: halaman Workers (token ditampilkan sekali) dan Jobs (retry/batal), field batas link dan antrean di Settings.
- Bukti:
  - `be/internal/server/jobs_test.go`: auth/versi, pipeline ujung ke ujung, batal, antrean adil, isolasi worker, release, gagal fatal/retry, dua instans.
  - `scripts/worker-e2e.sh` dengan worker nyata: fixture, video berbicara (whisper tiny) dan container di jaringan Docker terpisah tanpa port terbuka. Semua menghasilkan klip 1080x1920.
  - Playwright: tambah worker.
- Penyimpangan dan keputusan: D33–D38.
- Ditunda:
  - penyapu artefak `analysis/` dan `renders/` yatim (langkah 4), karena ikut retensi di M6/M7;
  - durasi per tahap di metrics;
  - konsumen outbox;
  - urutan klaim round-robin.
