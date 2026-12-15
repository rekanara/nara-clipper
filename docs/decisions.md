# Keputusan

Keputusan permanen dan perbedaan PRD vs boilerplate (PRD §1 B.4). Format: PRD bilang apa · boilerplate melakukan apa · yang dipilih · dampak.

## D1 · Lisensi AGPL-3.0-only (M0, 2026-12-11)

- **PRD**: seluruh repo AGPL-3.0 + lisensi komersial terpisah lewat CLA.
- **Boilerplate**: MIT.
- **Dipilih**: `AGPL-3.0-only` (bukan `-or-later`) supaya Rekanara memegang kendali versi lisensi. Header SPDX di semua berkas sumber, dicek CI (`scripts/spdx.py --check`). Berkas generated dan `docs/` dikecualikan.
- **Dampak**: salinan boilerplate yang sudah publik tetap MIT; kode baru dan kode di repo ini AGPL.

## D2 · Nama Go module (M0, 2026-12-11)

- **Boilerplate**: `module govite`.
- **Dipilih**: `github.com/rekanara/nara-clipper/be` (asumsi A3 ditolak; rename dilakukan di M0).

## D3 · Struktur repo (M0)

`be/` (server Go) dan `fe/` (dashboard) tetap dari boilerplate. Tambahan: `engine/` (paket Python `naraclipper`: `core`, `worker`, `cli`, `eval`), `schema/recipe/`, `fixtures/`, `eval/`.

## D4 · Skema resep sebagai sumber tunggal (M0)

`schema/recipe/v1.schema.json` (JSON Schema 2020-12). `make schema` membangkitkan Pydantic v2 (`datamodel-code-generator`), struct Go (`go-jsonschema`), dan tipe TS (`json-schema-to-typescript`), serta menyalin skema ke `engine/` dan `be/` untuk validasi runtime. Validator: `jsonschema` (Python), `santhosh-tekuri/jsonschema/v6` (Go), `ajv` 2020 (TS). CI `make schema-check` gagal bila hasil bangkitan tidak sinkron. Isi v1 di M0 masih kerangka dari PRD §5.2; aturan lengkap dan invarian 5.5 di M2.

## D5 · CLI tanpa dependensi tambahan (M0)

CLI `naraclipper` memakai `argparse` stdlib. Python 3.12, `uv`, `ruff`, `mypy --strict`, `pytest`.

## D6 · Compose (M0)

- **PRD**: `docker compose up` satu mesin (server, worker, PostgreSQL, MinIO, dashboard).
- **Boilerplate**: compose root hanya infra dev; API dan web jalan di host.
- **Dipilih**: compose root tetap infra dev. Compose satu-mesin dibuat di M5 setelah worker ada, dipoles di M7.

## D7 · Multi-tenant & RLS (dijadwalkan M4)

- **PRD**: `tenant_id` + RLS aktif sejak Fase 1.
- **Boilerplate**: tidak ada konsep tenant.
- **Dipilih**: ditambahkan di M4 bersama tabel Nara Clipper pertama, dengan gaya migrasi goose + sqlc boilerplate. Peran DB aplikasi tidak boleh pemilik tabel agar RLS berlaku (detail di plan M4).

## D8 · i18n (dijadwalkan M6)

- **PRD**: antarmuka ID + EN sejak Fase 1.
- **Boilerplate**: teks admin berbahasa Inggris tanpa i18n; BE punya `messageInd` di envelope galat.
- **Dipilih**: i18n dashboard ditambahkan di M6; pesan galat BE tetap memakai `message` + `messageInd` boilerplate.

## D9 · Token desain di Tailwind v4 (dijadwalkan M6)

- **Docs**: `docs/tokens/tailwind.preset.cjs` (format Tailwind v3).
- **Boilerplate**: Tailwind v4 + shadcn di `@app/ui`.
- **Dipilih**: `tokens.css` diimpor dan dipetakan lewat `@theme` Tailwind v4; preset `.cjs` tidak dipakai.

## D10 · Cek lisensi dependensi (M0)

`scripts/check-licenses.py`: Go (`go-licenses`), Python (`pip-licenses`, seluruh venv termasuk alat dev), pnpm (`pnpm licenses list --prod`). Allowlist di skrip; tambahan di luar kode: OFL-1.1 (font) dan CC-BY-4.0 (`caniuse-lite`, data browser).

## D11 · CLA (M0)

CLA ringan di `CLA.md`; bot `contributor-assistant/github-action` menyimpan tanda tangan di branch `cla-signatures`. Butuh secret repo `PERSONAL_ACCESS_TOKEN`.

