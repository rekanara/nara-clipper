# M1 — Analisis

Status: **dieksekusi** (semua asumsi dikonfirmasi 2026-12-11 lewat chat; A5: whisper dulu, A12: data diunduh user, A3: turbo GPU / small CPU) · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Mesin inti bisa menganalisis satu video sekali dan menyimpan hasilnya sebagai berkas: media yang dinormalisasi, transkrip per kata, adegan, jejak wajah, dan sinyal audio. Semua lewat `naraclipper analyze`, tanpa server, dan bisa jalan tanpa jaringan setelah model ada di cache.

Rujukan: §4.2 (analisis), §6.3 (`core.media`, `core.transcribe`, `core.vision`, `core.signals`), §6.4 (pipeline per tahap, tahap `probe` sampai `signals`, kode galat, keamanan berkas tidak tepercaya, determinisme, kerangka evaluasi, target kinerja), §8.1 M1, §8.3 (Bahasa Indonesia, Masukan kotor, Lanjut dari titik gagal, Halusinasi & timestamp, Berkas berbahaya, Offline).

Di luar M1: momen, reframe, resep, render (M2–M3), server dan worker (M4–M5), tawa/tepuk tangan, diarization, kamus istilah (Fase 2).

## 2. Temuan

| Area | Kondisi | Dampak |
|---|---|---|
| `engine/` | Hasil M0: `cli` (argparse, `doctor`), `core.recipe`, `eval`, fixture sintetis | Tahap M1 ditambahkan sebagai subpaket `core.*` |
| FFmpeg lokal (8.1) | Ada `scdet`, `silencedetect`, `ebur128`, `tonemap`, `libx264`, `h264_videotoolbox`; **tidak ada `zscale`** (butuh libzimg) | HDR → SDR yang benar butuh `zscale`; build FFmpeg di image worker harus menyertakan zimg; test HDR dilewati bila filter tidak ada |
| Data uji | Audio set uji Indonesia, klip ber-wajah & ber-ucapan, set emas masih `pending` (catatan M0) | Baseline WER dan test wajah butuh data ini (A12) |
| Server/dashboard | Tidak disentuh | — |

## 3. Asumsi

