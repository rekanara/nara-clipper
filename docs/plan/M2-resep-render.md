# M2 — Resep & render

Status: **asumsi dikonfirmasi 2026-12-11 (A1 Pillow, A2 font OFL dibundel, A3 tiga layout + ubah skema, sisanya sesuai rekomendasi)** · Branch: `dev-zidanfath`

## 1. Tujuan & rujukan PRD

Resep klip v1 lengkap (skema + validasi invarian + migrator kosong) dan render FFmpeg yang deterministik dari resep + salinan kerja: segmen, crop/kamera, layout, caption kata per kata, loudness, preset platform, encoder GPU dengan fallback CPU, plus SRT.

Rujukan: §1 B2/C (skema resep sumber tunggal, `schema_version`, migrator), §4.4 (rasio, jalur kamera, layout dasar), §4.5 (caption kata per kata, 3 preset, font berlisensi terbuka), §4.8 (render dari resep, GPU, cache hasil), §5.1–5.2 (dua sumbu waktu, contoh resep), §5.5 invarian 1–3, §6.3 `core.recipe`/`core.captions`/`core.render`, §6.4 (tahap `recipe` & `render`, aturan audio/caption/keluaran, kode galat render, keamanan, determinisme), §8.1 M2, §8.3 (Skema resep, Determinisme render, Audio & caption, Hasil sebagian, Berkas berbahaya).

Di luar M2: pemilihan momen dan jalur kamera otomatis dari wajah (M3), server/worker (M4–M5), render pratinjau dan overlay brand kit (Fase 2).

## 2. Temuan

| Area | Kondisi | Dampak |
|---|---|---|
| Skema resep | Kerangka v1 dari M0 + bangkitan Python/Go/TS | Dilengkapi; invarian lintas field ditulis di kode |
| Analisis (M1) | `work.mp4` dengan fps tetap, `transcript.json` kata + ms, `faces.json` | Render membaca salinan kerja; caption diambil dari kata transkrip |
| FFmpeg lokal (Homebrew 8.1) | **Tanpa `libass`, `ass`, `subtitles`, `drawtext`** (tidak ada freetype). Ada `ssim`, `loudnorm`, `acrossfade`, `h264_videotoolbox` | Caption ASS butuh build FFmpeg lain (`ffmpeg-full`/static); lihat A1 |
| Desain | 3 gaya caption: **Karaoke tebal** (kata aktif berwarna), **Bersih** (huruf kecil, tanpa sorotan), **Kotak** (latar kotak di tiap baris) | Jadi 3 preset bawaan |

## 3. Asumsi