## D12 · Fitur boilerplate yang tidak dipakai (M0)

Midtrans webhook, announcements, dan FCM push dibiarkan apa adanya (tidak menulis ulang boilerplate).

## D13 · Penyelarasan kata memakai timestamp whisper dulu (M1, 2026-12-11)

- **PRD 6.4**: penyelarasan paksa dengan model fonem/wav2vec2.
- **Dipilih**: timestamp kata dari `faster-whisper` (DTW cross-attention). `transcript.json` menandai `"aligned": false`. wav2vec2 + PyTorch baru ditambahkan bila median selisih > 80 ms pada set uji (diukur setelah data A12 ada).
- **Dampak**: image worker tetap kecil; risiko caption sedikit meleset pada ucapan cepat.

## D14 · Pilihan model & alat analisis (M1)

- Transkrip: `faster-whisper` (MIT); `large-v3-turbo` float16 di CUDA, `small` int8 di CPU. Revisi model dipin (`core/transcribe/adapters.py`); repo turbo pindah dari `mobiuslabsgmbh` ke `dropbox-dash`. ctranslate2 terbaru punya backend MPS eksperimental untuk Apple Silicon; belum dipakai.
- VAD: Silero bawaan faster-whisper. Adegan: filter FFmpeg `scdet`. Wajah: OpenCV YuNet (`face_detection_yunet_2023mar.onnx`, **MIT**, bukan Apache seperti tertulis di plan), diunduh dari commit opencv_zoo yang dipin dengan sha256.
- Model disimpan di `NARACLIPPER_MODELS` (default `~/.cache/naraclipper/models`), terpisah dari cache tahap (`NARACLIPPER_CACHE`).

## D15 · Isolasi proses tahap (M1)

Tahap normalize, transcribe, dan vision berjalan di proses `spawn` terpisah dengan batas waktu; batas memori (`RLIMIT_AS`, `NARACLIPPER_MEM_LIMIT_MB`) hanya berlaku di Linux. OpenCV dan PyAV (dipakai faster-whisper) sama-sama membawa FFmpeg; keduanya sengaja tidak pernah dimuat di proses yang sama karena bentrok di macOS.

## D16 · Kode peringatan tambahan (M1)

`W_HDR_NOT_TONEMAPPED`: sumber HDR dipertahankan tanpa tone mapping bila FFmpeg tidak punya filter `zscale` (libzimg). Image worker (M5) wajib memakai build FFmpeg dengan zimg. Exit code CLI: 0 ok, 1 masalah pemakaian/lingkungan, 2 ok dengan peringatan, 10–20 per kode galat mesin (`core/errors.py`).

## D17 · Caption digambar Pillow, bukan ASS/libass (M2)

Caption kata per kata digambar dengan Pillow (MIT-CMU/HPND) menjadi gambar RGBA berukuran pita tetap, lalu dicampur ke tiap frame oleh renderer Python. Jadi FFmpeg tanpa libass/freetype (seperti Homebrew default) tetap bisa dipakai, dan matematika tata letak (`core/captions`) bisa ditiru pratinjau TypeScript di Fase 2. `.ass` tidak dihasilkan; SRT tetap. Gaya `brandkit:*` belum ada (Fase 2) dan jatuh ke `karaoke-tebal`.

## D18 · Font OFL dibundel di paket mesin (M2)

Pengecualian dari aturan "aset tidak di repo": Montserrat ExtraBold, Inter SemiBold/Bold, Noto Sans Bold (OFL-1.1, tanpa Reserved Font Name) dibundel di `engine/src/naraclipper/core/captions/fonts/` bersama teks lisensinya, ±1,7 MB. Dibangun ulang dengan `scripts/build-fonts.sh` dari commit google/fonts yang dipin. Aksara lain (Arab, CJK) belum didukung; akan diunduh dengan checksum saat dibutuhkan.

## D19 · Renderer: frame lewat Python, encode lewat FFmpeg (M2)

Zoom kamera berubah per frame, dan filter `crop` FFmpeg tidak bisa mengubah ukuran per frame. Karena itu FFmpeg hanya men-decode segmen (pada fps keluaran) dan meng-encode. Kamera (crop sub-piksel, interpolasi linear), layout (`crop_follow`, `full_blur`, `screen_facecam`) dan caption dikerjakan dengan OpenCV/numpy. Akibatnya:

- Audio: tiap segmen kecuali yang terakhir diambil 20 ms lebih panjang, lalu digabung dengan `acrossfade` 20 ms. Durasi audio tetap sama dengan jumlah segmen, jadi sinkron bibir tidak bergeser.
- Loudnorm dua tahap ke −14 LUFS / −1 dBTP. Audio senyap dilewati.
- Jumlah frame dikunci: segmen yang frame-nya habis lebih awal saat di-decode mengulang frame terakhirnya.
- Encoder dipilih lewat uji 1 frame: NVENC → QSV → VideoToolbox → libx264.
- Determinisme diuji dengan libx264: dua render memberi SSIM ≥ 0,99. Untuk CPU vs GPU, ambang ≥ 0,95.

Overlay (`watermark`, `title`) dan `hook` di resep belum dirender di M2; brand kit menyusul di Fase 2.

## D20 · Daftar lisensi yang diizinkan: MIT-CMU, HPND (M2)

Pillow berlisensi MIT-CMU (varian HPND, permisif). Keduanya ditambahkan ke `scripts/check-licenses.py`.

## D21 · Adapter LLM untuk momen (M3)

`LlmAdapter` punya dua implementasi:

- `claude`: lewat SDK resmi `anthropic` (MIT). Default `claude-opus-5-5`, structured output `output_config.format` (json_schema), effort `medium`, dan server-side refusal fallback (`fallbacks: "default"`, beta `server-side-fallback-2026-07-01`). Model Claude saat ini tidak menerima `temperature`, jadi aturan PRD "temperature 0 + seed" dipenuhi lewat cache tahap: masukan sama → hasil sama.
- `openai`: OpenAI-compatible lewat urllib (Ollama/vLLM/LM Studio/Groq/OpenRouter/OpenAI), dengan `temperature: 0` dan `seed: 7`.

Tanpa `--llm`/`NARACLIPPER_LLM`, pemilihan momen memakai heuristik offline. Ini padanan flag `llm_moments` untuk CLI. Model mengembalikan rentang sebagai nomor kalimat, bukan ms, supaya rentang selalu ada di transkrip.

## D22 · Reframe Fase 1 (M3)

- **Wajah yang disorot:** wajah terbesar per adegan. Landmark mulut belum disimpan di analisis M1, sehingga pembicara aktif menunggu diarization di Fase 2.
- **Prioritas:** aturan "wajah tidak terpotong > 10%" menang atas batas kecepatan geser. Di keluaran 9:16 (crop ±32% lebar sumber), aturan ini aktif sebelum zona mati 12% untuk deteksi lemah terlewati.
- **Layout:** satu per klip, dipilih dari adegan dominan. Layar + wajah besar memakai `full_blur`, mengikuti PRD 6.4, bukan `crop_follow` seperti tertulis di plan A8.

## D23 · OpenCV hanya dimuat di proses render (M3)

`core.render` mengimpor `cv2` di dalam fungsi, sehingga `cv2` hanya termuat di proses render yang terisolasi. Akibatnya `naraclipper auto` bisa memuat PyAV (VAD faster-whisper) di proses utama tanpa bentrok FFmpeg ganda di macOS (lanjutan D15).

## D24 · RLS lewat peran runtime `nara_app` (M4)

User di `DATABASE_URL` memiliki tabel, dan pemilik tabel maupun superuser selalu melewati RLS, juga dengan `FORCE`. Karena itu:

- Migrasi 00003 membuat peran `nara_app` (NOLOGIN) dan memberinya hak DML atas semua tabel. Pool server menjalankan `SET ROLE nara_app` di `AfterConnect`. `api migrate` dan `api seed` tetap berjalan sebagai pemilik.
- Policy `tenant_isolation`: `tenant_id = current_setting('app.tenant_id')::uuid::text`. Cast ini membuat query tanpa tenant **gagal**, bukan kembali kosong, baik saat setting belum ada maupun saat sudah di-reset ke `''` setelah commit.
- `postgres.DB.Do` memasang `set_config('app.tenant_id', …, true)` dari `kernel.WithTenant`. Repository tabel tenant memakai `postgres.Run`, jadi selalu berada di dalam transaksi bertenant.
- Middleware `tenant` di grup terautentikasi memasang workspace bawaan Fase 1 (`kernel.DefaultTenant`).

Test e2e menjalankan server dengan pool `nara_app`, jadi semua test boilerplate ikut membuktikan peran ini cukup.

## D25 · Cakupan tenant dan tipe ID (M4)

- Tabel baru Nara Clipper membawa `tenant_id` + RLS.
- Tabel identitas dan instalasi boilerplate tetap global, karena satu akun bisa berada di banyak workspace (PRD §2).
- `audit_log.tenant_id` nullable dan diisi dari konteks.
- `tenant_id` bertipe `TEXT` seperti semua ID boilerplate, bukan `uuid` seperti contoh PRD 5.5. Isinya tetap UUIDv7 dan divalidasi oleh cast di policy.