| # | Asumsi | Status |
|---|---|---|
| A1 | **Pipeline per tahap** dengan artefak di disk: `probe` → `normalize` → `vad` + `chunk` → `transcribe` (per potongan) → `align` → `vision` → `signals`. Kunci cache tiap tahap = sha256(hash masukan + versi mesin + versi model + config). Cache di `NARACLIPPER_CACHE` (default `~/.cache/naraclipper`). Tahap/potongan yang kunci cachenya sudah ada tidak dijalankan ulang, sehingga lanjut dari titik gagal gratis. | dikonfirmasi |
| A2 | **Keluaran `naraclipper analyze video.mp4 --out DIR`**: `media.json` (probe + info salinan kerja), `transcript.json` (segmen + kata + bahasa per segmen + tanda alignment), `scenes.json`, `faces.json`, `signals.json`, `warnings.json`, plus `work.mp4` dan `proxy.mp4`. Bentuk JSON-nya didokumentasikan sebagai JSON Schema di `schema/analysis/` (bukan bagian kontrak resep, jadi tanpa bangkitan Go/TS di M1). | dikonfirmasi |
| A3 | **Transkrip**: `faster-whisper` (MIT) dengan model default `large-v3-turbo` (GPU) dan `small` di CPU, dipilih otomatis per perangkat dan bisa diganti. Bahasa per segmen dari deteksi whisper per potongan. Adapter cloud OpenAI-compatible (`/audio/transcriptions`, `timestamp_granularities=word`) memakai `urllib` stdlib, kunci dari env. | dikonfirmasi |
| A4 | **VAD**: Silero VAD yang sudah dibawa `faster-whisper` (onnx, MIT), tanpa dependensi tambahan. Potongan ~10 menit dipotong di jeda terdekat, tumpang tindih 5 detik (PRD 6.4). | dikonfirmasi |
| A5 | **Penyelarasan kata (align)**: M1 memakai timestamp kata dari `faster-whisper` (DTW cross-attention) dan mengukur median selisihnya. Penyelarasan paksa wav2vec2 (butuh PyTorch ~2 GB dan model berlisensi jelas untuk Indonesia) **baru ditambahkan bila target ≤ 80 ms tidak tercapai**. Tahap `align` tetap ada sebagai antarmuka dan menandai kata yang timestamp-nya tidak diselaraskan ulang. Ini menyimpang dari PRD 6.4 dan dicatat di `decisions.md`. | dikonfirmasi |
| A6 | **Adegan**: filter FFmpeg `scdet` (tanpa dependensi Python baru), ambang default 10 dan bisa diatur. PySceneDetect hanya dipertimbangkan bila presisi di set emas buruk. | dikonfirmasi |
| A7 | **Wajah**: detektor OpenCV **YuNet** (`opencv-python-headless`, Apache-2.0; model ±230 KB, Apache-2.0, diunduh dengan checksum), sampel 5 fps (10 fps ±1 dtk di sekitar potongan adegan), pelacak IoU sederhana buatan sendiri, interpolasi linear antar sampel. Ringkasan per adegan: jumlah wajah, wajah dominan, dan apakah adegan berupa layar/presentasi (heuristik: tepi teks tinggi + wajah kecil/tidak ada). Model InsightFace/RetinaFace tidak dipakai karena lisensi non-komersial. | dikonfirmasi |
| A8 | **Sinyal audio**: energi RMS per 100 ms dan daftar jeda (dari `silencedetect` / VAD), dihitung dengan `numpy` dari PCM hasil FFmpeg. | dikonfirmasi |
| A9 | **Normalisasi angka & singkatan** ditulis sendiri (aturan + tabel), dijalankan pada teks kata tanpa mengubah timestamp; kata asli disimpan di field `raw`. Lulus semua kasus `fixtures/id-testset/normalization.json`. | dikonfirmasi |
| A10 | **Filter halusinasi** sesuai PRD 6.4: buang segmen di luar peta ucapan VAD, frasa berulang ≥ 3×, `compression_ratio` > 2,4, `avg_logprob` < −1,0, `no_speech_prob` > 0,6, dan daftar frasa umum ("terima kasih telah menonton", "subtitle by …") di `core/transcribe/hallucinations.txt`. Ambang bisa diatur. | dikonfirmasi |
| A11 | **Keamanan & sumber daya**: FFmpeg dijalankan dengan `-protocol_whitelist file,pipe` dan format masukan dari hasil probe; jenis berkas dideteksi dari magic bytes. Tiap tahap di subproses dengan batas waktu dan batas memori (`resource.setrlimit` di Linux; di macOS hanya batas waktu), di direktori sementara yang selalu dihapus. Isolasi jaringan penuh (namespace) diserahkan ke image worker di M5. | dikonfirmasi |
| A12 | **Data uji**: test CI memakai model `tiny` yang di-cache di GitHub Actions (diunduh sekali, test jalan dengan `HF_HUB_OFFLINE=1`). Baseline WER Indonesia dan test wajah butuh klip nyata. Usulan: kamu unduh 20–30 klip Common Voice Indonesia (CC0) dan 1–2 klip video ber-wajah CC0/CC-BY; skrip M1 menghitung sha256 dan mengisi manifest. Sampai data ada, test terkait dilewati dengan alasan jelas. | dikonfirmasi |
| A13 | **Dependensi baru engine**: `faster-whisper`, `numpy`, `opencv-python-headless`, `huggingface_hub` (unduh model + verifikasi sha256 bawaan hub, revisi model dipin). Semua lolos `check-licenses`. | dikonfirmasi |
| A14 | **Kode galat** M1 (`E_MEDIA_UNSUPPORTED`, `E_MEDIA_CORRUPT`, `E_NO_SPEECH`, `E_RESOURCE_LIMIT`) didefinisikan sebagai enum di `core.errors`; peringatan dikumpulkan di `warnings.json`, galat fatal → kode keluar CLI ≥ 10 sesuai PRD 6.5. | dikonfirmasi |

## 4. Langkah kerja

1. `core.errors`, `core.cache` (kunci + direktori kerja sementara + subproses berbatas), `core.ffmpeg` (pemanggil FFmpeg/ffprobe aman).
2. `core.media`: probe (magic bytes, stream, rotasi, HDR, trek audio), normalize (fps tetap, H.264 GOP 1 dtk, AAC 48 kHz stereo, rotasi, HDR → SDR bila `zscale` ada, trek ucapan terbanyak, tandai rentang rusak), proxy 540p, ekstraksi audio 16 kHz mono.
3. `core.transcribe`: VAD + chunk, adapter `TranscriberAdapter` (faster-whisper, OpenAI-compatible), sambung potongan + buang kata ganda di tumpang tindih, filter halusinasi, normalisasi angka, tahap `align` (A5).
4. `core.vision`: `scdet`, YuNet + pelacak + interpolasi, ringkasan per adegan.
5. `core.signals`: RMS + jeda.
6. `naraclipper analyze` + `schema/analysis/*.schema.json` + validasi keluaran.
7. Eval: baseline WER & selisih timestamp di `docs/eval/` (bila data A12 ada).
8. CI: cache model `tiny` + YuNet, test offline.

