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