## D26 · Checksum unggahan: per bagian + komposit (M4)

- Bagian unggahan tetap 16 MiB.
- URL PUT presigned untuk tiap bagian menandatangani header `x-amz-checksum-sha256` bagian itu, jadi penyimpanan menolak bagian yang rusak (400).
- Checksum berkas adalah sha256 atas gabungan digest mentah semua bagian. Browser bisa menghitungnya bagian demi bagian (WebCrypto tidak punya digest bertahap). Server memeriksanya saat `complete` dari checksum bagian yang sudah diverifikasi penyimpanan, tanpa membaca byte video.
- Deduplikasi per workspace memakai checksum komposit ini, bahkan sebelum unggah dimulai (`POST /uploads` langsung mengembalikan sumber yang sudah ada).
- Sumber dibuat oleh `POST /sources` setelah `complete`, sehingga status `UPLOADING` tidak dipakai untuk unggahan langsung.

## D27 · Penamaan API dan permission mengikuti boilerplate (M4)

- Body JSON memakai camelCase: `rightsConfirmed` (PRD: `rights_confirmed`), `uploadId`, `sizeBytes`.
- Permission memakai pola resource dan action boilerplate: `sources.view`, `sources.create`, `aiProviders.manage`. Plan A12 menyebut `source.upload` dan `workspace.settings`, tetapi daftar action boilerplate tetap (`manage/view/create/edit/delete`).
- Peran sistem baru **Clipper** (ID tetap `…0002`) mendapat `sources.*`.

## D28 · Keyring rahasia aplikasi `APP_ENCRYPTION_KEYS` (M4)

- Format `id:base64(32 byte)`, dipisah koma. Kunci pertama mengenkripsi, semua kunci bisa mendekripsi.
- Ciphertext: `id.base64url(nonce|ct)`, AES-256-GCM dengan AAD = id kunci.
- Rotasi: tambahkan kunci baru di depan, simpan ulang rahasianya, lalu buang kunci lama.
- Variabel ini wajib. Di production, server menolak start bila masih memakai kunci contoh.
- Kunci provider AI disimpan di sini dan API hanya mengembalikan 4 karakter terakhir. Kunci 2FA boilerplate tetap memakai kunci turunan pepper (tidak diubah).

## D29 · Wizard pemasangan pertama (M4)

- `POST /setup` hanya bisa dipakai saat belum ada pengguna. Pengecekan dan pembuatan admin diserialkan dengan `pg_advisory_xact_lock`.
- Endpoint ini wajib menyertakan token = `HMAC(pepper, "nara-clipper-setup")[:24]`. Token dicetak di log saat start selama instalasi belum punya pengguna, dan sama di semua instance.
- Setelah admin pertama ada, `GET /setup` tidak lagi menampilkan hasil pemeriksaan ke publik.
- `api seed` tidak lagi mewajibkan `SUPER_ADMIN_*`: tanpa variabel itu, seed hanya menyinkronkan permission dan peran, lalu admin dibuat lewat wizard.

## D30 · Masuk dengan Google (M4)

- Memakai `coreos/go-oidc` (Apache-2.0) + `x/oauth2` dengan PKCE S256, `state`, dan `nonce`. Cookie `oidc_state` SameSite=Lax, 10 menit. Discovery dijalankan malas, jadi API tetap bisa start walau Google tidak terjangkau.
- Hanya email terverifikasi yang diterima. Akun yang sudah ada ditautkan lewat email, dan undangan yang belum diterima ikut diterima.
- Akun baru hanya dibuat untuk domain di `GOOGLE_ALLOWED_DOMAINS`, dengan peran Clipper. Akun ini diberi password acak yang tidak diketahui siapa pun, sehingga invarian boilerplate (`CanAuthenticate`, 2FA, reset password) tetap berlaku tanpa perubahan.
- Bila 2FA aktif, callback mengarahkan ke `/login?challenge=…`. Bila peran mewajibkan 2FA tetapi 2FA belum dipasang, login ditolak dengan `GOOGLE_TWO_FACTOR_SETUP`, karena QR tidak boleh dibawa lewat URL.

## D31 · Batas penyapu di MinIO (M4)

MinIO hanya mendaftar multipart upload per kunci objek persis, tidak per prefix. Akibatnya:

- Penyapuan multipart yatim yang tanpa baris sesi hanya efektif di S3 dan R2.
- Di MinIO, multipart semacam itu dibersihkan oleh `stale_uploads_expiry` MinIO sendiri (bawaan 24 jam).
- Multipart milik sesi kedaluwarsa tetap dibatalkan oleh penyapu di semua backend.

Unggahan langsung dari browser ke bucket S3 juga butuh aturan CORS (izinkan `PUT` dari origin web dan header `x-amz-checksum-sha256`). MinIO mengizinkan semua origin secara bawaan.

## D32 · Go 1.26.12 dan x/net 0.64 (M4)

govulncheck menemukan GO-2026-7049/7051/7052 di stdlib 1.26.11 dan `x/net` 0.61, yang terjangkau lewat kode boilerplate (`fcm`, `xport`). Direktif `go` dinaikkan ke 1.26.12 dan `x/net` ke 0.64.0.

## D33 · Kontrak worker dan token (M5)

- Worker memakai `/worker/v1/register|claim|jobs/:id/heartbeat|uploads|complete|fail` dengan header `Authorization: Worker <token>`. Token `ncw_<32 byte base64url>` hanya ditampilkan sekali dan disimpan sebagai hash sha256.
- Tabel `worker` global (tanpa RLS). `tenant_id` NULL berarti worker bersama, yang hanya boleh dibuat super admin. Satu worker memegang paling banyak satu job (`worker.job_id`).
- Engine yang terlalu tua ditolak dengan `WORKER_VERSION_UNSUPPORTED`, yang memakai kind baru `kernel.Outdated` dan dipetakan ke HTTP 426.
- Lease 60 dtk, heartbeat 10 dtk, worker offline setelah 60 dtk tanpa kabar. Reaper berjalan tiap 15 dtk di bawah advisory lock, jadi aman dengan banyak instans API.
- Retry: backoff `30s·2^(n-1)`, maksimal 3 percobaan. `E_MEDIA_UNSUPPORTED`, `E_TOO_SHORT`, `RECIPE_INVALID` dan `retryable:false` tidak diulang. `released` (SIGTERM) mengembalikan jatah percobaan.
- Worker mengunduh dan mengunggah langsung ke storage lewat URL bertanda tangan (TTL 2 jam). `MINIO_PUBLIC_ENDPOINT` harus berisi skema dan host yang bisa dijangkau worker.

## D34 · Klaim per workspace dengan RLS tetap aktif (M5)

`ClaimJob` memakai `FOR UPDATE SKIP LOCKED` dengan urutan `priority + umur/10 menit`. Klaim mencoba setiap workspace yang boleh dilayani worker, masing-masing dalam tx tenant-nya sendiri, sehingga RLS tidak pernah dimatikan. Workspace dicoba berurutan menurut id. ponytail: untuk banyak workspace dengan worker bersama, ganti dengan urutan round-robin.

## D35 · Job per tahap, artefak di S3 (M5)

- Kind: `source.download`, `analysis.prepare`, `analysis.transcribe` (per chunk), `analysis.vision`, `analysis.align`, `moments.suggest`, `render.final`.
- `dedup_key` dengan indeks unik parsial yang mengecualikan FAILED/CANCELED: tahap yang sudah selesai tidak pernah jalan dua kali, sedangkan tahap yang gagal bisa diulang.
- Analisis dipakai ulang per `source + baris engine "0.1"`.
- Artefak disimpan di `analysis/private/<tenant>/<analysis>/…` dan `renders/private/<tenant>/<run>/<clip>/clip.mp4|srt`.
- Batas durasi video link diperiksa di job `source.download`, bukan sebelum enqueue. Durasi baru diketahui setelah yt-dlp membaca metadata, jadi ini menyimpang dari A8 semula.
- Transkripsi masih memakai whisper lokal di worker. `TranscriberAdapter` jarak jauh menyusul.

## D36 · Antrean adil per workspace (M5)

`runsPerUser` (bawaan 2) dan `runsPerInstall` (bawaan 20) diatur di Settings. Batas "install" dihitung per workspace. Penerimaan diserialkan dengan xact lock. Run yang melebihi batas tetap `QUEUED` dan diterima oleh reaper.

## D37 · Outbox minimal (M5)

`outbox_event` ditulis dalam tx yang sama dengan perubahan status. Dispatcher untuk sementara hanya menandai baris dan menulis log. Webhook dan notifikasi menjadi konsumen di fase berikutnya.

## D38 · Batal dan selesai terlambat (M5)

