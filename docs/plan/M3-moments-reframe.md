# M3: Momen, reframe & `auto`

Status: **asumsi dikonfirmasi 2026-12-11 (A1 SDK resmi anthropic, A2 heuristik offline sebagai default, A7 wajah terbesar, sisanya sesuai plan)** · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Dari hasil `analyze` (M1) sampai folder klip jadi (M2) dengan satu perintah. Mencakup:

- pemilihan momen lewat LLM atau heuristik offline;
- batas kalimat utuh;
- judul dan hashtag;
- jalur kamera otomatis dari jejak wajah;
- pemilihan layout dasar;
- hasil sebagian bila ada klip yang gagal;
- `naraclipper moments` dan `naraclipper auto`.

Rujukan: §4.0 (alur satu klik, nilai bawaan), §4.3, §4.4, §4.16 (`auto`, `moments`), §6.3 `core.moments` / `core.reframe`, §6.4 (tahap `moments`, aturan pemilihan momen 1–5, aturan reframe saat wajah lemah, `E_LLM_*`, `E_FACE_NONE`, `E_TOO_SHORT`), §8.1 M3, dan §8.3 (Batas kalimat, Reframe, Model bahasa, Reframe cadangan, Hasil sebagian, Offline).

Di luar M3: server, worker dan antrean (M4–M5); diarization dan pembicara aktif (Fase 2); auto-parts dan hook (Fase 2); profil kampanye (Fase 3).

## 2. Temuan

| Area | Kondisi | Dampak |
|---|---|---|
| Analisis M1 | `transcript.json` (kata + ms + bahasa per segmen), `scenes.json` (potongan, jumlah wajah, `screen`), `faces.json` (track, kotak 0..1, skor), `signals.json` (energi per 100 ms, jeda) | Cukup untuk momen dan reframe; tidak ada data gerak bibir (landmark YuNet tidak disimpan) |
| Resep & render M2 | `camera.keyframes` (cx, cy, zoom), `layout`, `meta.title/hashtags`, `provenance.moment_id`; render, cache, dan SRT sudah ada | **Tidak perlu mengubah skema resep** |
| Transcriber M1 | `OpenAICompatible` memakai urllib (tanpa SDK) | Adapter LLM OpenAI-compatible mengikuti pola yang sama |
| Eval M1 | `precision_at_k`, `cut_mid_sentence` sudah ada; set emas belum ada (menunggu data dari Anda) | Dipakai di test; Precision@10 diukur setelah set emas tersedia |
| Fixture | Tidak ada video berwajah/berucapan yang boleh di-commit | Test reframe dan momen memakai analisis sintetis (JSON) + `scenes.mp4` |

## 3. Asumsi