| # | Asumsi | Status |
|---|---|---|
| A1 | **Cara burn caption**: caption digambar sendiri di Python dengan **Pillow** (HPND) menjadi PNG transparan per perubahan kata, digabung jadi satu stream lewat daftar concat buatan sendiri, lalu di-`overlay` FFmpeg. Alasannya: jalan dengan FFmpeg mana pun (tanpa libass/freetype), posisi baris kita yang hitung sendiri sehingga spesifikasi tata letak caption bisa dipakai ulang oleh pratinjau TypeScript di Fase 2 (syarat selisih ≤ 2 px), dan hasilnya deterministik. ASS/libass tidak dipakai; `.ass` tidak dihasilkan, SRT tetap. | dikonfirmasi |
| A2 | **Font**: font OFL dibundel di paket (`engine/src/naraclipper/core/captions/fonts/` + berkas lisensi OFL): **Montserrat ExtraBold** (Karaoke tebal), **Inter SemiBold** (Bersih), **Inter Bold** (Kotak), **Noto Sans** sebagai cadangan Latin/Kiril/Yunani. Font cadangan aksara lain (Arab, CJK) diunduh dengan checksum saat dibutuhkan, tidak dibundel. Pengecualian aturan "aset tidak di repo" karena OFL mengizinkan bundling dan ukurannya kecil (< 2 MB). | dikonfirmasi |
| A3 | **Layout di M2**: render mendukung ketiga tipe yang sudah ada di skema: `crop_follow` (crop mengikuti jalur kamera), `full_blur` (video utuh di tengah, latar blur), `screen_facecam` (layar atas + facecam bawah). **Perubahan skema**: `LayoutSpan` mendapat field opsional `screen` dan `facecam` (kotak 0..1 pada sumber) untuk `screen_facecam`. Pemilihan layout otomatis di M3. | dikonfirmasi |
| A4 | **Kamera**: `keyframes` berisi pusat `cx, cy` (0..1 pada sumber) dan `zoom` (1 = crop terbesar dengan rasio keluaran yang muat di sumber). Antar keyframe diinterpolasi linear per frame; ekspresi crop FFmpeg dibangkitkan dari keyframe. Crop dijepit agar tidak keluar bingkai. | dikonfirmasi |
| A5 | **Invarian resep** (5.5 nomor 1–2) dicek di Python: segmen urut, tidak tumpang tindih, `end > start`, berada dalam `source.duration_ms`; rentang waktu klip (layout, caption, overlay, keyframe) berada dalam durasi klip; durasi klip ≤ batas preset. Galat dilaporkan dengan jalur field + kode `RECIPE_INVALID`. Go/TS cukup validasi JSON Schema di M2; invarian lintas field di Go ditambahkan di M4 saat server menyimpan resep. | dikonfirmasi |
| A6 | **Preset platform** (bisa diatur, dicek ulang sebelum rilis): `tiktok` 1080×1920 30 fps maks 10 menit, `shorts` 1080×1920 30 fps maks 3 menit, `reels` 1080×1920 30 fps maks 3 menit, `square` 1080×1080, `landscape` 1920×1080; semua H.264 High, maks 12 Mbps video, AAC 192 kbps 48 kHz. Resep yang melebihi durasi preset ditolak, tidak dipotong. | dikonfirmasi |
| A7 | **Audio**: loudnorm dua tahap ke −14 LUFS, true peak −1 dBTP; sambungan antarsegmen crossfade audio 20 ms; video dipotong tegas per frame (re-encode, tanpa stream copy). | dikonfirmasi |
| A8 | **Caption**: maks 2 baris, ±22 karakter per baris untuk 9:16 (16 untuk 1:1, 32 untuk 16:9), dipecah di jeda > 250 ms atau tanda baca; area aman per preset (9:16: 18% bawah dan 12% atas dikosongkan, 8% kiri-kanan). Kata dari `captions.words` di resep (waktu klip). SRT ditulis dari kata yang sama. | dikonfirmasi |
| A9 | **Encoder**: urutan NVENC → QSV → VideoToolbox → libx264, dipilih dengan uji encode 1 frame saat start; gagal → fallback otomatis. Determinisme diuji dengan resep fixture dirender dua kali (dan CPU vs VideoToolbox bila ada): durasi, jumlah frame, resolusi, fps identik; SSIM ≥ 0,99 per frame sampel. Bitrate tinggi saat uji supaya perbedaan encoder tidak menurunkan SSIM. | dikonfirmasi |
| A10 | **Batas & keamanan render**: render jalan di proses terisolasi (pola M1), batas waktu = 3 × durasi klip × faktor perangkat (CPU 4, GPU 1), minimal 2 menit → `E_RENDER_TIMEOUT`; FFmpeg gagal → `E_RENDER_FAILED`. Aset (font, PNG caption) hanya dari direktori kerja sementara. | dikonfirmasi |
| A11 | **Cache hasil**: kunci = sha256(resep ternormalisasi (JSON urut kunci) + sha256 sumber + versi mesin + encoder); resep sama tidak dirender dua kali. | dikonfirmasi |
| A12 | **CLI**: `naraclipper recipe new ANALYSIS_DIR --start 12.5 --end 48 [--aspect 9:16] [--style karaoke-tebal] --out clip.json` (resep dari rentang + kata transkrip, kamera tengah statis sampai M3) dan `naraclipper render clip.json --source work.mp4 --out clip.mp4` (+ `clip.srt`). | dikonfirmasi |
| A13 | **Migrator**: `core.recipe.migrate(recipe) -> latest` dengan tabel migrasi kosong (v1 satu-satunya versi) + test bahwa resep v1 lolos apa adanya dan versi tidak dikenal ditolak. | dikonfirmasi |

## 4. Langkah kerja