- Job yang masih antre langsung menjadi CANCELED. Job yang sedang jalan mendapat `cancel_requested`, dan heartbeat mengembalikan `cancel: true`.
- Run selesai menjadi CANCELED setelah tidak ada job aktif. `complete` yang datang terlambat ditolak dengan 409 `JOB_LEASE_LOST` dan hasilnya dibuang.
- Analisis yang hanya dipakai run itu ikut dibatalkan. Akibatnya, run baru pada sumber yang sama dalam sekitar 10 dtk setelah pembatalan bisa gagal; cukup ulangi run-nya.

## D39 · Progres langsung lewat SSE + LISTEN/NOTIFY (M6)

- Trigger `nara_run_notify` (migrasi 00005) memanggil `pg_notify('nara_run', …)` setiap ada perubahan di `clip_run`, `run_clip` dan `jobs`. Job tahap analisis yang tidak terikat run mengirim `a:<analysis_id>`.
- Setiap instance API memegang satu koneksi `LISTEN` (`jobs/infrastructure.Hub`), bukan satu per klien.
- `GET /runs/:id/events` mengirim `RunView` lengkap saat tersambung dan setelah setiap perubahan, paling sering 1× per detik, dengan `: ping` tiap 15 detik.
- Stream ditutup sendiri setelah ±50 detik, karena `WriteTimeout` server 60 detik juga berlaku untuk stream. Klien menyambung ulang dan langsung menerima keadaan terkini, jadi tidak ada event yang hilang. Saat server mati, Hub menutup semua stream.
- Dashboard memakai `fetch` + `ReadableStream` karena `EventSource` tidak bisa mengirim bearer token. Bila stream gagal tiga kali, dashboard beralih ke polling.

## D40 · ZIP oleh worker, di-cache per hash klip (M6)

- `bundle_hash` = sha256 atas (id klip, kunci video, resep) dari semua klip `READY`.
- `POST /runs/:id/bundle` membalas `200 READY` + URL bila ZIP dengan hash itu sudah ada. Bila belum, server membuat job `bundle.zip` (dedup per hash) dan membalas `202 PENDING`.
- Worker mengemas `clip-NN.mp4`, `clip-NN.srt` dan `clip-NN.recipe.json`. Video disimpan apa adanya (`STORED`) karena sudah terkompresi.
- ZIP dihapus reaper setelah 7 hari atau saat run dihapus. Klip yang diulang mengubah hash, sehingga ZIP lama tidak dipakai lagi.

## D41 · Ulangi dengan pengaturan lain (M6)

- `POST /runs/:id/rerun` membuat run baru dengan `parent_run_id`, di sumber dan analisis yang sama, sehingga transkrip dan analisis tidak pernah diulang.
- Bila jumlah, durasi dan bahasa sama (yang berubah hanya rasio atau gaya caption), `moments.suggest` menerima `candidates` dari run asal. Mesin melewati pemilihan momen dan pemanggilan LLM, lalu hanya membangun ulang resep.
- Resep tetap dibuat mesin, bukan ditambal server, karena crop reframe bergantung pada jejak wajah.
- Ulangi klip (`POST /run-clips/:id/retry`) dan rerun membuka kembali run tanpa melewati penerimaan antrean adil. ponytail: batas antrean bisa terlewati sedikit; ikutkan ke `admit` bila ternyata disalahgunakan.

## D42 · Hapus proses (M6)

`DELETE /runs/:id` hanya untuk run yang sudah selesai atau masih `QUEUED` tanpa job aktif; selain itu dibalas `409 RUN_ACTIVE`.

Yang terjadi saat hapus:
- baris run dan klip dihapus, beserta job-nya (cascade);
- objek MP4, SRT dan ZIP dihapus dari storage;
- run turunan tetap ada, dengan `parent_run_id` menjadi NULL;
- sumber dan analisis tetap ada.

Hapus per klip tidak ada di Fase 1.

## D43 · Bawaan klip di Settings (M6)

`clipDefaults` (10 klip, 30–60 dtk, 9:16, `karaoke-tebal`, bahasa otomatis) disimpan di Settings dan menggantikan konstanta domain. Field yang tidak dikirim `POST /runs` memakai bawaan ini, sedangkan `rerun` memakai pengaturan run asal. `language: "auto"` sama dengan null.

Agar setiap peran bisa mengisi form, `clipDefaults` dan flag `urlDownload` juga dikembalikan oleh `/settings/public`. Tiga preset gaya caption memakai nama mesin: `karaoke-tebal`, `kotak`, dan `bersih` ("minimal" di PRD).

## D44 · Backup & restore (M7)