| # | Asumsi | Status |
|---|---|---|
| A1 | **`LlmAdapter`, dua implementasi.**<br>• `openai`: chat completions OpenAI-compatible lewat urllib. Mencakup Ollama, vLLM, LM Studio, Groq, OpenRouter, OpenAI. Memakai `response_format` JSON schema bila didukung, `temperature: 0`, dan `seed` tetap.<br>• `claude`: Messages API lewat **SDK resmi `anthropic`** (MIT, dependensi baru). Bisa diarahkan ke endpoint Claude-compatible lewat `base_url`. Default model `claude-opus-5-5`, structured output `output_config.format` (json_schema), effort `medium`. Model ini tidak menerima `temperature`; reproduksibilitas dijaga oleh cache tahap. Server-side refusal fallback (`fallbacks: "default"`) diaktifkan.<br>• Konfigurasi lewat `--llm claude[:model]` / `--llm openai:model@URL` atau env `NARACLIPPER_LLM`. Kunci API dibaca dari `ANTHROPIC_API_KEY` (atau `ant auth login`) / `NARACLIPPER_LLM_API_KEY`. | dikonfirmasi |
| A2 | **Tanpa konfigurasi LLM, mode heuristik dipakai** (offline, tanpa jaringan). LLM hanya dipakai bila dipilih secara eksplisit. Setara flag `llm_moments`: CLI tanpa `--llm` = off. | dikonfirmasi |
| A3 | **Pembagian & prompt.**<br>• Transkrip dibagi per ±8 menit dengan tumpang tindih 1 menit.<br>• Prompt bahasa Indonesia ada di `core/moments/prompts/` dan bisa diganti lewat `--prompt FILE`.<br>• Transkrip dikirim sebagai baris `[id] mm:ss teks` di dalam penanda `<transkrip_tidak_tepercaya>` dengan instruksi bahwa isinya hanya data.<br>• Model mengembalikan `{candidates: [{start_id, end_id, score 0–100, reason, quote, title, hashtags}]}`. Rujukan pakai **ID kalimat**, bukan ms, supaya rentang selalu ada di transkrip.<br>• JSON rusak diulang maks 2× dengan pesan galatnya, lalu bagian itu memakai heuristik (`E_LLM_INVALID`). Model tidak terjangkau: seluruh proses memakai heuristik (`E_LLM_UNAVAILABLE`), hasil ditandai. | dikonfirmasi |
| A4 | **Validasi & peringkat.**<br>• Kandidat ditolak bila ID di luar bagian, atau kutipan tidak cocok dengan teks rentang (kecocokan kata setelah normalisasi, rasio ≥ 0,8).<br>• Kandidat yang tumpang tindih > 50% (dari yang lebih pendek) digabung; skor tertinggi dipakai.<br>• Peringkat global berdasarkan skor; seri diputus oleh skor heuristik.<br>• Judul dan hashtag ditulis dalam bahasa dominan klip. | dikonfirmasi |
| A5 | **Batas kalimat.**<br>• Kalimat = segmen transkrip, dipecah lagi di tanda baca akhir atau jeda > 700 ms.<br>• Klip selalu mulai di awal kalimat dan berakhir di akhir kalimat, ditambah ruang 150 ms (tidak melewati kata berikutnya).<br>• Durasi disesuaikan ke rentang target (default 30–60 s) dengan menambah/mengurangi kalimat utuh. Bila tidak mungkin (satu kalimat > maks), kandidat dibuang.<br>• Test: `cut_mid_sentence = 0`. | dikonfirmasi |
| A6 | **Heuristik.**<br>• Jendela kalimat-utuh sepanjang target digeser per kalimat, lalu diberi skor: energi audio relatif (z-score), kepadatan kata per detik, kata pemicu (daftar id/en: "ternyata", "rahasia", "kenapa", "jangan", angka/uang, kalimat tanya), dan penalti jeda panjang.<br>• Judul = kalimat terkuat dipotong ±60 karakter. Hashtag = 3 kata benda/istilah paling sering di luar stopword.<br>• Tanpa ucapan (`E_NO_SPEECH`): jendela berdasarkan energi dan adegan. | dikonfirmasi |
| A7 | **Jalur kamera.**<br>• Per adegan: satu wajah → track itu. ≥ 2 wajah → **wajah terbesar** (gerak bibir belum ada datanya, Fase 2); pergantian wajah antar adegan memakai potongan tegas.<br>• Pusat kamera dihaluskan dengan zona mati 6% lebar dan batas geser 25% lebar/detik. Bila skor deteksi rendah (< 0,7): zona mati 12% dan geser maks 8%/detik.<br>• Di potongan adegan, kamera melompat (keyframe di `t-1` dan `t`). Keyframe disederhanakan, maks ±2 per detik. Zoom tetap 1.<br>• Posisi dijepit supaya wajah tidak terpotong tepi > 10%. Wajah yang hilang sementara: posisi terakhir ditahan maks 1 s, lalu kembali ke tengah. | dikonfirmasi |
| A8 | **Layout per klip** (satu layout per klip di Fase 1; per segmen di Fase 2), dipilih dari adegan yang paling dominan di rentang klip:<br>• layar + wajah kecil (< 4% luas) → `screen_facecam` (facecam = kotak wajah diperbesar 2,5×, layar = seluruh frame);<br>• layar tanpa wajah atau tanpa wajah sama sekali → `full_blur` (`E_FACE_NONE` sebagai peringatan);<br>• selain itu → `crop_follow`. | dikonfirmasi |
| A9 | **CLI.**<br>• `naraclipper moments ANALYSIS_DIR --out moments.json [--clips 10] [--min 30 --max 60] [--llm …]`<br>• `naraclipper auto VIDEO --out DIR [--clips 10] [--min 30 --max 60] [--aspect 9:16] [--style karaoke-tebal] [--language] [--llm …]` menjalankan analyze → moments → resep → render tiap klip.<br>• Keluaran: `DIR/clip-01.{mp4,srt,json}` + `DIR/result.json` (urut skor: judul, alasan, durasi, status, kode galat dan peringatan).<br>• Klip yang gagal tidak menghentikan klip lain. Exit 2 bila ada peringatan/klip gagal.<br>• Video lebih pendek dari durasi minimal: satu klip dari seluruh video (`E_TOO_SHORT`).<br>• Mengulang dengan pengaturan lain memakai ulang cache analisis. | dikonfirmasi |
| A10 | **Format momen** `schema/moments/v1.schema.json` (seperti skema analisis M1, bukan kontrak resep): start/end ms, skor, alasan, kutipan, judul, hashtag, metode (`llm`/`heuristic`), model. Resep: `provenance.created_by = "ai"`, `moment_id = "mom_<hash>"`. **Tidak ada perubahan skema resep.** | dikonfirmasi |
| A11 | **Test** (tanpa memanggil LLM sungguhan di CI; adapter palsu yang skrip-nya ditentukan):<br>• JSON rusak → ulang → heuristik; rentang di luar transkrip dan kutipan palsu ditolak; model mati → `E_LLM_UNAVAILABLE`; transkrip berisi kalimat injeksi tidak mengubah format/aturan (keluaran tetap divalidasi).<br>• Batas kalimat `cut_mid_sentence = 0`.<br>• Reframe pada jejak wajah sintetis (wajah bergerak, potongan adegan, tanpa wajah, tiga wajah, layar): wajah di dalam bingkai ≥ 95% frame, tidak terpotong > 10%.<br>• `auto` ujung ke ujung pada fixture dengan heuristik dan socket diblokir (offline); hasil sebagian dengan satu klip dibuat gagal.<br>• Uji manual dengan Claude sungguhan dijalankan lokal bila kunci tersedia, tidak di CI. | dikonfirmasi |