1. Skema: tambah `screen`/`facecam` di `LayoutSpan` (A3), deskripsi field, contoh valid/tidak valid baru; `make schema`.
2. `core.recipe`: invarian (A5), migrator (A13), pembangun resep dari rentang + transkrip (A12).
3. `core.captions`: pemecahan baris, area aman, 3 gaya, render PNG Pillow, daftar concat, SRT.
4. `core.render`: filtergraph (trim per segmen + concat, crop/kamera, layout, overlay caption, audio loudnorm 2 tahap + crossfade), preset, pemilihan encoder, batas waktu, cache.
5. CLI `recipe new` dan `render`.
6. Test: skema & invarian, caption (pecah baris, area aman, SRT), render fixture (durasi/frame/resolusi/fps), determinisme SSIM, loudness ±1 LU, tanpa klik di sambungan, preset terlampaui ditolak, timeout.

## 5. Berkas/modul yang disentuh

Baru: `core/recipe/invariants.py`, `core/recipe/migrate.py`, `core/recipe/build.py`, `core/captions/` (+ `fonts/`), `core/render/`, `cli/` (subperintah), test. Diubah: `schema/recipe/v1.schema.json` + contoh + bangkitan Python/Go/TS, `engine/pyproject.toml` (Pillow), `scripts/check-licenses.py` (HPND, OFL untuk font Python bila perlu), `docs/decisions.md`.

## 6. Perubahan skema

- Resep v1: `LayoutSpan.screen` dan `LayoutSpan.facecam` opsional (A3). Belum ada resep tersimpan di mana pun, jadi tetap `schema_version: 1` tanpa migrasi.
- Database: tidak ada.

## 7. Test & kriteria terima

- Resep valid/tidak valid ditolak dengan jalur field (Python, Go, TS untuk skema; Python untuk invarian).
- Render fixture: durasi = jumlah segmen (± 1 frame), resolusi & fps sesuai preset, caption tampil di area aman.
- Determinisme: dua render → struktur identik, SSIM ≥ 0,99.
- Audio: −14 LUFS ± 1, true peak ≤ −1 dBTP, tidak ada klik di sambungan (lonjakan sampel di titik sambung di bawah ambang).
- Caption: maks 2 baris, pecah di frasa, font cadangan untuk karakter non-Latin.
- Durasi melebihi preset → ditolak saat validasi; timeout → `E_RENDER_TIMEOUT`.

## 8. Risiko

- Caption Pillow: ribuan PNG untuk klip panjang; dibatasi satu PNG per perubahan kata aktif (±3 per detik), ukuran kecil karena transparan.
- Gaya karaoke yang halus (sapuan per huruf) tidak didukung; sorotan per kata saja.
- Durasi maksimal platform berubah-ubah; nilai preset harus dicek ulang sebelum rilis.
- SSIM CPU vs GPU bisa < 0,99 di bitrate rendah; uji memakai bitrate tinggi, produksi memakai preset.

## 9. Catatan eksekusi

- Berbeda dari A1/A4: caption tidak lewat PNG + concat + `overlay` FFmpeg, dan kamera tidak lewat ekspresi `crop`. `crop` FFmpeg tidak bisa mengubah ukuran per frame, padahal zoom berubah per frame, jadi frame diproses di Python (OpenCV/numpy) dan FFmpeg hanya decode/encode (D19). Semantik keyframe dan gaya caption tetap sesuai asumsi.
- A7: crossfade 20 ms tanpa menggeser sinkron. Segmen sebelumnya diambil 20 ms lebih panjang, dan bagian itu yang dipakai crossfade.
- Bukti (test `engine/tests/test_render.py`, `test_captions.py`, `test_recipe.py`, `test_cli.py`):
  - Struktur: 1080×1920, 30 fps, profil High, 120 frame untuk 4 s, AAC 48 kHz.
  - Audio: −14 LUFS ± 1, true peak ≤ −1 dBTP. Tidak ada klik di sambungan; sambungan kasar memberi lonjakan sampel 10× dan test mensyaratkan ≤ 1,5×.
  - Determinisme: SSIM ≥ 0,99 untuk ketiga layout. VideoToolbox vs libx264 ≥ 0,95 dengan jumlah frame sama.
  - Cache: render kedua memakai cache, byte identik.
  - Batas: timeout → `E_RENDER_TIMEOUT`; preset terlampaui → `RECIPE_INVALID` dengan jalur `/outputs/0/preset`.
- Belum: overlay `watermark`/`title` dan `hook` (diabaikan saat render), gaya `brandkit:*`, dan font untuk aksara Arab/CJK. Invarian lintas field di Go dikerjakan di M4.