- `api backup --out FILE` menjalankan `pg_dump --format=custom`. Berkas ditulis ke `.part` dulu, lalu di-rename.
- `api restore --in FILE --confirm` mengalirkan `pg_restore` (mode skrip) ke `psql --single-transaction`, dengan awalan `DROP SCHEMA public CASCADE; CREATE SCHEMA public`:
  - restore bersifat atomik, jadi tabel yang dibuat setelah backup tidak tertinggal;
  - role `nara_app` (tingkat cluster, tidak ikut dump) dibuat lebih dulu;
  - baris `SET transaction_timeout` dibuang dari pembuka skrip, karena pg 17+ mencetaknya dan Postgres 16 menolaknya;
  - bila dump berasal dari rilis lebih baru, perintah selesai dengan error; bila lebih lama, muncul peringatan untuk menjalankan `migrate`.
- Backup otomatis sebelum migrasi: `api migrate` mem-backup ke `BACKUP_DIR` bila ada migrasi tertunda pada skema yang sudah berisi, dan menyimpan 5 backup terakhir. `BACKUP_DIR` kosong mematikannya.
- Restore hanya lewat shell server. Akses shell = Super Admin (PRD Ops). Tidak ada tombol restore di dashboard. Jadwal backup memakai cron host.
- Image server pindah dari distroless ke `alpine:3.22` + `postgresql17-client` (non-root 65532). Selisih dengan boilerplate ini memang diperlukan, karena distroless tidak punya `pg_dump`.

## D45 · URL bertanda tangan untuk worker 60 menit (M7)

`urlTTL` turun dari 2 jam ke 60 menit sesuai PRD §6.7. Tidak perlu terbit ulang lewat heartbeat:
- input diunduh tepat setelah klaim;
- URL unggah dibuat sesuai permintaan (`POST /worker/v1/jobs/:id/uploads`) setelah tahap selesai;
- S3 hanya memeriksa masa berlaku saat permintaan dimulai.

Jadi render yang lama tidak pernah memegang URL kedaluwarsa.

## D46 · Penyapu artefak yatim (M7)

Sweeper penyimpanan (M4) kini juga memeriksa `analysis/private/<tenant>/` dan `renders/private/<tenant>/`. Objek yang lebih tua dari 24 jam dihapus bila:
- analisis atau run pemiliknya sudah tidak ada, atau
- objek itu ZIP `bundle-*.zip` yang bukan `bundle_key` run saat ini.

Kunci yang formatnya tidak dikenal dibiarkan.

## D47 · Versi tunggal & rilis (M7)

- Berkas `VERSION` di root adalah versi tunggal untuk engine, admin, spesifikasi OpenAPI, dan image. Konsistensinya dicek `make version-check`.
- Image ada di GHCR (`nara-clipper-server|web|worker`, tag `<v>`, `<v>-cuda`). Tag mengambang `latest` dan `cuda` hanya untuk rilis stabil.
- Setiap rilis disertai SBOM SPDX, tanda tangan cosign keyless, dan pemindaian Trivy.
- Perintah pasang worker di dashboard memakai `nara-clipper-worker:cuda` (PRD §8.2: server tanpa GPU + worker GPU).
- Engine belum dipublikasikan ke PyPI; CLI dipasang dengan `uv tool install git+…#subdirectory=engine`.
- Tag `v1.0.0` dan merge ke `main` menunggu izin eksplisit pemilik.

## D48 · Situs proyek (M7)

`fe/apps/site` dibangun dengan Astro + Starlight:
- docs berbahasa Inggris, beranda dalam ID + EN;
- referensi skema resep dibuat saat build dari `schema/recipe/v1.schema.json`;
- token `--nc-*` dipakai lewat `nc-tokens.css`.

Workflow GitHub Pages sudah disiapkan tetapi hanya `workflow_dispatch` sampai repo publik.

## D49 · Situs proyek pindah ke repo sendiri

Menggantikan lokasi di D48. Situs dipindah dari `fe/apps/site` ke repo terpisah `rekanara/nara-clipper-site` (riwayat git ikut).
- Wajib statis: `output: "static"`, hasil build hanya HTML/CSS/JS dan aset web; cek `scripts/check-static.mjs` menggagalkan build bila ada yang lain.
- `nc-tokens.css` dan `schema/recipe/v1.schema.json` disalin ke repo situs. Sumber kebenaran skema tetap di repo ini; setelah perubahan resep, jalankan `scripts/sync-schema.sh` di repo situs.
- CI ikut pindah; repo ini tidak lagi membangun situs.
- Hosting: VPS dengan Coolify di `https://clipper.rekanara.id`, dari `Dockerfile` (build Astro, disajikan nginx). Tidak memakai GitHub Pages.

