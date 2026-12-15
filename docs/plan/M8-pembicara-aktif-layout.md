# M8: Pembicara aktif & pilihan layout

Status: **asumsi dikonfirmasi 2026-12-15: A1 LR-ASD bobot AVA, A3 4 pilihan, A4 campur per segmen, A5 `stack` untuk 9:16 dan 4:5, A2 tampil minimal 1,5 s, A6 PR terpisah lebih dulu (#33)** · Branch: `feat/m8-speaker-layout` · **Selesai 2026-12-15** (tambahan: heuristik layar salah membaca podcast lebar dengan latar ramai sebagai rekaman layar, diperbaiki di `vision.summarize` dan `reframe.layout`)

## Tujuan

Klip dari video dua orang atau lebih harus menyorot orang yang sedang bicara, dan klipper bisa memilih format layout per proses. Ini juga memperbaiki caption yang memecah kata bersambung.

Temuan dari demo v1.0 (Goodest Cast ep85, klip 1 "Traded Her Dream S2000…"):

1. **Kamera menyorot orang yang diam.**
   - Yang bicara perempuan di kanan, tetapi kamera mengunci pria di kiri selama 44 detik.
   - Penyebabnya asumsi M3 A7: pada adegan dengan dua wajah atau lebih, yang dipilih adalah **wajah terbesar**.
   - Podcast statis hanya punya satu adegan, sehingga tidak pernah ada pergantian. Risiko ini sudah dicatat di M3 ("wajah terbesar ≠ pembicara aktif").
   - PRD 6.4 sebenarnya meminta wajah dengan **gerak bibir terbanyak** di Fase 1, dan M3 menundanya.
2. **Tidak ada pilihan format.**
   - Layout dipilih otomatis per klip (`crop_follow` / `full_blur` / `screen_facecam`), tanpa pengaturan dari klipper.
   - Dua pembicara bertumpuk atas-bawah dan layout per segmen ada di PRD 4.4 sebagai Fase 2.
3. **Caption memecah kata bersambung.**
   - Contoh yang muncul: "PART -TIME", "RE -PULLED", "THIRD -PARTY", "14 ,000", dan di bahasa Indonesia "teman -teman".
   - Penyebabnya ada di `transcribe/adapters.py:78`, yaitu `w.word.strip()`. Faster-whisper menandai awal kata baru dengan spasi di depan token, dan setelah di-strip penanda itu hilang, sehingga token lanjutan ("-time", ",000", "-teman.") menjadi kata sendiri.

## Bagian PRD

4.4 (rasio, jalur kamera, layout dasar, dua pembicara bertumpuk, layout per segmen), 6.4 (aturan reframe saat deteksi wajah lemah), 5.5 (resep sebagai satu-satunya kontrak), dan 4.5 (caption kata per kata).

## Temuan kode

- `core/vision.py`:
  - YuNet berjalan di 5 fps (10 fps dekat potongan adegan).
  - Hasilnya kotak wajah dan skor. Lima landmark YuNet (termasuk dua sudut mulut) sudah keluar dari detektor tetapi dibuang.
- `core/reframe.py`:
  - `_target_track` memilih satu track per adegan berdasarkan luas wajah.
  - `camera_path` sudah mendukung potongan tegas (keyframe di `t-1` dan `t`).
  - `layout()` mengembalikan satu span untuk seluruh klip.
- Skema resep:
  - `layout` sudah berupa array span (`from_ms`, `to_ms`, `type`), jadi layout per segmen tidak butuh perubahan bentuk.
  - `screen_facecam` sudah merender dua wilayah sumber bertumpuk (`screen` di atas, `facecam` di bawah), dan renderer `_region` bisa dipakai ulang.
- Server: `jobs/domain.Settings` (`clips`, `minMs`, `maxMs`, `aspect`, `style`, `language`) dibekukan di run. Default klip disimpan di Settings dasbor.

## Asumsi

| # | Asumsi | Status |
| --- | --- | --- |
| A1 | **Deteksi pembicara: model audio-visual LR-ASD** (Junhua-Liao/LR-ASD, IJCV 2025, kode MIT).<br>• 0,84 juta parameter, bobot 3,4 MB. Diekspor ke ONNX sekali (torch hanya di skrip build; MaxPool3d diganti MaxPool2d yang setara, selisih 6e-6), dirilis sebagai aset rilis kita dengan lisensi MIT + sitasi, lalu diunduh engine dengan checksum. Runtime memakai `onnxruntime`, tanpa torch.<br>• Masukan: wajah 25 fps grayscale 112×112 (crop persegi skala 0,40 → 224 → potong tengah 112) dan 13 MFCC 100 Hz (`python_speech_features`, MIT). Kotak YuNet diinterpolasi ke 25 fps. Keluaran: logit per frame, > 0 = bicara.<br>• Biaya terukur (M4, ONNX): sekitar 40 ms per detik per wajah dalam jendela 6 detik, satu putaran (bukan rata-rata 11 jendela seperti demo). Dijalankan per klip, hanya bila klip punya ≥ 2 wajah. Vision tidak perlu naik ke 10 fps.<br>• Bobot: lihat keputusan lisensi. Golden test membandingkan skor kita dengan pipeline torch referensi pada satu klip. | dikonfirmasi: bobot **AVA** (`pretrain_AVA.model`, sha256 `85e6c77f…12fe9e3`, commit `1b6dcd2d`); TalkSet tidak dipakai karena lisensi LRS3/VoxCeleb2 belum jelas |
| A2 | **Pemilihan pembicara.**<br>• Ucapan dipecah per giliran (jeda > 300 ms).<br>• Per giliran, wajah dengan skor bicara LR-ASD tertinggi (rata-rata logit di giliran itu) menjadi target. Bila skor terlalu rendah atau imbang, target sebelumnya dipertahankan, dan untuk awal klip dipakai wajah terbesar.<br>• Durasi tampil minimal 1,5 detik. Pergantian memakai potongan tegas, bukan geseran (PRD 6.4). | dikonfirmasi (durasi tampil minimal 1,5 s) |
| A3 | **Pengaturan `layout` per proses**, dengan nilai:<br>• `auto` (default);<br>• `speaker`: crop mengikuti pembicara;<br>• `stack`: dua wajah atas-bawah;<br>• `full`: seluruh frame di atas latar blur.<br>Pengaturan ini disimpan di `Settings` run dan di default klip workspace, tampil di panel pengaturan proses dan halaman Settings (ID/EN), dan bisa diubah lewat proses ulang tanpa analisis ulang. Wajah tunggal dan layar presentasi tetap mengikuti aturan 6.4. | dikonfirmasi |
| A4 | **Aturan `auto` untuk ≥ 2 wajah.**<br>• Defaultnya mengikuti pembicara.<br>• Segmen yang bersahut-sahutan (≥ 3 pergantian pembicara dalam 10 detik) dibuat `stack`, sehingga satu klip bisa berisi beberapa span layout (per segmen). | dikonfirmasi |
| A5 | **Layout `stack` di skema resep.**<br>• Tipe baru `stack` dengan `top` dan `bottom` (Rect wilayah sumber, masing-masing satu wajah dengan ruang kepala), statis per span dari median kotak wajah.<br>• Perubahan ini aditif: resep v1 lama tetap valid, `version` tetap 1, migrator v1→v1 identitas. Engine lama menolak resep dengan `stack` lewat validasi skema. Dicatat di `docs/decisions.md`.<br>• Berlaku untuk 9:16 dan 4:5. Pada 1:1 dan 16:9, `stack` turun ke `speaker`. | dikonfirmasi (9:16 dan 4:5) |
| A6 | **Perbaikan caption.**<br>• Adapter menyimpan batas kata: token tanpa spasi depan digabung ke kata sebelumnya (t0 kata pertama, t1 token terakhir, prob minimum).<br>• Untuk cache transkrip lama, saat dibaca, token yang diawali `-`, `,` + angka, atau `'` digabung ke kata sebelumnya, sehingga tidak perlu transkripsi ulang.<br>• Bisa dikirim lebih dulu sebagai PR perbaikan terpisah. | dikonfirmasi, PR terpisah |
| A7 | **Test.**<br>• Unit: pemilihan dari skor bicara sintetis (wajah A bicara, B diam), praproses crop/MFCC dibanding referensi, pemilihan per giliran dengan durasi minimal, aturan `auto` → `stack`, dan penggabungan token caption.<br>• Render: `stack` 9:16 di-ffprobe; dua wajah ada di masing-masing setengah.<br>• Server e2e: `layout` tervalidasi dan diteruskan ke job.<br>• Uji kualitas manual: klip 1 Goodest Cast dilabeli tangan per detik. Target: pembicara yang benar tersorot ≥ 80% waktu bicara (CI memakai fixture kecil). | dikonfirmasi |

## Langkah

1. Perbaikan caption (A6) dengan test, lewat PR sendiri bila disetujui.
2. `core/speaker`: unduh model ONNX (checksum), crop wajah 25 fps + MFCC, skor per wajah per klip; skrip ekspor ONNX di `engine/scripts/`, aset di rilis GitHub kita.
3. `reframe`: giliran pembicara (A2), `layout()` per segmen (A4), serta `stack` (A5) di skema, `make schema`, dan renderer.
4. CLI: `--layout auto|speaker|stack|full` untuk `auto` dan `recipe new`.
5. Server: `Settings.Layout`, default workspace, OpenAPI, dan klien TS. Worker meneruskannya ke engine.
6. Dasbor: pilihan layout di Buat klip, panel pengaturan, Settings, dan i18n.
7. Rekam ulang demo README/landing dengan klip yang sudah benar.

## File yang disentuh

`engine/src/naraclipper/core/{speaker,reframe,render,auto,models}.py`, `engine/scripts/export_asd.py`, `core/transcribe/adapters.py`, `cli`, `schema/recipe/v1.schema.json` + hasil `make schema`, `be/internal/jobs/{domain,application}`, `be/internal/platform/docs/openapi.json`, `fe/apps/admin/src/features/{runs,settings}`, i18n, test di ketiga lapisan, `docs/decisions.md`, `CHANGELOG.md`.

## Risiko

- Bobot AVA kurang akurat di video lepas (Columbia F1 86,1), dan YuNet bukan S3FD tempat model dilatih. Mitigasinya: skor hanya dipakai saat ada ucapan, durasi tampil minimal, target dipertahankan bila ragu, dan uji kualitas manual pada klip Goodest Cast.
- Wajah samping (profil) dan ucapan tumpang tindih menurunkan akurasi ASD.
- Decode wajah 25 fps per klip menambah waktu render di worker CPU (model sendiri ±40 ms per detik per wajah).
- `stack` dengan wajah yang bergerak jauh bisa memotong kepala, karena kotaknya statis per span. Mitigasinya: ruang kepala lebar, lalu kembali ke `speaker` bila gerak > ambang.