## 4. Langkah kerja

1. Skema `schema/moments/v1.schema.json` + test.
2. `core/moments`: kalimat & batas (A5), heuristik (A6), adapter (A1), pembagian + prompt + validasi + gabung + peringkat (A3–A4), cache tahap (kunci: transkrip + sinyal + pengaturan + model + hash prompt).
3. `core/reframe`: jalur kamera (A7), pemilihan layout (A8).
4. `core/recipe/build.py`: resep dari momen + reframe.
5. CLI `moments` dan `auto` (A9), hasil sebagian.
6. Test (A11), keputusan di `docs/decisions.md`, AGENTS.md.

## 5. Berkas/modul yang disentuh

- **Baru:** `engine/src/naraclipper/core/moments/` (`__init__`, `sentences`, `heuristic`, `llm`, `prompts/id.md`), `core/reframe.py`, `core/auto.py`, `schema/moments/v1.schema.json`, test baru.
- **Diubah:** `core/recipe/build.py`, `cli/__init__.py`, `core/errors.py` (bila perlu), `engine/pyproject.toml` (`anthropic`), `docs/decisions.md`, `AGENTS.md`.

## 6. Perubahan skema

- Resep: tidak ada.
- Baru: skema keluaran momen (artefak tahap, bukan kontrak server–mesin).
- Database: tidak ada.

## 7. Test & kriteria terima

Lihat A11. Ditambah: `naraclipper auto fixture.mp4 --out DIR` menghasilkan klip + `result.json` dan bisa diulang dari cache.

## 8. Risiko

- Kualitas momen heuristik terbatas; Precision@10 dan "klip layak tanpa edit" baru bisa diukur setelah set emas tersedia.
- Wajah terbesar ≠ pembicara aktif; podcast dua orang bisa menyorot orang yang diam sampai diarization (Fase 2).
- Model lokal kecil sering mengeluarkan JSON rusak; jalur retry + heuristik menahan dampaknya.
- Claude Opus 5.5 tidak menerima `temperature`, jadi hasil bisa sedikit berbeda antar panggilan; cache tahap menjamin proses ulang dengan masukan sama memberi hasil sama.

## 9. Catatan eksekusi

- **Bukti dari test** (`engine/tests/test_moments.py`, `test_reframe.py`, `test_auto.py`):
  - Momen heuristik selalu kalimat utuh (`cut_mid_sentence = 0`), durasi dalam target, dan di-cache.
  - LLM: JSON rusak diulang 2× lalu jatuh ke heuristik (`E_LLM_INVALID`); rentang di luar transkrip dan kutipan palsu ditolak; model mati → `E_LLM_UNAVAILABLE` untuk seluruh proses; kalimat injeksi di transkrip tidak bisa menutup penanda data dan tidak mengubah format.
  - Bagian 8 menit dengan tumpang tindih ±1 menit; video terlalu pendek → satu klip utuh; tanpa ucapan → momen dari energi; heuristik tanpa koneksi jaringan.
  - Reframe: wajah bergerak ≥ 95% frame di dalam bingkai; potongan tegas di pergantian adegan; wajah terbesar dari tiga; deteksi lemah geser ≤ 8%/s; tanpa wajah → tengah + `full_blur` + `E_FACE_NONE`; layar + wajah kecil → `screen_facecam`.
  - `auto` ujung ke ujung offline (`NARACLIPPER_OFFLINE=1`): satu dari beberapa klip dibuat gagal → klip lain `READY`, klip gagal punya kode galat dan resepnya bisa dirender ulang sendiri.
- **Uji manual** dengan ucapan TTS bahasa Indonesia ±90 detik (macOS `say`, tidak di-commit), model `small`, heuristik:
  - Tiga klip, semua mulai di awal kalimat. Klip teratas: "Kenapa gaji naik tapi tetap kurang?".
  - Proses ulang dari cache ±15 detik.
  - Hashtag heuristik masih lemah (kata kerja seperti `#naik`).
- **Belum diuji dengan Claude sungguhan:** di mesin ini belum ada `ANTHROPIC_API_KEY` atau login `ant`. Jalur Claude diuji lewat adapter palsu saja.
- **Belum diukur:** Precision@10 dan "klip layak tanpa edit" menunggu set emas.
- Perbedaan dari plan dicatat di D22 (layar + wajah besar → `full_blur`, wajah-terpotong menang atas batas geser).