## D50 · Banyak provider AI: koneksi, rantai model, round robin

Memperluas PRD §4.18 (satu provider per workspace). Plan: `docs/plan/M7b-ai-provider-chain.md`.
- Dua tabel ber-RLS:
  - `ai_connection`: protokol, base URL, kunci terenkripsi, hint;
  - `ai_model`: koneksi, tugas, model, prioritas, aktif, `last_used_at`.

  `ai_provider` dipindahkan datanya lalu di-drop di migrasi yang sama. Ini boleh karena belum ada rilis; setelah v1.0 berlaku expand → contract.
- Rantai disusun server saat job `moments.suggest` di-claim. Dari grup prioritas terkecil, model yang paling lama tidak dipakai jalan lebih dulu (round robin per prioritas). Urutannya: sisa grup itu, lalu grup berikutnya.
- Fallback di worker:
  - gagal hubung → model berikutnya untuk sisa video;
  - JSON rusak setelah 2 kali ulang → model berikutnya untuk bagian itu saja;
  - heuristik hanya bila semua model gagal.

  Ini memperluas PRD §6.3 aturan 2.
- `params.llm` menjadi `params.llms` (array). Run mencatat `moments_model` dan `moments_fallback`, dan halaman hasil menampilkannya.
- Uji koneksi berjalan lewat worker (job `llm.ping`), bukan dari server, karena yang diuji adalah jaringan worker.
- Endpoint `/ai-providers` diganti `/ai-connections` dan `/ai-models`. Permission tetap `aiProviders.manage`.
- Peringatan `W_LLM_FALLBACK` dipakai bila sebuah model dilewati tetapi momen tetap dipilih LLM. `E_LLM_UNAVAILABLE`/`E_LLM_INVALID` hanya muncul bila hasil akhirnya heuristik. Tabel API PRD §8 masih menulis `GET/PUT /ai-providers`; keputusan ini yang berlaku.

## D51 · Pembicara aktif dan pilihan layout (M8)

- Pembicara aktif dideteksi dengan **LR-ASD** (kode MIT) memakai bobot **AVA** (`pretrain_AVA.model`, commit `1b6dcd2d`). Bobot TalkSet lebih akurat tetapi tidak dipakai, karena data latihnya (LRS3, VoxCeleb2) berlisensi riset dan pertanyaan redistribusi komersial ke penulis belum dijawab.
- Model diekspor ke ONNX sekali dan diunduh engine dengan checksum; runtime memakai `onnxruntime`, tanpa torch. Ini menggantikan M3 A7 (wajah terbesar) dan memenuhi PRD 6.4 (wajah yang bicara disorot).
- Pengaturan `layout` per proses: `auto` (default), `speaker`, `stack`, `full`. `auto` mengikuti pembicara dan memakai `stack` di bagian yang bersahut-sahutan (≥ 3 pergantian dalam 10 s). Durasi tampil minimal 1,5 s, pergantian dengan potongan tegas.
- Skema resep mendapat tipe layout `stack` (`top`, `bottom`). Perubahannya aditif, `version` tetap 1, migrator v1→v1 identitas. `stack` hanya untuk 9:16 dan 4:5; rasio lain turun ke `speaker`. Ini memajukan "dua pembicara bertumpuk" dan "layout per segmen" dari Fase 2 PRD 4.4 ke v1.1.

## D52 · Versi 1.1: worker wajib 1.1, analisis 1.0 tetap dipakai

- `EngineLine` naik ke `1.1`: server 1.1 hanya menerima worker 1.1.x. Worker 1.0 tidak mengenal `layout` dan pembicara aktif, jadi kalau dibiarkan, klipnya diam-diam kembali mengikuti wajah terbesar. Worker lama mendapat `WORKER_VERSION_UNSUPPORTED` ("minimum engine 1.1.0").
- Kunci analisis dipisah menjadi `AnalysisLine` (tetap `1.0`). Bentuk artefak tahap tidak berubah di 1.1: pembicara aktif dihitung saat resep dibuat dari `work.mp4` dan `faces.json` yang sudah ada, potongan kata Whisper disambung dan bendera layar dikoreksi saat resep dibuat. Jadi video lama tidak ditranskrip ulang setelah upgrade. `AnalysisLine` hanya naik kalau artefak tahap berubah bentuk.
- Dipilih pemilik 2026-12-15 lewat picker; tag `v1.1.0` dibuat setelah PR rilis di-merge.