## 5. Berkas/modul yang disentuh

Baru: `engine/src/naraclipper/core/{errors,cache,ffmpeg}.py`, `core/media/`, `core/transcribe/`, `core/vision/`, `core/signals/`, `cli/analyze.py`, `schema/analysis/`, test per modul. Diubah: `engine/pyproject.toml`, `uv.lock`, `cli/__init__.py`, `.github/workflows/ci.yml`, `fixtures/make.sh` (fixture tambahan: dua trek audio, berkas rusak di tengah, hening panjang), `docs/decisions.md`.

## 6. Perubahan skema

- Database: tidak ada.
- Resep: tidak ada.
- Baru: JSON Schema keluaran analisis (`schema/analysis/`), versi 1.

## 7. Test & kriteria terima

- Masukan kotor (fixture): VFR → fps tetap; rotasi 90° diterapkan; dua trek audio → trek ucapan dipilih; tanpa audio → `E_NO_SPEECH`; rusak di tengah → lanjut + `E_MEDIA_CORRUPT`; teks berekstensi `.mp4` → `E_MEDIA_UNSUPPORTED`; HDR → SDR (dilewati bila `zscale` tidak ada).
- Berkas berbahaya: playlist HLS yang menunjuk alamat internal ditolak sebelum diproses.
- Lanjut dari titik gagal: proses dihentikan setelah potongan ke-k; jalan ulang tidak mengulang potongan 1..k, hasil akhir identik.
- Halusinasi: hening panjang dan musik tanpa vokal tidak menghasilkan teks.
- Normalisasi: semua kasus `normalization.json` lulus.
- Adegan: fixture `scenes.mp4` menghasilkan potongan di 2 dtk dan 4 dtk (± 1 frame).
- `naraclipper analyze` pada fixture lulus validasi `schema/analysis/` dan jalan dengan `HF_HUB_OFFLINE=1`.
- Baseline WER Indonesia dan median selisih timestamp kata tercatat di `docs/eval/` (butuh data A12).

## 8. Risiko

- `zscale` tidak ada di banyak build FFmpeg; HDR → SDR tanpa zimg hasilnya pucat. Image worker harus memakai build FFmpeg yang menyertakan zimg.
- Timestamp kata whisper bisa meleset > 80 ms pada ucapan cepat; bila begitu, A5 berubah menjadi tugas wav2vec2 + PyTorch (image worker membengkak).
- Model whisper `small` di CPU lambat (±1× waktu nyata di laptop); target ≥ 10× hanya untuk GPU.
- Kualitas deteksi wajah YuNet pada wajah kecil/miring (gaming facecam) perlu diukur di M3.
- Tanpa data uji nyata (A12), kualitas transkrip Indonesia belum bisa dibuktikan di M1.

## 9. Catatan eksekusi

- Selesai: `core.errors`, `core.ffmpeg` (sniff magic bytes, `-protocol_whitelist file,pipe`, streaming frame), `core.cache` (kunci tahap, build atomik, proses terisolasi), `core.media`, `core.transcribe` (VAD, potongan, merge, filter halusinasi, angka, adapter faster-whisper & OpenAI-compatible), `core.vision`, `core.signals`, `core.analyze`, `naraclipper analyze`, `schema/analysis/v1.schema.json`, `naraclipper.eval.testset` (impor Common Voice + baseline WER). Keputusan di `docs/decisions.md` D13–D16.
- 71 test lulus lokal; CI memasang FFmpeg dan meng-cache model YuNet.
- Uji manual (tidak di-commit): suara TTS macOS bahasa Indonesia 11,6 dtk → transkrip benar dengan model `small`, "25 ribu" → "25.000", "10 persen" → "10%"; jalan ulang offline dari cache 0,6 dtk dengan hasil identik.
- **Belum**: baseline WER & selisih timestamp (butuh data A12: `python -m naraclipper.eval.testset import-cv <dir>` lalu `baseline`), test wajah pada video ber-wajah nyata, test halusinasi dengan whisper pada musik/hening di tengah ucapan, HDR → SDR nyata (FFmpeg lokal tanpa `zscale`). Tidak ada test whisper di CI karena belum ada fixture ucapan berlisensi.
