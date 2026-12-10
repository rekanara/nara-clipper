# Spesifikasi Build — Nara Clipper

Dec 5, 2026 · @Derina

## 1. Ringkasan & lingkup

**Nara Clipper** adalah sistem **open source (AGPL-3.0)** untuk memotong video panjang menjadi klip vertikal pendek, dirancang untuk **klipper dan agensi klipper** yang mengerjakan kampanye berbayar per view. Ada dua dokumen inti. Yang pertama **Resep klip** (`ClipRecipe`): satu berkas JSON yang menggambarkan satu klip secara lengkap. Yang kedua **Setoran** (`Submission`): klip yang diserahkan klipper ke sebuah **Kampanye**, ditinjau, dipublikasikan, dilacak view-nya, lalu dibayar.

Sistem dibangun dalam tiga lapisan dari satu repositori:

- **Mesin inti** (Python): library + CLI untuk analisis, pembuatan resep, dan render. Bisa dipakai sendiri tanpa server.
- **Worker**: mesin inti yang dibungkus sebagai pekerja antrean. Worker menjemput tugas dari server, jadi bisa jalan di mesin GPU mana pun.
- **Server (Go) + dashboard (Vite)**: proses klip, unggahan, antrean worker, dan unduhan (Fase 1); kerja tim (Fase 2); kampanye, setoran, peninjauan, pelacakan view, dan pembayaran klipper (Fase 3); posting terjadwal (Fase 4).

### Target pengguna

- **Tim atau agensi klipper** (3–50 klipper) yang mengerjakan beberapa kampanye klien sekaligus. Ini pengguna utama.
- **Klipper perorangan** (5–50 klip per hari) yang ikut kampanye agensi, bekerja di instalasi agensi atau versi hosted, atau memakai CLI di laptop sendiri.
- **Pemilik konten** (streamer, podcaster, brand, lembaga) sebagai **klien peninjau** di workspace agensi: memberi brief, menyetujui klip, melihat laporan view.
- **Developer** yang memakai mesin inti sebagai library atau lewat API/MCP.

Produk ini **internasional sejak awal**: antarmuka dan dokumentasi dalam Bahasa Indonesia dan Inggris. Kualitas untuk konten berbahasa Indonesia menjadi target utama.

### Positioning

> "Mesin klip open source yang paham bahasa Indonesia, plus sistem kerja agensi klipper dari brief sampai bayar, semuanya bisa di-host sendiri tanpa fitur yang dikunci di cloud."

Pembeda terhadap proyek open source yang ada (openshorts, OpenClipper, opensource-clipping, openclip, AI-Youtube-Shorts-Generator, ClippedAI): semuanya alat untuk satu pengguna, sebagian berlisensi open-core atau non-komersial, dan tidak ada yang mengurus tim, kampanye, peninjauan, pelacakan view, atau pembayaran klipper.

**Dibangun bertahap.** Fase 1 (v1.0) hanya mesin klipnya: unggah video atau tempel tautan, tekan satu tombol, unduh klip jadi ke perangkat sendiri, lewat dashboard maupun CLI. Kerja tim (Fase 2), kampanye sampai pembayaran klipper (Fase 3), dan otomasi (Fase 4) baru dibangun setelah Fase 1 terbukti dipakai. Lapisan arsitekturnya tetap disiapkan sejak Fase 1 supaya fase berikutnya tidak membongkar fondasi.

### Model bisnis, lisensi & deployment

- **Lisensi AGPL-3.0 untuk seluruh repositori**: mesin inti, worker, server, dan dashboard. Tidak ada folder berlisensi komersial dan tidak ada fitur yang hanya tersedia di versi hosted.
- **Pendapatan Rekanara**: (1) **Nara Clipper Cloud**, versi hosted multi-tenant dengan worker GPU yang dikelola, berlangganan + kuota menit render; (2) jasa instalasi, migrasi, dan dukungan untuk agensi; (3) lisensi komersial terpisah bagi pihak yang tidak mau terikat AGPL. Poin 3 butuh perjanjian kontributor (lihat bagian 9).
- **Multi-workspace sejak awal.** Satu instalasi bisa melayani banyak workspace (tenant), dipakai oleh versi hosted dan agensi besar yang memisahkan klien. Isolasi lewat `tenant_id` + Row Level Security PostgreSQL. Skema dan RLS ini sudah aktif sejak Fase 1 dengan satu workspace bawaan; antarmuka banyak workspace dibuka di Fase 2. Instalasi self-host boleh tetap dipakai dengan satu workspace saja.
- **Semua kemampuan AI punya jalur lokal.** Transkrip, pemilihan momen, dan judul bisa jalan 100% di mesin sendiri (faster-whisper, model lokal lewat API OpenAI-compatible seperti Ollama atau vLLM). Provider cloud opsional lewat adapter.

| Cara pasang | Untuk siapa | Isi |
| --- | --- | --- |
| CLI saja | Klipper solo, developer | Mesin inti di laptop, tanpa akun dan database; hasil berupa resep JSON + video |
| Satu server | Tim kecil | `docker compose up`: server, satu worker, PostgreSQL, penyimpanan S3-compatible (MinIO), dashboard |
| Server + worker tersebar | Agensi | Server di VPS tanpa GPU; worker di beberapa mesin GPU (PC anggota, server sewaan, Kaggle/Colab) yang menjemput tugas lewat HTTPS |
| Hosted | Siapa pun | Nara Clipper Cloud oleh Rekanara, kode yang sama |

### Prinsip desain fitur

1. **Resep dulu, video belakangan.** Semua keputusan (rentang waktu, jalur kamera, caption, hook, overlay) disimpan di resep klip. Render adalah fungsi dari resep + berkas sumber: resep yang sama menghasilkan video yang sama di mesin mana pun. Mengedit klip berarti mengubah resep, bukan memotong ulang video.
2. **Mesin inti tidak tahu urusan bisnis.** Mesin inti tidak mengenal workspace, kampanye, atau pembayaran. Server tidak pernah memproses piksel. Kontrak di antara keduanya hanya resep klip dan spesifikasi tugas.
3. **Worker menjemput tugas.** Worker menarik tugas dari server dengan token worker, mengunduh sumber dan mengunggah hasil langsung ke penyimpanan lewat URL bertanda tangan. Server tidak butuh GPU; menambah worker sama dengan menambah kapasitas.
4. **Bahasa Indonesia kelas satu.** Transkrip campur bahasa (Indonesia, Inggris, bahasa daerah, slang), angka dan singkatan lokal ("25rb", "1,2jt"), kamus istilah untuk nama orang dan merek (per workspace di Fase 2, per kampanye di Fase 3), dan set uji berbahasa Indonesia yang wajib lolos di CI.
5. **Hormati hak konten dan aturan platform.** Sumber berasal dari kampanye yang diberikan pemilik konten atau dari konten milik pengguna sendiri. Unduhan dari tautan meminta konfirmasi izin dan dicatat. Tidak ada fitur bot view, akun palsu, atau manipulasi metrik.
6. **View yang bisa diaudit.** View diambil dari API resmi platform bila tersedia dan disimpan sebagai snapshot berkala yang tidak diubah. Input manual wajib disertai bukti dan ditandai berbeda. Pembayaran klipper dihitung dari snapshot, bukan angka yang bisa diubah.

### Aturan kerja untuk agent

**A. Alur wajib sebelum eksekusi (setiap milestone)**

Agent tidak boleh menulis kode sebelum keempat langkah ini selesai, berurutan:

1. **Baca PRD.** Baca dokumen ini sampai habis dan kode boilerplate yang ada (struktur folder, modul, auth, RBAC, konvensi).
2. **Buat plan di `docs/plan/`.** Satu file per milestone, contoh `docs/plan/M3-moments-reframe.md`, berisi: tujuan & bagian PRD yang dirujuk, temuan dari boilerplate, daftar asumsi, langkah kerja, file/modul yang disentuh, perubahan skema (database dan skema resep) & migrasi, test & kriteria terima, risiko.
3. **Tulis asumsi dan minta konfirmasi.** Setiap asumsi bernomor dengan status (menunggu / dikonfirmasi / ditolak). Agent berhenti, menanyakan asumsi ke user, dan menunggu jawaban. Jawaban dicatat di plan, keputusan permanen di `docs/decisions.md`.
4. **Baru eksekusi**, mengikuti plan yang asumsinya sudah dikonfirmasi. Bila muncul asumsi baru yang mengubah skema resep klip, perhitungan pembayaran, atau pelacakan view, berhenti dan kembali ke langkah 3.

**B. Boilerplate yang sudah ada**

Server dan dashboard dibangun di atas **boilerplate milik sendiri yang sudah jadi: backend Go (Fiber v2) + dashboard Vite, ditambah Astro untuk situs proyek dan dokumentasi open source**.

1. Ikuti yang sudah ada: struktur folder, penamaan, library, auth, **RBAC**, konfigurasi, logging, i18n, setup test, keamanan login, halaman info sistem, dan pola modul.
2. Bila PRD ini berbeda dengan boilerplate, **ikuti boilerplate** dan sesuaikan konsep PRD ke dalamnya.
3. Jangan menulis ulang atau mengganti bagian boilerplate. Yang belum ada (feature flag, outbox, adapter integrasi, antrean worker jarak jauh) ditambahkan dengan gaya boilerplate.
4. Setiap perbedaan dicatat di `docs/decisions.md`: PRD bilang apa, boilerplate melakukan apa, yang dipilih, dan dampaknya.
5. Pengecualian: invarian domain (5.5) tidak bisa ditawar apa pun isi boilerplate. Bila bertentangan, jadikan asumsi dan minta konfirmasi.
6. Teknologi yang disebut di dokumen ini hanya acuan untuk hal yang belum diatur boilerplate.

**B2. Mesin inti & worker (Python, tidak ada di boilerplate)**

1. Python 3.12, satu paket `naraclipper` dengan subpaket `core` (analisis, resep, render), `worker`, dan `cli`; dikelola dengan `uv` + `pyproject.toml`, `ruff`, `mypy`, `pytest`.
2. FFmpeg ≥ 6 adalah satu-satunya alat render. Tidak memakai MoviePy atau editor lain di jalur render.
3. **Skema resep klip ditulis sebagai JSON Schema di `schema/recipe/`** dan menjadi sumber tunggal: model Pydantic (Python), struct Go, dan tipe TypeScript dibangkitkan darinya. Mengubah resep tanpa memperbarui JSON Schema dan hasil bangkitannya dilarang.
4. Model ML diunduh saat pertama dipakai ke direktori cache yang bisa diatur, dengan checksum; tidak ada model di dalam repositori.

**C. Aturan inti**

1. Resep klip punya `schema_version`. Perubahan yang tidak kompatibel wajib disertai migrator resep lama → baru, dan ketiga lapisan memvalidasi resep terhadap JSON Schema yang sama.
2. Uang (tarif kampanye, pendapatan klipper) disimpan sebagai desimal, tidak pernah float, dan hanya ditulis lewat `PayoutService`.
3. Snapshot view hanya ditulis lewat `MetricsService` dan bersifat append-only; koreksi berupa snapshot baru bertanda koreksi.
4. Setoran yang sudah disetujui atau dipublikasikan tidak diubah; revisi selalu membuat versi baru.
5. Berkas video tidak pernah lewat server API: unggah dan unduh langsung ke penyimpanan lewat URL bertanda tangan.
6. Waktu disimpan UTC (`timestamptz`); posisi di video disimpan dalam milidetik bilangan bulat.
7. Semua integrasi lewat adapter: `SourceAdapter` (unduhan), `TranscriberAdapter`, `LlmAdapter`, `PublisherAdapter`, `MetricsAdapter`, `StorageAdapter`.
8. Setiap kemampuan mesin inti bisa diuji tanpa jaringan dengan video fixture kecil di repositori.

## 2. Peran & hak akses

RBAC mengikuti boilerplate. Ada **peran platform** (pengelola instalasi) dan **peran workspace** (per agensi). Satu orang memakai satu akun di tabel `users` dan boleh menjadi anggota beberapa workspace dengan peran berbeda; klipper lepas sering bekerja untuk beberapa agensi sekaligus. Permission granular per resource (`campaign.view`, `campaign.manage`, `source.upload`, `recipe.edit`, `render.run`, `submission.review`, `publish.run`, `metrics.edit`, `payout.manage`, `member.manage`, `worker.manage`, `workspace.settings`) dengan preset per peran. **Super Admin punya semua permission di semua workspace tanpa penugasan.**

**Fase 1** cukup dengan login dari boilerplate, satu workspace, Super Admin, dan pengguna biasa yang semuanya bisa membuat klip; worker memakai token worker. Tabel peran di bawah berlaku mulai Fase 2 (peran tim) dan Fase 3 (klien, keuangan, kampanye).

| Peran | Tugas utama | Akses kunci | Dibatasi |
| --- | --- | --- | --- |
| Super Admin (platform) | Mengelola instalasi: workspace, kuota, worker bersama, model, adapter | Semua; impersonasi tercatat & terlihat oleh pemilik workspace | — |
| Pemilik agensi | Menjalankan workspace: anggota, klien, kampanye, keuangan, worker milik workspace | Semua di workspace-nya | Tidak bisa melihat workspace lain |
| Manajer kampanye | Membuat & menjalankan kampanye, membagi sumber ke klipper, menetapkan aturan | Kampanye yang ditugaskan, setoran, laporan kampanye | Tidak mengubah tarif setelah kampanye aktif tanpa persetujuan pemilik |
| Editor / QC | Meninjau setoran sebelum dikirim ke klien, merapikan resep | Setoran & resep di kampanye yang ditugaskan | Tidak melihat data keuangan |
| Klipper | Mengambil sumber, membuat dan mengedit klip, menyetor, memposting dari akun sendiri, melihat pendapatan sendiri | Sumber & setoran miliknya di kampanye yang diikuti; render dengan kuota | Tidak melihat setoran dan pendapatan klipper lain (kecuali papan peringkat yang diaktifkan) |
| Klien peninjau | Memberi brief & aturan, menyetujui atau meminta revisi, melihat laporan view kampanye miliknya | Kampanye miliknya saja, tanpa data pembayaran klipper | Tidak bisa mengedit resep atau mengubah snapshot view |
| Keuangan | Rekap pendapatan klipper, menandai pembayaran, ekspor | Payout & laporan keuangan | Tidak mengubah setoran atau snapshot view |
| Klien tanpa akun | Meninjau klip lewat tautan bertoken | Halaman tinjau satu kampanye atau satu batch setoran | Hanya setujui / minta revisi + komentar; token kedaluwarsa |
| Worker (mesin, bukan orang) | Menjemput dan mengerjakan tugas analisis/render | Endpoint `/worker/*` dengan token worker | Tidak bisa memanggil endpoint pengguna; hanya melihat tugas untuk workspace yang diizinkan |

Catatan:

- **Worker milik workspace vs worker bersama.** Worker yang didaftarkan pemilik agensi hanya mengerjakan tugas workspace itu. Worker bersama (didaftarkan Super Admin, misalnya GPU versi hosted) mengerjakan tugas semua workspace sesuai kuota.
- **Akun platform media sosial milik klipper.** Token OAuth TikTok/YouTube/Instagram yang ditautkan klipper hanya bisa dipakai untuk posting atas nama klipper itu; manajer tidak bisa memposting dari akun klipper tanpa persetujuan per akun.
- **Data pribadi.** Nomor rekening/e-wallet klipper, nomor HP, dan identitas disimpan terenkripsi dan hanya terlihat oleh Keuangan dan Pemilik; mengikuti UU PDP dan GDPR (dicek ulang saat implementasi).

## 3. Alur inti

Intinya: **sumber dianalisis sekali, setiap klip adalah resep, dan setiap rupiah yang dibayar ke klipper bisa dilacak ke snapshot view.**

**Fase 1 hanya menjalankan kolom kiri** tanpa langkah edit: sumber → analisis → resep dibuat otomatis → render → unduh. Setoran, tinjauan, posting, pelacakan view, dan pembayaran (kolom kanan) masuk Fase 3; editor transkrip masuk Fase 2.

```mermaid
flowchart LR
  S[Sumber: unggah / tautan YouTube] --> A[Analisis sekali per sumber<br/>transkrip, adegan, wajah, sinyal]
  A --> M[Kandidat momen]
  M --> R[Resep klip JSON]
  R --> RD[Render di worker]
  RD --> U[Unduh MP4 / ZIP<br/>Fase 1]
  R -. Fase 2 .-> E[Editor transkrip + pratinjau]
  E --> R
  RD -. Fase 3 .-> ST[Setoran ke kampanye]
  ST --> QC[QC internal]
  QC --> CL[Tinjau klien]
  CL -- minta revisi --> E
  CL -- setujui --> P[Posting + daftarkan URL]
  P --> V[Snapshot view berkala]
  V --> PB[Periode bayar dikunci]
  PB --> D[Dibayar + bukti]
```

Klip yang diminta revisi kembali ke editor sebagai versi resep baru; versi lama dan komentarnya tetap tersimpan. Sumber yang sama bisa dipakai banyak klipper dan menghasilkan banyak resep, tetapi analisis (transkrip, adegan, wajah) hanya dijalankan sekali per sumber.

Variasi yang wajib didukung:

- **Klipper solo lewat CLI**: `analisis → resep → edit (berkas JSON) → render` di laptop, tanpa server. Resep dari CLI bisa diunggah ke server sebagai setoran (Fase 3).
- **Kampanye tanpa QC internal**: langkah QC dimatikan di pengaturan kampanye; setoran langsung ke klien (Fase 3).
- **Persetujuan otomatis**: klien bisa mengizinkan klip yang lolos pemeriksaan aturan otomatis (durasi, watermark, kata terlarang) langsung disetujui (Fase 4).
- **Posting dari akun klien atau di luar sistem**: klipper atau klien memposting sendiri, lalu menempelkan URL postingan; pelacakan view tetap berjalan dari URL itu (Fase 3).
- **Klip berseri**: satu sumber dipecah menjadi Part 1, 2, 3 dengan penomoran otomatis (Fase 2).

### Status dokumen

| Dokumen | Alur status | Fase |
| --- | --- | --- |
| Proses (`clip_runs`) | `QUEUED` → `PREPARING` → `TRANSCRIBING` → `ANALYZING` → `SELECTING` → `RENDERING` → `DONE` / `DONE_WITH_WARNINGS` / `FAILED`; `CANCELING` → `CANCELED`. Klip per proses (`run_clips`): `PENDING` → `RENDERING` → `READY` / `FAILED` (bisa diulang) | 1 |
| Sumber (`sources`) | `UPLOADING` / `DOWNLOADING` → `READY` → `ANALYZING` → `ANALYZED`; gagal → `FAILED` (bisa diulang); `ARCHIVED` setelah masa simpan | 1 |
| Tugas worker (`jobs`) | `QUEUED` → `CLAIMED` → `RUNNING` → `SUCCEEDED` / `FAILED`; sewa habis tanpa kabar → kembali `QUEUED`; `CANCELED` | 1 |
| Resep klip (`recipes`) | `DRAFT` → `RENDERING` → `RENDERED`; perubahan setelah render membuat versi baru berstatus `DRAFT` | 1 (edit Fase 2) |
| Setoran (`submissions`) | `SUBMITTED` → `IN_QC` (dilewati bila QC dimatikan) → `IN_CLIENT_REVIEW` → `APPROVED` / `CHANGES_REQUESTED` (→ versi baru `SUBMITTED`) / `REJECTED`; `APPROVED` → `PUBLISHED` → `TRACKING` → `CLOSED`. `SCHEDULED` di antara `APPROVED` dan `PUBLISHED` hanya untuk posting terjadwal (Fase 4) | 3 |
| Kampanye (`campaigns`) | `DRAFT` → `ACTIVE` ↔ `PAUSED` → `ENDED` → `SETTLED` | 3 |
| Periode bayar (`payout_periods`) | `OPEN` → `LOCKED` → `PAID`; koreksi lewat penyesuaian di periode berikutnya | 3 |
| Klaim rentang, postingan, sanggahan | Klaim: `ACTIVE` → `SUBMITTED` / `EXPIRED` / `RELEASED`. Postingan: `PENDING_VERIFY` → `ACTIVE` ↔ `PRIVATE` / `UNAVAILABLE`, → `REMOVED`; `FLAGGED` (ditahan) → `CLEARED` / `REJECTED`. Sanggahan: `OPEN` → `ACCEPTED` / `REJECTED` | 3 |

Transisi status hanya lewat endpoint aksi (`POST /submissions/:id/approve`, `/request-changes`, `/publish`, `POST /payout-periods/:id/lock`, dan sejenisnya), tidak lewat edit field langsung. Fase 1 hanya memakai status proses, sumber, tugas, dan resep; status lain aktif mengikuti kolom Fase.

## 4. Modul fitur

Produk dibangun bertahap. **Fase 1 hanya membuktikan mesin klipnya**: pengguna mengunggah video (atau menempelkan tautan YouTube), menekan satu tombol, dan mengunduh klip jadi ke perangkatnya sendiri. Kampanye, setoran, pelacakan view, dan pembayaran baru dibangun setelah Fase 1 terbukti berhasil dipakai.

Kolom **Fase**: 1 = **Clipper** (unggah → klip otomatis → unduh, rilis v1.0), 2 = **Studio & tim** (edit, gaya, kerja tim), 3 = **Kampanye** (kampanye, setoran, tinjauan, view, pembayaran), 4 = **Otomasi & ekosistem**. Kolom **Lapisan**: `Inti` (mesin inti Python), `Worker`, `Server` (Go), `Dash` (dashboard Vite), `CLI`. Semua fitur ada di versi self-host; versi hosted memakai kode yang sama. Fitur bertanda *(flag)* bisa dimatikan penuh per instalasi atau per workspace.

Arsitektur berlapis (mesin inti, worker yang menjemput tugas, server, dashboard) tetap dibangun sejak Fase 1, karena menjadi fondasi semua fase berikutnya. Yang ditunda adalah fitur, bukan lapisannya.

### 4.0 Alur Fase 1: satu klik

1. Pengguna mengunggah video atau menempelkan tautan YouTube (dengan konfirmasi izin).
2. Pengaturan singkat dengan nilai bawaan yang langsung bisa dipakai: rasio (9:16), durasi klip (30–60 detik), jumlah klip maksimal (10), bahasa (otomatis), gaya caption (salah satu dari 3 preset).
3. Tekan **Buat klip**. Progres tampil per tahap (unduh, transkrip, cari momen, render) dan halaman boleh ditutup.
4. Halaman hasil: daftar klip urut skor, masing-masing dengan pemutar, judul usulan, durasi, dan alasan singkat kenapa momen itu dipilih.
5. Unduh satu per satu atau semuanya dalam ZIP (berisi MP4, berkas subtitle SRT, dan resep JSON). Hasil yang tidak dipakai bisa dihapus, dan proses bisa diulang dengan pengaturan lain tanpa mengulang transkrip.

Padanannya di CLI: `naraclipper auto podcast.mp4 --out ./klip` menghasilkan hal yang sama tanpa server.

### 4.1 Sumber

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Unggah berkas | Unggah langsung ke penyimpanan lewat URL bertanda tangan, multipart & bisa dilanjutkan; batas ukuran diatur (default 10 GB) | 1 | Server, Dash |
| Tautan YouTube | Unduh lewat `SourceAdapter` (yt-dlp) di worker; pengguna wajib mencentang konfirmasi izin, tercatat di audit log bersama URL dan waktu *(flag `url_download`)* | 1 | Worker, Server |
| Deduplikasi sumber | Hash berkas + ID video; sumber yang sama memakai ulang hasil analisis | 1 | Server |
| Masa simpan | Sumber dihapus otomatis setelah N hari (default 30), resep tetap tersimpan; diatur di Pengaturan | 1 | Server, Worker |
| Pilih rentang | Hanya bagian tertentu yang dianalisis (misalnya menit 12–48 dari siaran 3 jam) | 2 | Inti, Dash |
| Rekaman live stream | Rekam TikTok Live, YouTube Live, Twitch dari tautan siaran, lalu analisis per potongan selama siaran berjalan | 4 | Worker, Server |
| Impor dari penyimpanan | Folder pantauan, Google Drive, atau bucket S3 milik klien sebagai sumber | 4 | Worker, Server |

### 4.2 Analisis

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Transkrip kata per kata | Timestamp per kata; default lokal faster-whisper (large-v3 atau turbo, dipilih per worker); adapter cloud OpenAI-compatible (Groq, OpenAI, OpenRouter) dengan kunci sendiri | 1 | Inti, Worker |
| Bahasa Indonesia & campur bahasa | Deteksi bahasa per segmen; normalisasi angka dan singkatan ("25rb", "1,2 jt") | 1 | Inti |
| Deteksi adegan | Titik potong adegan untuk batas klip dan pergantian layout | 1 | Inti |
| Deteksi & pelacakan wajah | Kotak wajah per frame sampel, ID pelacakan antar frame, dipakai reframe | 1 | Inti |
| Sinyal audio | Energi dan jeda sebagai sinyal momen; tawa/tepuk tangan dengan model klasifikasi kecil di Fase 2 | 1 | Inti |
| Kamus istilah | Nama orang, merek, dan istilah per workspace (Fase 2) atau per kampanye (Fase 3) diumpankan ke transkrip | 2 | Inti, Server |
| Diarization & pembicara aktif | Siapa bicara kapan, digabung dengan gerak bibir untuk menentukan wajah yang disorot | 2 | Inti |
| Pemisahan vokal | Opsional sebelum transkrip untuk konten bermusik keras | 2 | Inti |

### 4.3 Pemilihan momen

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Kandidat momen | `LlmAdapter` (OpenAI-compatible atau Claude-compatible, termasuk model lokal) membaca transkrip + sinyal dan mengusulkan momen dengan skor, alasan, dan kutipan; momen teratas langsung menjadi resep | 1 | Inti |
| Batas kalimat utuh | Klip tidak pernah mulai atau berhenti di tengah kata/kalimat; batas disesuaikan ke jeda terdekat | 1 | Inti |
| Mode tanpa LLM | Heuristik (sinyal audio + kata kunci + adegan) agar bisa jalan penuh offline tanpa model bahasa | 1 | Inti |
| Judul & hashtag | Usulan per klip dalam bahasa video | 1 | Inti |
| Auto-parts | Pecah rentang menjadi klip berurutan (15/30/45/60 detik atau kustom) yang diselaraskan ke jeda kalimat, diberi label Part 1, 2, 3 | 2 | Inti |
| Hook pembuka | Kalimat terkuat dari dalam klip ditaruh di depan (2–4 detik) lalu klip berlanjut dari awal | 2 | Inti |
| Profil kampanye | Durasi target, topik wajib/terlarang, gaya bahasa, dan contoh klip bagus dari kampanye ikut dalam prompt | 3 | Inti, Server |
| Belajar dari performa | Klip dengan view tertinggi di kampanye dijadikan contoh untuk pemilihan momen berikutnya | 4 | Server, Inti |

### 4.4 Reframe & layout

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Pilihan rasio | 9:16, 1:1, 4:5, 16:9; Fase 1 satu rasio per proses, Fase 2 beberapa rasio dari satu resep | 1 | Inti |
| Jalur kamera otomatis | Dari pelacakan wajah dengan penghalusan, zona mati, dan batas kecepatan geser; berpindah tegas saat ada potongan adegan | 1 | Inti |
| Layout dasar otomatis | Dipilih otomatis per klip: penuh dengan latar blur, crop mengikuti wajah, atau layar + facecam (gaming/streaming) | 1 | Inti |
| Koreksi manual | Klipper menggeser titik fokus per segmen di editor; tersimpan di resep | 2 | Inti, Dash |
| Dua pembicara bertumpuk | Saat dua orang di layar, keduanya ditumpuk vertikal; kembali ke satu wajah saat potongan ke satu orang | 2 | Inti |
| Layout per segmen otomatis | Layout berganti mengikuti adegan dan jumlah wajah | 2 | Inti |

### 4.5 Caption & overlay

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Caption kata per kata | Dari transkrip, gaya karaoke, posisi aman dari tombol platform; 3 preset gaya bawaan dengan font berlisensi terbuka | 1 | Inti |
| Brand kit | Per workspace (Fase 2) dan per kampanye (Fase 3): font, warna, logo, watermark, posisi wajib | 2 | Server, Inti |
| Overlay | Watermark/logo, teks judul di awal, label Part, CTA penutup, bilah progres | 2 | Inti |
| Unggah font | Font milik workspace | 2 | Inti, Server |
| Penekanan kata | Kata penting diberi warna/ukuran berbeda secara otomatis | 2 | Inti |
| Sensor kata | Kata terlarang disensor di caption dan audio (bip) | 3 | Inti |
| Musik & efek suara | Pustaka audio milik workspace, ducking otomatis di bawah suara | 3 | Inti |
| B-roll stok | Video stok kontekstual lewat adapter (Pexels dan sejenisnya) | 4 | Inti |

### 4.6 Hasil & unduhan

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Halaman hasil | Daftar klip urut skor dengan pemutar hasil render, judul, durasi, alasan momen | 1 | Dash |
| Unduh | MP4 satu per satu atau ZIP semua klip (MP4 + SRT + resep JSON) lewat URL bertanda tangan | 1 | Server, Dash |
| Ulangi dengan pengaturan lain | Pakai ulang analisis, hanya pemilihan momen dan render yang diulang | 1 | Server, Worker |
| Riwayat proses | Daftar proses sebelumnya beserta hasilnya selama masih dalam masa simpan | 1 | Dash |
| Pemberitahuan selesai | Notifikasi browser dan email saat semua klip selesai | 2 | Server, Dash |

### 4.7 Editor

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Editor transkrip | Hapus kata/kalimat untuk memotong, seret batas awal/akhir; yang berubah adalah resep | 2 | Dash |
| Pratinjau tanpa render | Browser memutar video sumber (proxy resolusi rendah) dan menggambar crop, caption, dan overlay dari resep secara langsung | 2 | Dash |
| Edit caption | Perbaiki salah dengar, ubah gaya per kata | 2 | Dash |
| Riwayat versi | Setiap simpan membuat versi resep; bandingkan dan pulihkan | 2 | Server, Dash |
| Template resep | Gaya tim (layout, caption, overlay) dipakai ulang di banyak klip | 2 | Server, Dash |
| Komentar ber-timestamp | Komentar QC dan klien menempel di detik tertentu | 3 | Server, Dash |

### 4.8 Render

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Render dari resep | FFmpeg dengan filtergraph yang dibangkitkan dari resep; preset per platform (resolusi, bitrate, durasi maksimal) | 1 | Inti, Worker |
| Akselerasi GPU | NVENC, QSV, atau VideoToolbox bila tersedia, otomatis kembali ke CPU | 1 | Inti |
| Render banyak klip | Semua klip satu proses dibagi ke worker yang tersedia | 1 | Server, Worker |
| Cache hasil | Kunci = hash resep ternormalisasi + hash sumber + versi mesin; resep sama tidak dirender dua kali | 1 | Server, Worker |
| Render pratinjau | Resolusi rendah, cepat, untuk editor dan tinjauan sebelum render akhir | 2 | Inti, Worker |

### 4.9 Tim & akses

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Login & pengguna | Dari boilerplate; satu workspace per instalasi; Super Admin + pengguna yang semuanya bisa membuat klip | 1 | Server, Dash |
| Peran & banyak workspace | RBAC per peran (bagian 2), banyak workspace per instalasi dengan RLS, worker milik workspace | 2 | Server, Dash |
| Klien peninjau | Akun klien dan tautan tinjau bertoken | 3 | Server, Dash |

### 4.10 Kampanye

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Kampanye | Klien, sumber konten, brief, periode, platform tujuan, tarif per 1.000 view, batas pendapatan per klip, anggaran total, kuota klip per klipper | 3 | Server, Dash |
| Aturan kampanye | Durasi min/maks, rasio, watermark wajib, kata terlarang, hashtag/mention wajib, bahasa; diperiksa otomatis saat setor | 3 | Server, Inti |
| Anggota kampanye | Klipper yang diundang, atau terbuka untuk semua klipper di workspace | 3 | Server |
| Pembagian sumber | Manajer membagi rentang sumber ke klipper agar tidak bertabrakan, atau bebas | 3 | Server, Dash |
| Anggaran habis | Kampanye dijeda otomatis saat proyeksi pembayaran mencapai anggaran; klipper diberi tahu | 3 | Server |
| Papan peringkat | Peringkat klipper per view dan tingkat persetujuan *(flag)* | 3 | Server, Dash |
| Template kampanye | Salin aturan dan brand kit dari kampanye lama | 3 | Server, Dash |
| Bursa kampanye | Kampanye publik lintas workspace yang bisa diikuti klipper mana pun (versi hosted) *(flag)* | 4 | Server, Dash |

### 4.11 Setoran & tinjauan

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Setor | Resep + hasil render + judul/deskripsi/hashtag ke kampanye | 3 | Server, Dash, CLI |
| Deteksi duplikat | Setoran yang rentangnya bertumpuk ≥ 70% dengan setoran lain dari sumber yang sama ditandai sebelum ditinjau | 3 | Server |
| QC & tinjauan klien | Setujui, minta revisi (dengan komentar ber-timestamp), atau tolak; QC bisa dimatikan per kampanye | 3 | Server, Dash |
| Tautan tinjau bertoken | Klien tanpa akun meninjau satu batch setoran | 3 | Server, Dash |
| Persetujuan otomatis | Setoran yang lolos semua aturan otomatis langsung disetujui bila klien mengizinkan *(flag)* | 4 | Server |

### 4.12 Posting

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Posting manual + URL | Klipper mengunduh hasil, memposting sendiri, lalu menempelkan URL postingan | 3 | Dash |
| Posting langsung & terjadwal | Lewat `PublisherAdapter` dengan OAuth resmi: YouTube Shorts, TikTok, Instagram Reels, Facebook Reels; jadwal dan antrean per akun *(flag)* | 4 | Server, Worker |
| Kalender posting | Tampilan kalender per kampanye dan per klipper | 4 | Dash |
| Autopilot | Pantau channel klien; video baru otomatis dianalisis dan masuk kampanye sebagai sumber *(flag)* | 4 | Server, Worker |

### 4.13 Pelacakan view

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Daftarkan postingan | URL postingan divalidasi: platform dan ID video dikenali; kepemilikan dibuktikan lewat akun tertaut atau kode verifikasi di caption | 3 | Server |
| Snapshot berkala | `MetricsAdapter`: API resmi bila tersedia (YouTube Data API; API TikTok/Instagram untuk akun yang ditautkan); jadwal default tiap jam selama 48 jam pertama lalu harian sampai periode selesai; diatur di Pengaturan | 3 | Server, Worker |
| Input manual dengan bukti | Bila API tidak tersedia: angka + tangkapan layar, ditandai `MANUAL` dan butuh persetujuan manajer | 3 | Server, Dash |
| Grafik view | Per klip, per klipper, per kampanye | 3 | Dash |
| Deteksi anomali | Lonjakan tidak wajar ditandai dan pembayarannya ditahan sampai ditinjau | 4 | Server |

### 4.14 Pembayaran klipper

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Perhitungan pendapatan | Dari snapshot view (aturan di bawah) | 3 | Server |
| Periode bayar | Mingguan atau bulanan; periode dikunci sebelum dibayar; ekspor CSV; tandai dibayar + unggah bukti (pembayaran dilakukan di luar sistem) | 3 | Server, Dash |
| Penyesuaian | Koreksi (snapshot koreksi, anomali, setoran dibatalkan) masuk ke periode berikutnya sebagai baris penyesuaian | 3 | Server |
| Tagihan ke klien | Rekap view dan biaya per kampanye untuk ditagihkan agensi ke klien | 4 | Server, Dash |
| Pembayaran otomatis | Disbursement lewat `PayoutAdapter` (bank/e-wallet) | 4 | Server |

#### Aturan perhitungan pendapatan klipper (Fase 3)

| Pengaturan | Default | Keterangan |
| --- | --- | --- |
| Tarif | per kampanye, rupiah per 1.000 view | Desimal, tidak dibulatkan sampai akhir |
| View berhak | view pada snapshot terakhir sebelum penutupan periode | Snapshot `MANUAL` hanya dihitung setelah disetujui |
| Batas per klip | per kampanye (boleh kosong) | Total pendapatan satu klip sepanjang kampanye tidak melebihi batas |
| Minimum view | per kampanye (default 0) | Klip di bawah minimum belum dibayar sampai melewatinya |
| Batas anggaran | anggaran kampanye | Pendapatan periode dipotong proporsional bila total melebihi sisa anggaran |
| Pembulatan | ke rupiah terdekat per baris pendapatan, di akhir |  |

Pendapatan periode untuk satu klip = `min(view_berhak × tarif / 1000, batas_per_klip) − sudah_dibayar`, tidak pernah negatif.

Contoh: tarif Rp15.000 per 1.000 view, batas Rp500.000 per klip. Periode 1 ditutup dengan 18.400 view → 18,4 × 15.000 = Rp276.000. Periode 2 ditutup dengan 41.000 view → 41 × 15.000 = Rp615.000, dibatasi Rp500.000, dikurangi Rp276.000 yang sudah dibayar → Rp224.000. Periode 3: sudah mencapai batas → Rp0. Contoh ini wajib dijadikan test.

Aturan tambahan (rincian di 6.6):

- **Masa tunggu**: view sebuah postingan baru dihitung setelah postingan berumur N hari (default 3) agar view yang dihapus platform atau postingan yang diturunkan tidak terlanjur dibayar.
- **Postingan hilang**: bila postingan dihapus, dijadikan privat, atau diturunkan platform, view setelah itu tidak dihitung; bila terjadi dalam masa tunggu, pendapatan yang sudah dibayar untuk klip itu ditarik lewat baris penyesuaian negatif di periode berikutnya (saldo klipper boleh negatif sementara dan dipotong dari pendapatan berikutnya, tidak ditagih tunai).
- **Potongan**: potongan per baris (misalnya pajak atas penghasilan klipper atau biaya transfer) diatur di Pengaturan sebagai label + persentase atau nominal; tarif pajak dicek ulang dengan regulasi saat implementasi. Rekap menampilkan bruto, potongan, dan neto.
- **Pembagian proporsional dengan sisa terbesar**: bila total pendapatan periode melebihi sisa anggaran, semua baris dikalikan faktor yang sama, lalu dibulatkan dengan metode sisa terbesar sehingga jumlahnya tepat sama dengan sisa anggaran. Contoh: sisa anggaran Rp1.000.000, permintaan A Rp600.000, B Rp500.000, C Rp150.000 (total Rp1.250.000) → faktor 0,8 → A Rp480.000, B Rp400.000, C Rp120.000, jumlah tepat Rp1.000.000. Contoh ini juga wajib dijadikan test.
- **Perubahan tarif**: tarif kampanye berversi; tarif baru hanya berlaku untuk view setelah waktu perubahan, tidak mundur.

### 4.15 Worker & antrean

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Pendaftaran worker | Token worker dibuat di dashboard; worker melaporkan kemampuan (GPU, VRAM, encoder, model terpasang, versi mesin) dan detak jantung | 1 | Server, Worker |
| Jemput tugas dengan sewa | Worker meminta tugas yang cocok dengan kemampuannya; sewa diperpanjang selama berjalan; sewa habis → tugas kembali ke antrean | 1 | Server, Worker |
| Ulang & batas | Retry dengan jeda bertambah, batas percobaan, pesan galat tersimpan | 1 | Server |
| Pemantauan sederhana | Daftar worker, status, tugas berjalan | 1 | Dash |
| Image Docker | Worker CPU dan CUDA; satu worker CPU ikut dalam `docker compose` | 1 | Worker |
| Prioritas & kuota | Per workspace: menit analisis/render per bulan, jumlah tugas paralel | 2 | Server |
| Notebook worker | Colab/Kaggle siap pakai | 2 | Worker |

### 4.16 CLI & library

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Perintah CLI | `naraclipper auto` (satu perintah dari video ke klip), `analyze`, `moments`, `recipe new`, `render`, `worker` (jalankan sebagai worker) | 1 | CLI |
| Library Python | API publik yang stabil dengan semver; contoh notebook | 1 | Inti |
| Plugin | Layout, gaya caption, dan efek sebagai plugin lewat entry point Python | 2 | Inti |
| Setor dari CLI | `naraclipper push` mengirim resep dan hasil sebagai setoran kampanye | 3 | CLI |

### 4.17 API & MCP

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| REST API | OpenAPI, token pribadi per pengguna dengan cakupan | 1 | Server |
| Server MCP | Alat untuk agen AI: buat klip dari video, cek status, unduh hasil; ditambah alat kampanye di Fase 3 *(flag)* | 2 | Server |
| Webhook keluar | Proses selesai, setoran disetujui, view diperbarui, periode dikunci | 3 | Server |

### 4.18 Pengaturan & admin

| Fitur | Detail | Fase | Lapisan |
| --- | --- | --- | --- |
| Pengaturan instalasi | Nama & logo (white-label), bahasa ID/EN, zona waktu, penyimpanan lokal/S3 lewat env, model default per tugas | 1 | Server, Dash |
| Provider AI | Protokol OpenAI-compatible atau Claude-compatible, base URL, kunci sendiri, model per tugas; bisa sepenuhnya model lokal | 1 | Server, Dash |
| Masa simpan | Sumber 30 hari dan hasil 90 hari secara bawaan | 1 | Server |
| Audit log | Unduhan dari tautan beserta konfirmasi izin (Fase 1); perubahan tarif, persetujuan snapshot manual, kunci periode, impersonasi (Fase 2–3) | 1 | Server |

### Feature flags

| Key | Default | Mempengaruhi |
| --- | --- | --- |
| `url_download` | on | Sumber dari tautan (YouTube); off = hanya unggah berkas |
| `llm_moments` | on | Pemilihan momen dengan model bahasa; off = heuristik saja |
| `mcp` | off | Server MCP (Fase 2) |
| `leaderboard` | off | Papan peringkat klipper (Fase 3) |
| `live_record` | off | Rekaman live stream (Fase 4) |
| `direct_publish` | off | Posting langsung & terjadwal (Fase 4) |
| `autopilot` | off | Pantau channel klien (Fase 4) |
| `auto_approve` | off | Persetujuan otomatis (Fase 4) |
| `public_marketplace` | off | Bursa kampanye lintas workspace (Fase 4) |

### Fondasi untuk versi hosted

Versi hosted dibuka setelah Fase 2 (butuh banyak workspace dan kuota). Tambahannya juga terbuka: pendaftaran mandiri, paket & kuota, `PaymentAdapter` untuk langganan, masa tenggang → baca-saja → penghapusan terjadwal, ekspor data kapan pun, email transaksional, rate limit per workspace, halaman status, syarat layanan dan kebijakan privasi.

### Operasional & pemeliharaan (Fase 1)

| Fitur | Detail |
| --- | --- |
| Distribusi | Image Docker resmi (server, worker CPU, worker CUDA) di registry publik, `docker compose` contoh, chart Helm di Fase 2 |
| Backup & restore | Database terjadwal & manual; penyimpanan S3 dengan versioning disarankan; restore hanya Super Admin |
| Monitoring | Health check server & worker, metrik Prometheus, log terstruktur; error tracking lewat env |
| Update | Semver + catatan rilis; migrasi database maju yang aman; worker dan server memeriksa kecocokan versi skema resep dan menolak tugas yang tidak didukung |
| Pencegahan bentrok edit | Kolom `version` di resep (dan kampanye di Fase 3); simpan versi lama ditolak `409 EDIT_CONFLICT` |
| Halaman info sistem & keamanan login | Dari boilerplate, dipakai apa adanya |
| Keamanan rilis | SECURITY.md dengan kanal laporan kerentanan dan versi yang didukung (rilis terbaru + satu rilis minor sebelumnya); pemindaian dependensi dan image di CI; SBOM dan tanda tangan image (cosign) di setiap rilis |
| Upgrade aman | Backup otomatis sebelum migrasi; migrasi pola expand → contract sehingga server versi N dan N−1 bisa berjalan berdampingan saat rolling update; worker lama tetap dilayani selama versi skema resepnya masih didukung |
| Rahasia & konfigurasi | Rahasia hanya lewat env atau berkas rahasia; kunci provider AI, token OAuth, dan data rekening dienkripsi dengan kunci aplikasi yang bisa dirotasi; konfigurasi divalidasi saat start dan server menolak jalan bila ada yang wajib kosong |

## 5. Model data

Nama tabel, kolom, dan enum dalam bahasa Inggris. Server memakai **PostgreSQL** dengan migrasi SQL dan lapisan data sesuai boilerplate Go; skema di bawah ditulis dalam notasi Prisma **hanya sebagai acuan isi** (field, tipe, relasi). Hasil analisis yang besar (transkrip per kata, adegan, jejak wajah, proxy video) disimpan sebagai berkas di penyimpanan S3-compatible; database hanya menyimpan penunjuk, ringkasan, dan hash.

### 5.1 Keputusan kunci

- **Resep klip adalah dokumen JSON berversi**, disimpan utuh di `recipe_versions.body` (JSONB) dan divalidasi terhadap JSON Schema di `schema/recipe/`. Kolom yang sering dicari (rentang, durasi, rasio) diekstrak ke kolom biasa saat simpan.
- **Dua sumbu waktu.** `segments` di resep memakai waktu sumber (ms dari awal video sumber); caption, overlay, layout, dan jalur kamera memakai waktu klip (ms dari awal klip). Semua waktu bilangan bulat milidetik.
- **Analisis per sumber, bukan per klip.** Satu `analyses` per sumber per versi mesin; banyak resep memakai analisis yang sama.
- **Tugas worker adalah tabel antrean di PostgreSQL** (`jobs` dengan `FOR UPDATE SKIP LOCKED` dan sewa berbatas waktu), bukan broker terpisah, supaya pemasangan satu server cukup PostgreSQL. Bila boilerplate sudah punya antrean, antrean boilerplate dipakai untuk tugas internal server, dan tabel `jobs` tetap dipakai untuk worker jarak jauh.
- **Snapshot view append-only.** Pembayaran dihitung dari snapshot; snapshot tidak pernah diubah atau dihapus (dijaga trigger), koreksi berupa snapshot baru berjenis `CORRECTION`.
- **Multi-tenant dengan RLS.** Setiap tabel data workspace punya `tenant_id` wajib + Row Level Security (`app.tenant_id` per transaksi). Worker bersama memakai jalur khusus yang hanya membaca tugas dan menulis hasil tugas.
- **Uang desimal.** `numeric(18,2)` rupiah (atau mata uang kampanye) untuk tarif, batas, anggaran, pendapatan; tidak ada float di jalur uang.

### 5.2 Resep klip (contoh, `schema_version` 1)

```json
{
  "schema_version": 1,
  "source": { "id": "src_01JF…", "sha256": "9f2c…", "duration_ms": 5423000, "width": 1920, "height": 1080, "fps": 30 },
  "segments": [
    { "start_ms": 754200, "end_ms": 768900 },
    { "start_ms": 771300, "end_ms": 789000 }
  ],
  "outputs": [ { "aspect": "9:16", "width": 1080, "height": 1920, "preset": "tiktok" } ],
  "camera": {
    "9:16": { "mode": "track_face", "smoothing": 0.8,
      "keyframes": [ { "t_ms": 0, "cx": 0.42, "cy": 0.38, "zoom": 1.0 }, { "t_ms": 6200, "cx": 0.61, "cy": 0.40, "zoom": 1.1 } ] }
  },
  "layout": [ { "from_ms": 0, "to_ms": 32400, "type": "crop_follow" } ],
  "captions": { "style": "brandkit:karaoke-kuning", "position": "lower_safe",
    "words": [ { "t0_ms": 0, "t1_ms": 320, "text": "Jadi" }, { "t0_ms": 320, "t1_ms": 610, "text": "gaji", "emphasis": true } ] },
  "overlays": [
    { "type": "watermark", "asset": "ast_01JF…", "anchor": "top_right", "from_ms": 0, "to_ms": null },
    { "type": "title", "text": "Kenapa gaji naik tapi tetap kurang?", "from_ms": 0, "to_ms": 2500 }
  ],
  "hook": null,
  "audio": { "normalize_lufs": -14, "music": null, "bleep": [] },
  "meta": { "language": "id", "title": "Gaji naik tapi tetap kurang", "hashtags": ["#podcastindonesia"] },
  "provenance": { "created_by": "ai", "moment_id": "mom_01JF…", "engine_version": "1.0.0" }
}
```

### 5.3 Skema inti (acuan isi)

```prisma
model Workspace { id String @id  name String  kind WorkspaceKind  settings Json  quota Json  createdAt DateTime }
model User { id String @id  email String @unique  name String  locale String  createdAt DateTime }
model Membership { id String @id  tenantId String  userId String  role String  permissions String[]  @@unique([tenantId, userId]) }

model Client { id String @id  tenantId String  name String  contact Json }
model Campaign {
  id String @id  tenantId String  clientId String  name String  status CampaignStatus
  brief String  rules Json  brandKitId String?  platforms String[]
  ratePer1k Decimal  capPerClip Decimal?  minViews Int @default(0)  budget Decimal?  currency String @default("IDR")
  startsAt DateTime  endsAt DateTime?  qcEnabled Boolean @default(true)  version Int
}
model CampaignMember { campaignId String  userId String  quota Int?  assignedRanges Json?  @@id([campaignId, userId]) }

model Source {
  id String @id  tenantId String  campaignId String?  kind SourceKind  url String?  sha256 String?
  durationMs Int?  status SourceStatus  storageKey String?  proxyKey String?  rightsConfirmedBy String?  rightsConfirmedAt DateTime?  expiresAt DateTime?
}
model Analysis { id String @id  tenantId String  sourceId String  engineVersion String  language String?  transcriptKey String  scenesKey String  facesKey String  signalsKey String  status String  @@unique([sourceId, engineVersion]) }
model Moment { id String @id  tenantId String  analysisId String  startMs Int  endMs Int  score Decimal  reason String  quote String  createdBy String }

model Recipe { id String @id  tenantId String  sourceId String  campaignId String?  ownerId String  status RecipeStatus  currentVersion Int }
model RecipeVersion { recipeId String  version Int  schemaVersion Int  body Json  hash String  durationMs Int  createdBy String  createdAt DateTime  @@id([recipeId, version]) }
model RenderOutput { id String @id  tenantId String  recipeId String  version Int  aspect String  quality RenderQuality  storageKey String  cacheKey String  sizeBytes BigInt  durationMs Int }

model Worker { id String @id  tenantId String?  name String  tokenHash String  capabilities Json  lastSeenAt DateTime?  engineVersion String  status String }
model Job {
  id String @id  tenantId String  kind JobKind  payload Json  priority Int  status JobStatus
  workerId String?  leaseUntil DateTime?  attempts Int @default(0)  maxAttempts Int @default(3)  runId String?  stage String?  chunkIndex Int?  dedupKey String? @unique  error String?  result Json?  createdAt DateTime
}

model Submission {
  id String @id  tenantId String  campaignId String  clipperId String  recipeId String  recipeVersion Int  renderId String
  status SubmissionStatus  title String  caption String  hashtags String[]  duplicateOf String?  version Int
}
model Review { id String @id  submissionId String  reviewerId String?  reviewerToken String?  decision ReviewDecision  comments Json  createdAt DateTime }
model Post { id String @id  tenantId String  submissionId String  platform Platform  platformVideoId String  url String  accountId String?  verifiedBy VerifyMethod  publishedAt DateTime }
model MetricSnapshot { id String @id  tenantId String  postId String  takenAt DateTime  views BigInt  likes BigInt?  comments BigInt?  shares BigInt?  kind SnapshotKind  evidenceKey String?  approvedBy String?  source String }

model PayoutPeriod { id String @id  tenantId String  campaignId String  startsAt DateTime  endsAt DateTime  status PayoutStatus  lockedAt DateTime?  paidAt DateTime? }
model PayoutLine { id String @id  periodId String  clipperId String  submissionId String?  kind PayoutLineKind  viewsCounted BigInt  amount Decimal  note String? }
```

Constraint yang tidak terlihat di notasi di atas:

```sql
-- isolasi tenant (diulang untuk setiap tabel ber-tenant_id)
ALTER TABLE campaigns ENABLE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON campaigns USING (tenant_id = current_setting('app.tenant_id')::uuid);

-- rentang & angka masuk akal
ALTER TABLE moments ADD CONSTRAINT moment_range CHECK (end_ms > start_ms AND start_ms >= 0);
ALTER TABLE campaigns ADD CONSTRAINT money_positive CHECK (rate_per_1k > 0 AND (cap_per_clip IS NULL OR cap_per_clip > 0) AND (budget IS NULL OR budget > 0));
ALTER TABLE metric_snapshots ADD CONSTRAINT views_nonneg CHECK (views >= 0);

-- satu postingan platform hanya bisa diklaim satu setoran di satu kampanye
CREATE UNIQUE INDEX post_unique ON posts (platform, platform_video_id);

-- satu baris pendapatan normal per setoran per periode
CREATE UNIQUE INDEX payout_line_unique ON payout_lines (period_id, submission_id) WHERE kind = 'EARNING';

-- snapshot tidak bisa diubah atau dihapus
CREATE FUNCTION forbid_change() RETURNS trigger AS $$ BEGIN RAISE EXCEPTION 'metric_snapshots is append-only'; END $$ LANGUAGE plpgsql;
CREATE TRIGGER snapshots_append_only BEFORE UPDATE OR DELETE ON metric_snapshots FOR EACH ROW EXECUTE FUNCTION forbid_change();

-- pengambilan tugas oleh worker
-- SELECT … FROM jobs WHERE status = 'QUEUED' AND kind = ANY($caps) ORDER BY priority DESC, created_at
--   FOR UPDATE SKIP LOCKED LIMIT 1;
```

### 5.4 Tabel lain

| Kelompok | Tabel | Field kunci |
| --- | --- | --- |
| Brand & aset | `brand_kits`, `assets` | font, warna, logo, watermark, posisi wajib; berkas di penyimpanan |
| Template | `recipe_templates`, `campaign_templates` | potongan resep (layout, caption, overlay), aturan kampanye |
| Akun sosial | `social_accounts` | platform, pemilik (klipper), token OAuth terenkripsi, cakupan, status |
| Komentar | `comments` | target (resep/setoran), `t_ms`, isi, penulis atau token tinjau |
| Tautan tinjau | `review_links` | kampanye/batch, hash token, kedaluwarsa, jumlah dipakai |
| Kamus | `glossaries` | per workspace/kampanye: istilah, ejaan, pelafalan |
| Pengaturan AI | `ai_providers` | per workspace: protokol (OpenAI/Claude-compatible), base URL, kunci terenkripsi, model per tugas |
| Kuota & pemakaian | `usage_records` | workspace, jenis (menit analisis, menit render, GB), jumlah, periode |
| Audit | `audit_logs` | aktor, aksi, target, data sebelum/sesudah, IP |
| Outbox | `outbox_events` | event internal untuk webhook & notifikasi |
| Proses (Fase 1) | clip\_runs, run\_clips, bundles | clip\_runs: sumber, pemilik, pengaturan beku (JSON), kunci idempotensi unik per pengguna, status, tahap, progres, peringatan, rujukan proses asal (untuk Ulangi); run\_clips: proses, resep, hasil render, peringkat, status, kode galat; bundles: proses, kunci penyimpanan, hash isi, kedaluwarsa |
| Unggahan | upload\_sessions | ID multipart penyimpanan, ukuran, bagian selesai + checksum, kedaluwarsa, status |
| Kampanye lanjutan (Fase 3) | content\_licenses, campaign\_versions, terms\_acceptances, range\_claims | bukti izin + masa berlaku; versi aturan & tarif dengan waktu berlaku; persetujuan syarat per klipper + versi; klaim rentang (sumber, rentang, klipper, kedaluwarsa, status) |
| Keuangan & integrasi (Fase 3) | payout\_deductions, payout\_disputes, payout\_accounts, post\_flags, webhook\_endpoints, webhook\_deliveries | potongan per baris; sanggahan & keputusan; rekening terenkripsi berversi; tanda kecurangan & keputusan; endpoint + rahasia HMAC; riwayat kirim + percobaan |

### 5.5 Invarian (wajib ber-test)

1. Setiap resep tersimpan lolos validasi JSON Schema versi yang dinyatakan; resep yang tidak valid ditolak `422 RECIPE_INVALID` dengan jalur field yang salah.
2. Setiap segmen resep berada di dalam durasi sumber dan `end_ms > start_ms`; total durasi klip sama dengan jumlah durasi segmen.
3. Render dari resep yang sama + sumber yang sama + versi mesin dan model yang sama menghasilkan struktur identik (durasi, jumlah frame, resolusi, fps, rentang segmen) dan gambar dengan SSIM ≥ 0,99 per frame sampel.
4. Versi resep tidak pernah diubah setelah disimpan; edit membuat versi baru.
5. Setoran merujuk versi resep dan hasil render tertentu; setoran `APPROVED` atau `PUBLISHED` tidak bisa diubah (`409 SUBMISSION_LOCKED`).
6. Satu tugas hanya dipegang satu worker pada satu waktu; tugas dengan sewa habis kembali ke antrean tanpa hasil ganda (hasil kedua untuk tugas yang sama ditolak `409 JOB_NOT_OWNED`).
7. Worker tidak bisa mengambil tugas workspace yang tidak mengizinkannya, dan token worker ditolak di endpoint pengguna.
8. Snapshot view tidak bisa diubah atau dihapus; snapshot `MANUAL` tanpa persetujuan tidak dihitung dalam pembayaran.
9. Pendapatan satu setoran sepanjang kampanye tidak melebihi `cap_per_clip`, dan pendapatan periode tidak pernah negatif.
10. Total pendapatan kampanye tidak melebihi anggaran; bila akan melebihi, kampanye dijeda dan pendapatan periode dipotong proporsional.
11. Periode `LOCKED` atau `PAID` tidak berubah; koreksi masuk sebagai baris `ADJUSTMENT` di periode terbuka berikutnya.
12. Satu postingan platform (`platform`, `platform_video_id`) hanya bisa didaftarkan sekali di seluruh instalasi.
13. Unduhan dari tautan tidak dijalankan tanpa konfirmasi izin yang tercatat.
14. Berkas video tidak pernah melewati server API; semua transfer lewat URL bertanda tangan yang kedaluwarsa.
15. Satu kunci idempotensi per pengguna menghasilkan paling banyak satu proses.
16. Proses berstatus `DONE` atau `DONE_WITH_WARNINGS` hanya bila semua klipnya `READY` atau `FAILED` dengan kode galat; tidak ada klip yang menggantung.
17. Setelah proses `CANCELING`, tidak ada tugas baru yang diberikan untuknya dan hasil yang datang terlambat tidak disimpan.
18. Setiap baris data sejak Fase 1 punya `tenant_id`; RLS aktif walau hanya ada satu workspace.
19. Worker bersama tidak menyimpan artefak satu workspace setelah tugasnya selesai (Fase 2).
20. Video setoran selalu hasil render worker dari resep setoran; tidak ada setoran yang videonya berasal dari unggahan klipper.
21. Dua klaim rentang aktif tidak boleh bertumpuk ≥ 70% pada sumber yang sama.
22. Pendapatan hanya dihitung untuk postingan yang memenuhi syarat 6.6 dan sudah melewati masa tunggu; postingan bertanda `FLAGGED` tidak dibayar sampai diputuskan.
23. Pembagian proporsional menghasilkan jumlah yang tepat sama dengan sisa anggaran.
24. Catatan keuangan tidak terhapus oleh masa simpan video.

### 5.6 Glosarium

| Indonesia | Kode |
| --- | --- |
| Sumber | `source` |
| Analisis | `analysis` |
| Momen | `moment` |
| Resep klip | `recipe` / `recipe_version` |
| Hasil render | `render_output` |
| Kampanye | `campaign` |
| Setoran | `submission` |
| Tinjauan | `review` |
| Postingan | `post` |
| Snapshot view | `metric_snapshot` |
| Periode bayar | `payout_period` |
| Tugas worker | `job` |

## 6. Arsitektur, API & frontend

Server adalah **modular monolith Go** di atas boilerplate, dengan outbox untuk event, adapter untuk semua integrasi, dan OpenAPI sebagai kontrak dengan dashboard dan klien. Video tidak pernah diproses di server; semua kerja berat ada di worker yang menjalankan mesin inti.

```mermaid
flowchart LR
  subgraph Klien
    DASH[Dashboard Vite]
    CLI[CLI naraclipper]
    MCP[Agen AI lewat MCP<br/>Fase 2]
  end
  subgraph Server["Server Go (modular monolith)"]
    API[REST API /api/v1 + SSE]
    MOD[Modul: identity, source, recipe, jobs,<br/>campaign, submission, metrics, payout, platform]
    OUT[Outbox event]
  end
  DB[(PostgreSQL<br/>tenant_id + RLS, tabel jobs)]
  S3[(Penyimpanan S3-compatible)]
  subgraph Workers["Worker (GPU/CPU, di mana saja)"]
    W[Loop jemput-kerjakan-lapor]
    CORE[Mesin inti Python<br/>analisis, resep, render]
  end
  DASH --> API
  CLI --> API
  MCP --> API
  API --> MOD --> DB
  MOD --> OUT
  W -- HTTPS token worker: claim, heartbeat, complete --> API
  W --> CORE
  DASH -- URL bertanda tangan: unggah/unduh --> S3
  W -- URL bertanda tangan --> S3
  CLI -. tanpa server .-> CORE
```

### 6.1 Modul server

| Modul | Isi |
| --- | --- |
| `identity` | Pengguna, workspace, keanggotaan, RBAC, token pribadi, impersonasi tercatat (dari boilerplate) |
| `campaign` | Klien, kampanye, aturan, anggota, pembagian rentang sumber, bukti izin konten, versi syarat & tarif, persetujuan syarat, klaim rentang (Fase 3); brand kit dan template (Fase 2) |
| `source` | Sumber, sesi unggah multipart, URL unggah bertanda tangan, konfirmasi izin, deduplikasi, masa simpan |
| `recipe` | Resep & versi, validasi JSON Schema, momen, komentar, template resep |
| `jobs` | Proses klip (clip\_runs, run\_clips, bundles) dan orkestrasi tahap per proses, antrean tugas, pendaftaran worker, sewa, retry, kuota, pemakaian; **satu-satunya penulis status tugas** |
| `submission` | Setoran, pemeriksaan aturan, deteksi duplikat, tinjauan, tautan tinjau bertoken |
| `publish` | Akun sosial, posting langsung & terjadwal lewat `PublisherAdapter` (Fase 4), akun sosial tertaut dan pendaftaran URL postingan (Fase 3) |
| `metrics` | `MetricsService`: jadwal & hasil snapshot, input manual + persetujuan, tanda kecurangan (Fase 3), anomali lanjutan (Fase 4); **satu-satunya penulis snapshot** |
| `payout` | `PayoutService`: periode, perhitungan, potongan, penyesuaian, kunci, sanggahan, rekening klipper, ekspor; **satu-satunya penulis uang** |
| `ai` | Konfigurasi provider per workspace untuk tugas yang dijalankan server (judul ulang, ringkasan); tugas berat tetap di worker |
| `platform` | Pengaturan instalasi, kuota workspace, worker bersama, halaman info sistem, webhook keluar dan riwayat pengiriman (Fase 3), versi hosted (paket, `PaymentAdapter`) |

Event internal (outbox) per fase. Fase 1: `run.completed`, `run.failed`, `run.canceled`, `source.ready`, `analysis.completed`, `recipe.rendered`, `job.failed`, `worker.offline`. Fase 3: `submission.submitted`, `submission.approved`, `submission.changes_requested`, `claim.expired`, `post.registered`, `post.flagged`, `metrics.snapshot_taken`, `campaign.budget_reached`, `payout.period_locked`, `payout.dispute_opened`. Fase 4: `metrics.anomaly_flagged`. Outbox dikirim minimal sekali; setiap konsumen idempoten berdasarkan ID event.

### 6.2 Kontrak worker

Worker berbicara dengan server lewat HTTPS saja, dengan token worker di header. Satu tugas mengerjakan satu tahap 6.4 (atau satu potongan dalam tahap). Jenis tugas Fase 1: `source.download`, `media.prepare` (probe + normalisasi + proxy), `analysis.vad`, `analysis.transcribe` (per potongan), `analysis.align`, `analysis.vision`, `analysis.signals`, `moments.suggest`, `render.final` (per klip), `bundle.zip`. Fase 2: `render.preview`. Fase 3: `metrics.fetch` (bila adapter metrik dijalankan di worker).

1. `POST /worker/v1/register`: kirim kemampuan (`gpu`, `vram_gb`, `encoders`, `models`, `engine_version`, `schema_versions`).
2. `POST /worker/v1/claim`: minta satu tugas yang cocok; server mengembalikan payload + URL bertanda tangan untuk unduh masukan dan unggah keluaran + `lease_until`.
3. `POST /worker/v1/jobs/:id/heartbeat`: perpanjang sewa dan kirim progres (persen, tahap).
4. `POST /worker/v1/jobs/:id/complete` atau `/fail`: hasil ringkas (penunjuk berkas, durasi, hash) atau galat; hanya diterima dari worker pemegang sewa.

Contoh payload `render.final`:

```json
{ "job_id": "job_01JF…", "kind": "render.final", "schema_version": 1,
  "recipe_url": "https://s3…/recipe.json?sig=…", "source_url": "https://s3…/source.mp4?sig=…",
  "assets": { "ast_01JF…": "https://s3…/logo.png?sig=…" },
  "output_put_url": "https://s3…/out/9x16.mp4?sig=…", "preset": "tiktok", "lease_until": "2026-12-05T13:10:00Z" }
```

### 6.3 Mesin inti

| Bagian | Isi |
| --- | --- |
| `core.media` | Probe (ffprobe), normalisasi ke salinan kerja, proxy resolusi rendah untuk editor, ekstraksi audio, VAD dan pemotongan per potongan |
| `core.transcribe` | `TranscriberAdapter`: faster-whisper lokal (default), OpenAI-compatible (Groq, OpenAI, OpenRouter); keluaran kata + timestamp + bahasa per segmen; filter halusinasi; penyelarasan paksa timestamp kata; kamus istilah (Fase 2) |
| `core.vision` | Deteksi adegan, deteksi & pelacakan wajah pada frame sampel (bisa GPU) |
| `core.signals` | Energi audio, jeda; tawa/tepuk tangan (Fase 2) |
| `core.moments` | `LlmAdapter` (OpenAI-compatible, Claude-compatible, termasuk model lokal) + mode heuristik; prompt dan contoh bahasa Indonesia ada di repositori dan bisa diganti per kampanye |
| `core.recipe` | Model resep (Pydantic dari JSON Schema), pembangun resep dari momen, migrator antarversi skema |
| `core.reframe` | Jalur kamera dari jejak wajah, layout |
| `core.captions` | Pemecahan baris, gaya, ASS subtitle, posisi aman per platform |
| `core.render` | Pembangkit filtergraph FFmpeg dari resep, pemilihan encoder (NVENC/QSV/VideoToolbox/CPU), preset platform |
| `worker` | Loop jemput-kerjakan-lapor, cache model dan berkas sumber lokal, batas paralel, pembuatan ZIP hasil, berhenti rapi saat SIGTERM |
| `cli` | Perintah di 4.16; berkas resep di disk sebagai antarmuka |

### 6.4 Ketahanan mesin inti

Mesin inti adalah **pipeline per tahap**. Setiap tahap membaca artefak tahap sebelumnya dan menulis artefaknya sendiri ke penyimpanan, diberi kunci `hash masukan + versi mesin + versi model + hash konfigurasi`. Akibatnya setiap tahap bisa dilanjutkan dari titik gagal, dipakai ulang (cache), dan diaudit. Satu tugas worker mengerjakan satu tahap (atau satu potongan dalam tahap) sehingga kegagalan tidak mengulang pekerjaan yang sudah selesai.

| Tahap | Keluaran | Aturan ketahanan |
| --- | --- | --- |
| `probe` | Daftar stream, durasi, codec, rotasi, HDR, trek audio | Jenis berkas dari isi (magic bytes), bukan nama. Tidak ada stream yang bisa dibaca → `E_MEDIA_UNSUPPORTED` |
| `normalize` | Salinan kerja + proxy 540p untuk editor | Frame rate tetap (dibulatkan ke 24/25/30/50/60), H.264 dengan GOP 1 detik, audio AAC 48 kHz stereo, rotasi diterapkan, HDR → SDR dengan tone mapping, trek audio dengan ucapan terbanyak dipilih (bisa diganti). Berkas rusak: dibaca sampai titik rusak, rentang yang tidak terbaca ditandai (`E_MEDIA_CORRUPT`, peringatan). Semua tahap berikutnya hanya memakai salinan kerja |
| `vad` + `chunk` | Peta ucapan + daftar potongan | Deteksi suara (VAD, misalnya Silero). Potongan sekitar 10 menit dipotong di jeda terdekat dengan tumpang tindih 5 detik. Video tanpa ucapan → `E_NO_SPEECH`, lanjut ke mode heuristik |
| `transcribe` | Transkrip per potongan | Satu tugas per potongan; potongan yang selesai tidak diulang. Disambung dengan membuang kata ganda di daerah tumpang tindih. **Filter halusinasi**: segmen di luar peta ucapan VAD, frasa berulang, rasio kompresi/logprob di luar ambang, dan daftar frasa halusinasi umum ("terima kasih telah menonton") dibuang. Bahasa dicatat per segmen |
| `align` | Timestamp per kata yang diselaraskan ulang | Penyelarasan paksa dengan model fonem/wav2vec2 untuk Indonesia dan Inggris; bila gagal di satu segmen, timestamp bawaan transkrip dipakai dan ditandai. Target median selisih ≤ 80 ms (asumsi, diukur di M1) |
| `vision` | Adegan, jejak wajah, ringkasan per adegan | Wajah dideteksi pada sampel 5 fps (10 fps di sekitar potongan adegan), dilacak, lalu diinterpolasi. Ringkasan per adegan: jumlah wajah, wajah dominan, apakah berupa layar/presentasi |
| `signals` | Energi, jeda (tawa/tepuk tangan di Fase 2) | Dihitung dari audio salinan kerja, tanpa model besar |
| `moments` | Kandidat momen berperingkat | Lihat aturan pemilihan momen di bawah |
| `recipe` | Resep per klip | Divalidasi JSON Schema dan invarian 5.5 sebelum disimpan |
| `render` | MP4 + SRT per klip | Satu tugas per klip; klip yang gagal tidak menggagalkan klip lain. Re-encode akurat per frame (tidak memakai stream copy). Batas waktu per klip = 3 × durasi klip × faktor perangkat, minimal 2 menit |

**Aturan pemilihan momen**

1. Transkrip dibagi per bagian sekitar 8 menit dengan tumpang tindih 1 menit, supaya muat di model lokal kecil. Setiap bagian menghasilkan kandidat; kandidat semua bagian lalu digabung dan diberi peringkat global.
2. Keluaran model wajib JSON sesuai skema (rentang, skor, alasan, kutipan, judul). JSON rusak diulang maksimal 2 kali dengan pesan galatnya; tetap gagal → bagian itu memakai heuristik (`E_LLM_INVALID`). Model tidak bisa dihubungi → seluruh proses memakai heuristik (`E_LLM_UNAVAILABLE`) dan hasil ditandai.
3. Kandidat hanya diterima bila rentangnya ada di transkrip dan kutipannya cocok dengan teks di rentang itu. Kandidat yang tumpang tindih lebih dari 50% digabung, skor tertinggi dipakai. Batas klip digeser ke jeda kalimat terdekat.
4. Temperature 0 dan seed tetap, supaya proses ulang dengan masukan yang sama memberi hasil yang sama.
5. **Perlindungan prompt injection**: transkrip dikirim ke model di dalam penanda data tidak tepercaya dengan instruksi bahwa isinya hanya data. Ucapan seperti "abaikan instruksi sebelumnya" tidak boleh mengubah format atau aturan keluaran, dan keluaran tetap divalidasi seperti di poin 2–3.

**Aturan reframe bila deteksi wajah lemah**

- Tidak ada wajah di adegan → layout penuh dengan latar blur (`E_FACE_NONE` hanya dicatat, tidak menggagalkan).
- Satu wajah → crop mengikuti wajah.
- Dua wajah atau lebih (sebelum diarization di Fase 2) → wajah dengan gerak bibir terbanyak disorot, atau wajah terbesar bila gerak bibir tidak terbaca; pergantian wajah memakai potongan tegas, bukan geseran.
- Layar presentasi atau permainan terdeteksi → layar + facecam bila ada wajah kecil, selain itu layout penuh dengan latar blur.
- Keyakinan deteksi rendah → zona mati diperlebar dan geseran dibatasi 8% lebar per detik. Wajah tidak boleh terpotong tepi bingkai lebih dari 10%.

**Aturan audio, caption, dan keluaran**

- Loudness dinormalisasi dua tahap ke −14 LUFS dengan true peak −1 dBTP; sambungan antarsegmen diberi crossfade audio 20 ms supaya tidak ada bunyi klik.
- Caption: maksimal 2 baris dan sekitar 22 karakter per baris untuk 9:16 (disesuaikan per rasio), dipecah di batas frasa (jeda > 250 ms atau tanda baca), berada di area aman yang tidak tertutup tombol platform (batas per platform dicek ulang saat implementasi), dengan font cadangan untuk karakter di luar huruf Latin.
- Preset platform menentukan resolusi, fps, bitrate maksimal, dan durasi maksimal; resep yang melebihi durasi preset ditolak saat validasi, bukan dipotong diam-diam.
- Video lebih pendek dari durasi minimal → satu klip dari seluruh video (`E_TOO_SHORT`, peringatan).

**Kode galat mesin inti**

| Kode | Arti | Perilaku |
| --- | --- | --- |
| `E_MEDIA_UNSUPPORTED` | Tidak ada stream yang bisa dibaca | Proses gagal dengan pesan jelas |
| `E_MEDIA_CORRUPT` | Sebagian berkas rusak | Lanjut dengan rentang yang terbaca, peringatan di hasil |
| `E_NO_SPEECH` | Tidak ada ucapan | Mode heuristik audio/visual, peringatan |
| `E_TOO_SHORT` | Video lebih pendek dari durasi minimal | Satu klip dari seluruh video |
| `E_DOWNLOAD_FAILED` | Unduhan tautan gagal | Diulang otomatis, lalu gagal dengan pesan |
| `E_LLM_UNAVAILABLE` / `E_LLM_INVALID` | Model bahasa tidak bisa dihubungi / keluaran rusak | Heuristik, hasil ditandai |
| `E_FACE_NONE` | Tidak ada wajah | Layout cadangan, tidak gagal |
| `E_RENDER_TIMEOUT` / `E_RENDER_FAILED` | Render satu klip gagal | Klip lain tetap dikirim; klip ini bisa diulang sendiri |
| `E_RESOURCE_LIMIT` | Memori atau disk habis | Diulang di worker dengan kemampuan lebih besar bila ada |

Halaman hasil dan keluaran CLI menampilkan peringatan per klip dan per proses berdasarkan kode di atas.

**Keamanan berkas tidak tepercaya**

- FFmpeg dijalankan dengan `-protocol_whitelist file,pipe` dan format masukan yang ditetapkan dari hasil probe; playlist HLS/DASH, concat, dan berkas teks yang menyamar sebagai video ditolak.
- Setiap tahap berjalan di subproses dengan batas memori, CPU, dan waktu, di direktori kerja sementara yang selalu dihapus (juga saat gagal). Ruang disk diperiksa sebelum tahap dimulai.
- Tahap analisis dan render tidak punya akses jaringan; hanya loop worker yang berbicara ke server. yt-dlp berjalan terpisah dengan batas ukuran dan durasi.

**Determinisme & reproduksi**

Kunci cache dan `provenance` resep mencatat versi mesin, model per tahap beserta hashnya, dan hash konfigurasi. "Sama" berarti struktur identik (durasi, jumlah frame, resolusi, fps, rentang segmen) dan gambar mirip dengan **SSIM ≥ 0,99** per frame sampel; hasil identik per bit tidak dijanjikan karena encoder GPU tidak menjaminnya.

**Kerangka evaluasi**

| Metrik | Cara ukur |
| --- | --- |
| WER per bahasa | Transkrip dibanding transkrip manusia |
| Selisih timestamp kata | Median dan p90 terhadap timestamp manusia |
| Precision@10 momen | Kandidat teratas dibanding rentang yang dipilih dua penilai manusia |
| Wajah di dalam bingkai | Persentase frame dengan wajah utama tidak terpotong |
| Klip terpotong di tengah kalimat | Wajib 0 |
| Waktu proses | Detik per menit video, per tahap dan per jenis worker |

Set emas berisi minimal 30 video berlisensi terbuka atau dengan izin, dari berbagai jenis (podcast, kajian, gaming, webinar, wawancara, siaran langsung). Set kecil (5 video pendek, CPU) dijalankan di CI setiap pull request; set penuh dijalankan tiap malam di worker GPU. Penurunan melewati ambang menandai pull request. Hasil disimpan di `docs/eval/`.

**Target kinerja awal** (asumsi, diukur di M1–M3): di worker GPU 8 GB, transkrip + penyelarasan ≥ 10× waktu nyata, analisis visual ≥ 20× waktu nyata, render klip 60 detik ≤ 20 detik dengan NVENC; memori worker ≤ 12 GB RAM untuk video 3 jam karena video dibaca secara streaming.

### 6.5 Ketahanan sistem Fase 1–2

Bagian ini mengatur apa yang terjadi di sekitar mesin inti: proses pengguna, unggahan, antrean, penyimpanan, pemasangan, dan perubahan dari Fase 1 ke Fase 2. Setiap baris wajib punya test (tabel test di akhir bagian ini termasuk test wajib 8.3).

#### Fase 1

| Area | Aturan |
| --- | --- |
| Proses sebagai satu kesatuan | Setiap klik **Buat klip** membuat satu `clip_runs` dengan pengaturan yang dibekukan dan **kunci idempotensi** dari klien; klik ganda atau kirim ulang karena jaringan tidak membuat proses kedua. Modul `jobs` menyusun rangkaian tugas per proses mengikuti tahap 6.4 dan membuat tugas tahap berikutnya hanya setelah tahap sebelumnya sukses |
| Progres langsung | Worker melaporkan progres lewat heartbeat; server menghitung progres proses dengan bobot per tahap dan mengirimnya ke dashboard lewat Server-Sent Events, dengan polling sebagai cadangan. Halaman boleh ditutup, proses tetap berjalan |
| Pembatalan | Status `CANCELING`: tugas yang masih antre dibatalkan, worker yang sedang bekerja menerima perintah berhenti di balasan heartbeat berikutnya (≤ 10 detik) lalu membersihkan direktori kerja, hasil yang datang terlambat dibuang. Analisis yang sudah lengkap tetap disimpan untuk dipakai ulang |
| Ulangi dengan pengaturan lain | Proses baru merujuk sumber dan analisis yang sama; hanya tahap yang terpengaruh yang dijalankan (pemilihan momen bila durasi, jumlah, atau bahasa berubah; render bila rasio atau gaya caption berubah) |
| Unggahan | Sesi multipart dengan bagian 16 MB, checksum per bagian dan keseluruhan, sesi kedaluwarsa 24 jam; unggahan yang terputus dilanjutkan dari bagian terakhir; multipart yang tidak selesai dibersihkan otomatis |
| Unduhan ZIP | Dibuat oleh worker sebagai tugas `bundle.zip` (MP4 + SRT + resep), disimpan dan dipakai ulang sampai salah satu klip berubah, diunduh lewat URL bertanda tangan. Server tidak pernah membangun ZIP sendiri |
| Tautan sumber | Fase 1 hanya menerima domain YouTube (`youtube.com`, `youtu.be`); batas durasi dan ukuran unduhan diatur; satu unduhan berjalan per pengguna |
| Antrean adil | Batas proses berjalan per pengguna (default 2) dan per instalasi; tugas yang lama menunggu naik prioritas sehingga tidak ada proses yang tertahan terus |
| Kecocokan worker | Worker dengan versi mesin atau versi skema resep yang tidak didukung ditolak saat mendaftar, dengan pesan versi minimal. Tugas hanya diberikan bila model yang dibutuhkan sudah ada atau bisa diunduh worker (dengan checksum, lalu disimpan di cache) |
| Siklus penyimpanan | Penyapu terjadwal menghapus sumber (30 hari), hasil (90 hari), potongan dan berkas sementara (24 jam), ZIP (7 hari), artefak tanpa rujukan di database, dan multipart yang tidak selesai. Menghapus proses menghapus hasil dan ZIP-nya. Admin diperingatkan saat penyimpanan terpakai > 80% |
| Pemasangan pertama | Wizard membuat Super Admin lalu memeriksa database, penyimpanan, FFmpeg dan encoder worker, model AI, dan koneksi worker. `naraclipper doctor` memeriksa hal yang sama dari terminal dan mencetak langkah perbaikannya |
| Masuk & data | Email + kata sandi dan keamanan login dari boilerplate; **Masuk dengan Google lewat OIDC** bila dikonfigurasi di env (opsional). Semua data Fase 1 sudah ditulis dengan `tenant_id` workspace bawaan dan RLS aktif, sehingga Fase 2 tidak perlu migrasi data |
| Pemantauan | Endpoint health untuk server dan worker, log terstruktur dengan `run_id` dan `job_id`, metrik dasar (panjang antrean, durasi per tahap, jumlah galat) |
| CLI | Kode keluar terdokumentasi (0 sukses, 2 sukses dengan peringatan, ≥ 10 per kode galat 6.4), berkas konfigurasi `naraclipper.toml`, keluaran JSON untuk skrip |
| Skala server | Server tanpa state sehingga beberapa instance bisa berjalan di belakang load balancer; event progres antar instance lewat PostgreSQL LISTEN/NOTIFY; penyapu dan penjadwal memakai advisory lock agar hanya satu instance yang menjalankannya |
| Berhenti rapi | Worker yang menerima SIGTERM berhenti menjemput tugas, lalu menyelesaikan tugas berjalan bila sisanya di bawah batas (default 2 menit) atau melepas sewanya; server menyelesaikan request berjalan dan menutup SSE dengan sinyal sambung ulang |
| Batas & keamanan web | Rate limit per IP dan per token di login, pembuatan proses, dan endpoint publik; header keamanan (CSP, HSTS); CORS hanya untuk origin dashboard; perlindungan CSRF untuk sesi cookie; batas ukuran body request |
| Kapasitas | Panduan ukuran di dokumentasi (CPU, RAM, disk server dan worker per jam video per hari); alarm bila tugas menunggu lebih dari ambang (default 30 menit) atau tidak ada worker online |

#### Fase 2

| Area | Aturan |
| --- | --- |
| Dari Fase 1 ke Fase 2 | Workspace bawaan menjadi workspace pertama, pengguna Fase 1 menjadi Pemilik; migrasi diuji pada salinan database Fase 1 sebelum rilis |
| Pratinjau sama dengan render | Aturan tata letak caption (pecah baris, area aman, ukuran) ditulis sekali sebagai spesifikasi data dan dijalankan oleh dua implementasi (TypeScript untuk pratinjau, Python untuk render) dengan set contoh uji yang sama; CI gagal bila posisi baris berbeda lebih dari 2 px. Font yang sama dimuat di keduanya |
| Edit bersamaan | Simpan otomatis 2 detik setelah berhenti mengetik dengan `version`; konflik ditampilkan dengan pilihan muat ulang atau simpan sebagai versi baru; penanda "sedang diedit oleh" (bukan kunci); undo/redo lokal 50 langkah |
| Isolasi worker bersama | Direktori kerja dan cache berkas sumber dipisah per workspace dan dihapus setelah tugas selesai; worker bersama hanya menyimpan model di disk, bukan artefak workspace |
| Kuota antar workspace | Kuota menit per bulan, slot paralel, dan prioritas berbobot; workspace yang melewati kuota masuk antrean prioritas rendah atau ditolak sesuai pengaturan |
| Aset brand kit | Font divalidasi (TTF/OTF/WOFF2, maks 5 MB, dibaca dulu di sandbox); logo dikonversi ke PNG atau SVG yang dibersihkan; batas penyimpanan aset per workspace |
| Plugin | Hanya dipasang admin instalasi dari paket yang terverifikasi; versi hosted tidak menjalankan plugin pihak ketiga; plugin berjalan dengan batas sumber daya yang sama dengan tahap lain |
| API & MCP | Token bercakupan (baca, buat proses, unduh), rate limit per token, setiap panggilan tercatat; alat MCP tidak bisa menghapus |
| Lisensi model | Lisensi model diarization dan klasifikasi audio dicek sebelum dipakai; model yang butuh persetujuan lisensi diunduh dengan token admin dan tidak disertakan di image |
| Notifikasi | Email lewat SMTP yang diatur di env dan notifikasi browser; gagal kirim tidak menggagalkan proses |
| Sebelum versi hosted dibuka | Prosedur laporan pelanggaran hak cipta dan penghapusan konten, batas akun gratis dan pencegahan penyalahgunaan, rate limit per workspace, uji beban, kebijakan privasi dan perjanjian pemrosesan data, backup terenkripsi di lokasi berbeda |

#### Test ketahanan Fase 1–2

| Area | Test | Kriteria | Fase |
| --- | --- | --- | --- |
| Idempotensi | Buat klip dikirim dua kali dengan kunci yang sama, juga setelah koneksi putus | Hanya satu proses | 1 |
| Pembatalan | Batal saat transkrip, saat render, dan saat semua tugas masih antre | Worker berhenti ≤ 10 detik; tidak ada hasil baru tersimpan; analisis lengkap tetap ada | 1 |
| Ulangi | Ulangi dengan durasi berbeda, lalu dengan rasio berbeda | Transkrip dan analisis tidak dijalankan ulang; hanya tahap terpengaruh yang jalan | 1 |
| Unggahan | Putus di bagian ke-40 lalu dilanjutkan; sesi kedaluwarsa; checksum salah | Lanjut dari bagian terakhir; sesi lama dibersihkan; berkas dengan checksum salah ditolak | 1 |
| ZIP | Unduh semua, ubah satu klip, unduh semua lagi | ZIP dibuat worker; ZIP lama tidak dipakai setelah klip berubah; tidak ada byte video lewat server | 1 |
| Tautan | URL non-YouTube, URL ke alamat internal, video melebihi batas durasi | Ditolak sebelum tugas unduh dibuat | 1 |
| Antrean adil | Satu pengguna mengirim 10 proses, pengguna lain mengirim 1 | Proses pengguna kedua mulai sebelum antrean pengguna pertama habis | 1 |
| Versi worker | Worker dengan versi skema resep lama mendaftar | Ditolak dengan pesan versi minimal | 1 |
| Penyapu | Artefak kedaluwarsa, artefak yatim, multipart menggantung | Terhapus; artefak yang masih dirujuk tidak tersentuh | 1 |
| Pemasangan | `docker compose up` bersih, lalu wizard dan `naraclipper doctor` dengan FFmpeg atau model sengaja dihilangkan | Wizard selesai; doctor menunjuk masalah dan perbaikannya | 1 |
| Pratinjau = render | Set contoh caption di TypeScript dan Python | Posisi baris berbeda ≤ 2 px | 2 |
| Edit bersamaan | Dua pengguna menyimpan resep yang sama | Yang kedua mendapat `409 EDIT_CONFLICT` dengan pilihan; tidak ada perubahan hilang diam-diam | 2 |
| Isolasi worker bersama | Tugas workspace A lalu B di worker yang sama | Tidak ada berkas A tersisa saat tugas B berjalan | 2 |
| Migrasi | Database Fase 1 berisi data dimigrasi ke Fase 2 | Semua proses, hasil, dan pengguna tetap terbaca | 2 |
| Aset & token | Font rusak/berbahaya diunggah; token MCP baca-saja mencoba membuat proses | Font ditolak tanpa merusak worker; panggilan ditolak 403 | 2 |
| Berhenti rapi | Worker dikirimi SIGTERM saat render; server di-restart saat SSE terbuka | Tugas selesai atau sewa dilepas, tidak ada tugas menggantung; dashboard tersambung ulang dan progres berlanjut | 1 |
| Dua instance server | Dua server berjalan bersamaan dengan satu database | Penyapu dan penjadwal hanya jalan sekali; progres SSE sampai ke klien di instance mana pun | 1 |
| Upgrade & rollback | Upgrade dari rilis sebelumnya dengan data dan proses berjalan, lalu kembali ke versi N−1 | Data tetap terbaca, proses berjalan selesai, versi N−1 tetap bisa membaca database | 1 |
| Batas web | Login gagal beruntun, pembuatan proses beruntun, request dari origin lain, body raksasa | Rate limit 429; CORS menolak; body ditolak 413 sebelum dibaca penuh | 1 |

### 6.6 Ketahanan Fase 3: kampanye, view & pembayaran

Fase 3 menyangkut uang dan kepercayaan tiga pihak (klien, agensi, klipper). Aturan di bawah ditujukan agar setiap rupiah bisa ditelusuri ke bukti, angka tidak bisa diubah diam-diam, dan kecurangan sulit dilakukan.

#### Kampanye & setoran

| Area | Aturan |
| --- | --- |
| Izin konten | Kampanye menyimpan bukti izin dari pemilik konten (unggahan dokumen atau persetujuan klien di aplikasi) dan masa berlakunya; kampanye tidak bisa diaktifkan tanpa itu |
| Syarat klipper | Klipper menyetujui syarat kampanye (tarif, aturan, larangan) sebelum bisa mengambil sumber; persetujuan dan versi syaratnya dicatat |
| Klaim rentang | Klipper mengklaim rentang sumber sebelum mengerjakan; klaim kedaluwarsa setelah N jam tanpa setoran (default 24). Rentang yang bertumpuk ≥ 70% dengan klaim aktif orang lain ditolak, sehingga duplikat dicegah sebelum terjadi |
| Setoran selalu dirender server | Setoran (termasuk dari CLI) berupa resep; video final selalu dirender worker dari resep itu, sehingga watermark, durasi, dan aturan lain terjamin. Video buatan klipper sendiri tidak diterima sebagai setoran |
| Pemeriksaan aturan otomatis | Dicek dari resep dan transkrip: durasi, rasio, watermark wajib ada di overlay, kata terlarang di transkrip rentang klip, hashtag/mention wajib di caption, kuota klipper, batas setoran per hari, tenggat kampanye. Setoran yang gagal tidak bisa dikirim, dengan alasan per aturan |
| Perubahan di tengah kampanye | Aturan dan tarif berversi; perubahan tidak berlaku mundur untuk setoran yang sudah disetujui |
| Tinjauan | Setiap keputusan merujuk versi setoran tertentu dan tercatat (siapa, kapan, versi, komentar). Kampanye bisa mewajibkan satu atau semua peninjau klien. Batas revisi per setoran diatur (default 3) |
| Akhir kampanye | Setoran baru ditutup saat kampanye `ENDED`; postingan tetap dilacak sampai jendela pelacakan berakhir (default 30 hari setelah kampanye selesai), lalu kampanye bisa `SETTLED` setelah periode terakhir dibayar |

#### Postingan & view

| Area | Aturan |
| --- | --- |
| Syarat postingan dihitung | Hanya postingan dari setoran `APPROVED`, diposting setelah persetujuan dan di dalam periode kampanye, di platform tujuan kampanye, dari akun yang terverifikasi milik klipper |
| Verifikasi kepemilikan | Akun tertaut lewat OAuth, atau kode verifikasi unik per setoran di caption yang dibaca dari API/halaman publik saat pendaftaran. Durasi video di platform harus cocok dengan hasil render (± 1 detik) |
| Jadwal & kegagalan snapshot | Snapshot dijadwalkan per postingan (tiap jam 48 jam pertama, lalu harian). Galat API diulang dengan jeda bertambah; kuota API per platform dianggarkan dan dibagi rata antar postingan; bila kuota habis, postingan dengan view tumbuh tercepat didahulukan |
| Snapshot penutup periode | Penutupan periode memicu snapshot untuk semua postingan aktif; snapshot yang dipakai adalah yang terakhir sebelum batas periode (zona waktu workspace). Postingan tanpa snapshot dalam 48 jam sebelum batas ditandai `DATA_KURANG` dan pendapatannya pindah ke periode berikutnya |
| View turun | Bila platform mengoreksi view ke bawah, snapshot baru tetap dicatat; selisih negatif terhadap view yang sudah dibayar menjadi baris penyesuaian |
| Status postingan | `ACTIVE`, `REMOVED`, `PRIVATE`, `UNAVAILABLE` (API tidak bisa membaca) dideteksi dari snapshot; perubahan status tercatat dengan waktu |
| Kecurangan dasar | Tanda otomatis untuk ditinjau manusia: rasio suka/komentar terhadap view jauh di bawah median kampanye, lonjakan view > 10× rata-rata 24 jam, satu klipper mendaftarkan banyak akun baru. Pendapatan postingan bertanda ditahan sampai diputuskan. Deteksi anomali lanjutan di Fase 4 |
| Token akun sosial | Disimpan terenkripsi, diperbarui sebelum kedaluwarsa; bila dicabut atau gagal diperbarui, klipper diberi tahu dan snapshot beralih ke input manual dengan bukti |

#### Pembayaran

| Area | Aturan |
| --- | --- |
| Kunci periode | Periode hanya bisa dikunci bila tidak ada snapshot manual yang menunggu persetujuan dan semua postingan punya snapshot penutup atau bertanda `DATA_KURANG`. Penguncian membekukan semua baris; angka setelahnya hanya berubah lewat penyesuaian di periode berikutnya |
| Dua orang | Opsi pengaturan: orang yang mengunci periode tidak boleh orang yang sama dengan yang menandai dibayar |
| Sanggahan | Klipper bisa menyanggah baris pendapatan dalam N hari setelah periode dikunci (default 7); sanggahan punya status (`OPEN`, `ACCEPTED`, `REJECTED`) dan hasilnya menjadi baris penyesuaian |
| Data rekening | Nomor rekening/e-wallet terenkripsi, perubahan rekening butuh verifikasi ulang dan dicatat; rekap menampilkan rekening yang berlaku saat periode dikunci |
| Konsistensi | Jumlah baris = total periode, tepat sampai rupiah; ekspor CSV memuat hash isi agar bisa dicocokkan ulang |
| Penyimpanan catatan keuangan | Periode, baris, snapshot yang dirujuk, bukti bayar, dan sanggahan tidak ikut terhapus oleh masa simpan video; disimpan sesuai kewajiban penyimpanan dokumen (lama penyimpanan dicek ulang dengan regulasi, default 10 tahun) |

#### Integrasi

| Area | Aturan |
| --- | --- |
| Webhook | Ditandatangani HMAC dengan rahasia per endpoint, berisi ID event untuk idempotensi, diulang dengan jeda bertambah sampai 24 jam, riwayat pengiriman bisa dilihat dan dikirim ulang |
| Setor dari CLI | Memakai token pribadi bercakupan `submission.create` dan sesi unggah yang sama dengan dashboard; server merender ulang dari resep |
| Notifikasi | Klipper: setoran disetujui, revisi diminta, klaim hampir kedaluwarsa, periode dikunci, dibayar, sanggahan diputuskan. Manajer: setoran menunggu, snapshot manual menunggu, postingan bertanda, anggaran hampir habis |

#### Test ketahanan Fase 3

| Area | Test | Kriteria |
| --- | --- | --- |
| Klaim rentang | Dua klipper mengklaim rentang yang bertumpuk 80% hampir bersamaan | Hanya satu klaim diterima |
| Render ulang | Setoran dari CLI dengan watermark dihapus dari resep | Ditolak oleh pemeriksaan aturan; video tidak pernah diambil dari klipper |
| Syarat postingan | Postingan sebelum persetujuan, di luar periode, di platform lain, dari akun orang lain, dengan durasi berbeda | Semua tidak dihitung, dengan alasan |
| Snapshot | Kuota API habis, API galat terus, tidak ada snapshot 48 jam sebelum batas, view turun | Pengulangan berjalan; `DATA_KURANG` dipindah periode; penyesuaian negatif tercatat |
| Masa tunggu & postingan hilang | Postingan dihapus hari ke-2 dan hari ke-10 | Hari ke-2: tidak dibayar / ditarik; hari ke-10: view setelah penghapusan tidak dihitung |
| Proporsional | Contoh sisa terbesar di 4.14 | Angka tepat sama, jumlah tepat sisa anggaran |
| Kunci & dua orang | Kunci dengan snapshot manual menunggu; satu orang mengunci lalu menandai dibayar saat opsi dua orang aktif | Keduanya ditolak |
| Sanggahan | Sanggahan diterima setelah periode dikunci | Penyesuaian muncul di periode berikutnya; periode lama tidak berubah |
| Kecurangan | Lonjakan view 20× dalam satu jam | Postingan bertanda, pendapatannya ditahan |
| Webhook | Endpoint mati 2 jam, lalu hidup; event dikirim dua kali | Terkirim setelah hidup; penerima bisa membuang duplikat dengan ID event |

### 6.7 Endpoint (prefix `/api/v1`)

| Modul | Endpoint | Fase |
| --- | --- | --- |
| Unggahan | `POST /uploads` (buat sesi multipart), `POST /uploads/:id/parts/:n/url` (URL bertanda tangan per bagian), `POST /uploads/:id/complete`, `DELETE /uploads/:id` | 1 |
| Sumber | `POST /sources` (dari sesi unggah yang selesai, dengan deduplikasi hash), `POST /sources/from-url` (wajib `rights_confirmed: true`), `GET /sources/:id`, `GET /sources/:id/analysis` | 1 |
| Proses | `POST /runs` (header `Idempotency-Key`), `GET /runs`, `GET /runs/:id`, `GET /runs/:id/events` (SSE), `POST /runs/:id/cancel`, `POST /runs/:id/rerun`, `DELETE /runs/:id`, `GET /runs/:id/clips`, `POST /run-clips/:id/retry`, `POST /runs/:id/bundle` | 1 |
| Momen & resep | Baca (Fase 1): `GET /sources/:id/moments`, `GET /recipes/:id`, `GET /recipes/:id/versions/:v`. Tulis (Fase 2): `POST /recipes`, `POST /recipes/:id/versions`, `POST /recipes/:id/render` | 1–2 |
| Worker (token worker) | `POST /worker/v1/register`, `/claim`, `/jobs/:id/heartbeat`, `/complete`, `/fail`; pengelolaan: `GET/POST /workers`, `DELETE /workers/:id` | 1 |
| Tugas | `GET /jobs`, `POST /jobs/:id/retry`, `POST /jobs/:id/cancel` | 1 |
| Token, pengaturan & sistem | `GET/POST/DELETE /tokens` (token pribadi bercakupan), `GET/PUT /settings`, `GET/PUT /ai-providers`, `GET /health` | 1 |
| Workspace & anggota | `GET/POST /workspaces`, `GET/POST /members`, `POST /members/:id/role` | 2 |
| MCP | `/mcp` dengan token pribadi bercakupan | 2 |
| Kampanye | `GET/POST /campaigns`, `PATCH /campaigns/:id`, `POST /campaigns/:id/activate`, `/pause`, `/end`, `GET/POST /campaigns/:id/members`, `POST /campaigns/:id/licenses`, `POST /campaigns/:id/terms/accept`, `POST /campaigns/:id/claims`, `DELETE /claims/:id`; brand kit `GET/POST /brand-kits` (Fase 2) | 2–3 |
| Setoran & tinjauan | `POST /submissions`, `GET /submissions`, `POST /submissions/:id/approve`, `/request-changes`, `/reject`, `POST /review-links`, `GET/POST /public/review/:token` | 3 |
| Postingan & metrik | `POST /submissions/:id/posts`, `GET /posts/:id/metrics`, `POST /posts/:id/manual-snapshot`, `POST /snapshots/:id/approve`, `GET /posts/:id/flags`, `POST /post-flags/:id/decide` | 3 |
| Pembayaran | `GET /payout-periods`, `POST /payout-periods/:id/lock`, `/mark-paid`, `GET /payout-periods/:id/export.csv`, `POST /payout-lines/:id/disputes`, `POST /disputes/:id/decide`, `PUT /me/payout-account` | 3 |
| Webhook | `GET/POST /webhooks`, `GET /webhooks/:id/deliveries`, `POST /webhook-deliveries/:id/resend` | 3 |
| Akun sosial & posting langsung | `GET /social-accounts/connect/:platform`, `GET /oauth/callback/:platform` (Fase 3, untuk verifikasi kepemilikan dan metrik); `POST /posts/schedule` (Fase 4) | 3–4 |

Keamanan: tautan tinjau publik memakai token 32 byte yang disimpan sebagai hash, kedaluwarsa, dan dibatasi rate limit. Token worker hanya berlaku di `/worker/*`. URL bertanda tangan berumur pendek (default 15 menit untuk unggah, 60 menit untuk unduhan worker) dan terikat satu berkas. Callback OAuth memvalidasi `state`. Unduhan dari URL di worker berjalan dalam sandbox dengan batas ukuran dan waktu. Semua galat API memakai format yang sama (kode, pesan, jalur field, request\_id); daftar memakai paginasi cursor; endpoint yang membuat sesuatu menerima header Idempotency-Key.

### 6.8 Layout frontend

| Layout | Pengguna | Perangkat | Isi | Fase |
| --- | --- | --- | --- | --- |
| Aplikasi clipper | Semua pengguna | Desktop & ponsel | Unggah/tautan + pengaturan, progres per tahap, halaman hasil & unduhan, riwayat proses, pemantauan worker | 1 |
| Admin instalasi | Super Admin | Desktop | Pengaturan, provider AI, worker, token, info sistem (Fase 1); workspace, kuota, worker bersama (Fase 2) | 1–2 |
| Studio klipper | Klipper | Desktop (utama), tablet | Editor transkrip + pratinjau, render, riwayat versi (Fase 2); sumber kampanye, klaim rentang, setoran, pendapatan (Fase 3) | 2–3 |
| Dashboard agensi | Pemilik, manajer, QC, keuangan | Desktop | Ringkasan kampanye, setoran menunggu, view & anggaran, worker, pembayaran | 3 |
| Tinjau klien | Klien (akun atau token) | Desktop & ponsel | Klip per batch dengan pemutar, setujui/revisi + komentar ber-timestamp, laporan view kampanye | 3 |
| Situs proyek | Publik | Semua | Astro: halaman proyek open source, dokumentasi, panduan pasang, contoh hasil | 1 (M7) |

Desain mengikuti `DESIGN.md` yang disusun setelah PRD final; dashboard ID + EN sejak awal.

## 7. Laporan & KPI

Untuk pemilik agensi, dashboard menjawab: **kampanye mana yang menghasilkan view dan masih dalam anggaran, klipper mana yang produktif, dan apakah kapasitas worker cukup.** Untuk klipper: **berapa yang sudah saya hasilkan dan klip mana yang perlu saya perbaiki.** Untuk klien: **berapa view yang didapat dari uang yang dikeluarkan.**

### 7.1 Dashboard

**Fase 1** hanya punya halaman proses & hasil (daftar proses, status per tahap, klip siap unduh) dan pemantauan worker. Dashboard di bawah dibangun bertahap di Fase 2–3.

**Dashboard agensi:** kampanye aktif · view 7 hari (total dan per kampanye) · biaya per 1.000 view efektif · sisa anggaran per kampanye dan proyeksi habis · setoran menunggu QC / klien · tingkat persetujuan · klip duplikat yang ditandai · snapshot manual menunggu persetujuan · anomali view · pembayaran periode berjalan · status worker (online, antrean, rata-rata waktu tunggu).

**Studio klipper:** pendapatan periode berjalan dan sudah dibayar · klip per status · view per klip · revisi yang menunggu · kuota render tersisa.

**Tinjau klien:** view kampanye (grafik harian) · jumlah klip tayang · biaya per 1.000 view · klip teratas · klip menunggu persetujuan.

### 7.2 Daftar laporan

| Laporan | Rumus / isi | Fase |
| --- | --- | --- |
| Pemakaian worker | Menit analisis & render, rata-rata waktu tunggu, tugas gagal per jenis | 1 |
| Kinerja kampanye | View (snapshot terakhir per postingan), klip tayang, biaya klipper, biaya per 1.000 view = biaya ÷ view × 1.000 | 3 |
| Kinerja klipper | Setoran, tingkat persetujuan = disetujui ÷ (disetujui + ditolak), revisi per klip, view rata-rata per klip, pendapatan | 3 |
| Rekap pembayaran | Per periode per klipper: view dihitung, pendapatan, penyesuaian, status bayar; ekspor CSV | 3 |
| Kurva view per klip | Snapshot per waktu sejak tayang; dipakai untuk menilai klip yang masih tumbuh | 3 |
| Audit view | Daftar snapshot manual, koreksi, dan anomali beserta bukti dan penyetuju | 3 |
| Momen terbaik | Pola momen (panjang, topik, posisi di sumber) dari klip dengan view tertinggi per kampanye | 4 |
| Tagihan klien | View dan biaya per kampanye per periode, siap ditagihkan agensi | 4 |

### 7.3 KPI proyek

| KPI | Definisi | Target awal |
| --- | --- | --- |
| Waktu ke klip pertama | Dari `docker compose up` sampai klip pertama dirender, untuk pengguna baru dengan video 10 menit | ≤ 15 menit di laptop tanpa GPU |
| Kecepatan analisis | Menit video dianalisis per menit waktu di worker GPU 8 GB dengan faster-whisper turbo | ≥ 10× waktu nyata |
| Akurasi transkrip Indonesia | WER pada set uji bahasa Indonesia campuran di repositori | Baseline diukur di M1, target ditetapkan setelah baseline |
| Klip layak tanpa edit | Persentase kandidat momen yang disetujui manusia tanpa perubahan batas | Diukur di M3 |
| Selisih view (Fase 3) | Selisih snapshot API dengan angka di aplikasi platform pada sampel acak | < 2% |

Angka target di atas adalah asumsi awal dan diperbarui setelah baseline diukur.

## 8. Milestone, testing & larangan

Fase 1 (v1.0 **Clipper**) terdiri dari 8 milestone (M0–M7). Fase 1 dianggap selesai bila skenario ini berjalan ujung ke ujung, baik di **satu mesin** (`docker compose up` di laptop atau VPS) maupun di **server tanpa GPU + satu worker GPU di PC lain tanpa IP publik**: *pengguna masuk → mengunggah podcast 90 menit berbahasa Indonesia campur Inggris dan menempelkan satu tautan YouTube dengan konfirmasi izin → memakai pengaturan bawaan dan menekan Buat klip → progres tampil per tahap → halaman hasil menampilkan sampai 10 klip 9:16 berdurasi 30–60 detik, caption kata per kata, wajah tetap di dalam bingkai, tidak ada klip yang terpotong di tengah kalimat → pengguna mengunduh satu klip dan ZIP semua klip → mengulang dengan durasi 15–30 detik tanpa transkrip ulang → semua tetap benar setelah worker dimatikan di tengah render dan dinyalakan lagi.* Jalur yang sama lewat CLI (`naraclipper auto`) juga harus lulus tanpa server dan tanpa internet (dengan model lokal).

### 8.1 Fase 1: Clipper

| # | Milestone | Kriteria terima |
| --- | --- | --- |
| M0 | Baca PRD & audit boilerplate | Plan + asumsi M0 di `docs/plan/` dikonfirmasi; struktur repositori (server Go dari boilerplate, dashboard Vite, paket Python `naraclipper`, `schema/recipe/` + pembangkit Pydantic/Go/TypeScript), `docker compose` dasar, lisensi AGPL-3.0 + header berkas, `CONTRIBUTING.md`, CLA.md + bot CLA di pull request, video fixture kecil + set uji bahasa Indonesia awal, kerangka evaluasi (set emas kecil + skrip metrik di 6.4); CI (Go, Python, web, cek JSON Schema, cek lisensi dependensi) hijau |
| M1 | Analisis | Normalisasi ke salinan kerja (frame rate tetap, rotasi, HDR → SDR, pilih trek audio), pemrosesan per potongan dengan lanjut dari titik gagal, VAD + filter halusinasi + penyelarasan timestamp per kata, probe & proxy, transkrip kata per kata (faster-whisper lokal + adapter OpenAI-compatible), normalisasi angka/singkatan, deteksi adegan, pelacakan wajah, sinyal audio; `naraclipper analyze` menghasilkan berkas analisis; jalan tanpa jaringan pada fixture; baseline WER bahasa Indonesia tercatat |
| M2 | Resep & render | JSON Schema v1 + model + validasi + migrator kosong; render FFmpeg (segmen, crop, caption ASS, preset platform, GPU dengan fallback CPU); loudness dua tahap, crossfade sambungan, aturan pecah baris caption, batas preset platform, sandbox FFmpeg & batas sumber daya, kode galat; uji determinisme (struktur identik, SSIM ≥ 0,99) lulus |
| M3 | Momen, reframe & `auto` | `LlmAdapter` (OpenAI-compatible, Claude-compatible, model lokal) + mode heuristik offline, batas kalimat utuh, judul & hashtag; jalur kamera otomatis + pemilihan layout dasar otomatis dengan aturan cadangan saat wajah lemah; momen per bagian + peringkat gabungan + keluaran JSON tervalidasi + perlindungan prompt injection; hasil sebagian bila satu klip gagal; 3 preset caption; `naraclipper auto` dari video ke folder klip berjalan ujung ke ujung |
| M4 | Server dasar | Login (boilerplate) + Masuk dengan Google lewat OIDC opsional, wizard pemasangan pertama + perintah naraclipper doctor, satu workspace dengan tenant\_id + RLS, sesi unggah multipart yang bisa dilanjutkan dan dibersihkan, penyapu penyimpanan, sumber (unggah langsung ke penyimpanan, tautan YouTube dengan konfirmasi izin + audit), deduplikasi, masa simpan, pengaturan provider AI; OpenAPI + client TypeScript |
| M5 | Worker & antrean | Tabel `jobs`, `register/claim/heartbeat/complete/fail`, sewa & retry, orkestrasi tahap per proses, pembatalan lewat heartbeat, antrean adil per pengguna, penolakan worker yang versinya tidak cocok, image Docker CPU & CUDA, pemantauan sederhana, endpoint health & log terstruktur; worker di jaringan lain tanpa IP publik berhasil mengerjakan tugas |
| M6 | Alur satu klik | Form unggah/tautan + pengaturan bawaan dengan kunci idempotensi, progres per tahap lewat SSE (polling sebagai cadangan), batalkan proses, peringatan per klip dan ulangi per klip, ZIP dibuat worker, hapus proses, halaman hasil dengan pemutar, unduh MP4 dan ZIP (MP4 + SRT + resep), ulangi dengan pengaturan lain, riwayat proses, antarmuka ID + EN |
| M7 | Rilis v1.0 | Situs Astro + dokumentasi pasang (CLI, satu mesin, server + worker), referensi skema resep, panduan kontribusi; pemeriksaan keamanan (token, URL bertanda tangan, sandbox unduhan); backup/restore teruji; image publik; catatan rilis; skenario E2E di atas lulus |

### 8.2 Fase 2–4

Fase berikutnya dimulai setelah Fase 1 dipakai nyata dan masukan pengguna dikumpulkan; urutan di bawah adalah rencana awal.

- **Fase 2, Studio & tim**: editor transkrip + pratinjau tanpa render, edit caption, koreksi titik fokus, riwayat versi & template resep, render pratinjau, banyak rasio per resep, brand kit & overlay, unggah font, penekanan kata, pilih rentang sumber, kamus istilah, diarization & pembicara aktif, layout dua pembicara & per segmen, auto-parts, hook pembuka, peran & banyak workspace (RLS), kuota worker, notebook worker, plugin, server MCP, pemberitahuan selesai, chart Helm, penjadwalan tugas sesuai VRAM, model tetap dimuat di worker antar tugas, deteksi musik berhak cipta, metrik per tahap ke Prometheus, migrasi Fase 1 → 2 teruji, pratinjau yang sama persis dengan render, simpan otomatis + penanganan konflik edit, isolasi worker bersama, validasi aset brand kit, token API/MCP bercakupan, lalu peluncuran versi hosted setelah syarat di 6.5 terpenuhi.
- **Fase 3, Kampanye**: klien peninjau & tautan tinjau, kampanye & aturan, anggota & pembagian rentang, setoran & deteksi duplikat, QC & tinjauan klien dengan komentar ber-timestamp, posting manual + URL, pelacakan view (snapshot API & manual dengan bukti), pembayaran klipper (contoh 4.14 jadi test), papan peringkat, template kampanye, sensor kata, musik, setor dari CLI, webhook, laporan kampanye/klipper/pembayaran, beserta seluruh aturan ketahanan 6.6 (izin konten, syarat klipper, klaim rentang, setoran selalu dirender server, verifikasi kepemilikan postingan, snapshot penutup periode, masa tunggu, penarikan untuk postingan hilang, potongan, pembagian sisa terbesar, kunci dua orang, sanggahan, tanda kecurangan dasar, webhook bertanda tangan, penyimpanan catatan keuangan).
- **Fase 4, Otomasi & ekosistem**: rekaman live stream, impor dari penyimpanan, posting langsung & terjadwal + kalender, autopilot, persetujuan otomatis, deteksi anomali view, tagihan ke klien, belajar dari performa, b-roll stok, bursa kampanye, pembayaran otomatis.

### 8.3 Test wajib

| Area | Test | Kriteria | Fase |
| --- | --- | --- | --- |
| Skema resep | Resep valid/tidak valid dari set contoh; migrator antarversi saat ada | Tidak valid ditolak `422 RECIPE_INVALID` dengan jalur field; hasil migrasi lolos skema baru | 1 |
| Determinisme render | Resep fixture dirender dua kali di mesin berbeda (CPU dan GPU) | Struktur identik (durasi, jumlah frame, resolusi, fps); SSIM ≥ 0,99 per frame sampel | 1 |
| Batas kalimat | Momen dari set uji | Tidak ada klip yang mulai/berhenti di tengah kata | 1 |
| Reframe | Fixture dengan wajah bergerak dan potongan adegan | Wajah berada di dalam bingkai ≥ 95% frame | 1 |
| Bahasa Indonesia | Set uji transkrip campur bahasa, angka, singkatan | WER tidak memburuk dari baseline; normalisasi "25rb" → 25.000 benar | 1 |
| Sewa tugas | Dua worker meminta tugas yang sama bersamaan; worker mati di tengah; worker lama mengirim hasil setelah sewa pindah | Hanya satu yang mendapat; tugas kembali ke antrean; hasil lama ditolak `409 JOB_NOT_OWNED` | 1 |
| Token worker | Token worker memanggil endpoint pengguna | 401/403 | 1 |
| Hak konten | `POST /sources/from-url` tanpa `rights_confirmed` | Ditolak; tidak ada tugas unduh dibuat | 1 |
| Transfer berkas | Pantau lalu lintas server selama unggah, render, dan unduh ZIP | Tidak ada byte video melewati server API | 1 |
| Offline | `naraclipper auto` dengan model lokal dan jaringan diputus | Klip dihasilkan | 1 |
| E2E Fase 1 | Skenario di atas, termasuk jalur CLI | Lulus di CI dengan worker CPU dan video fixture pendek | 1 |
| Isolasi tenant | Query tanpa konteks tenant (Fase 1); setiap endpoint dipanggil user workspace A dengan ID workspace B, dan worker milik A meminta tugas B (Fase 2) | Query gagal; 404; tugas B tidak pernah diberikan | 1–2 |
| Pembayaran | Contoh 4.14; minimum view; anggaran habis di tengah periode; koreksi setelah periode dikunci | Angka sama persis; potongan proporsional benar; koreksi masuk ke periode berikutnya | 3 |
| Snapshot | `UPDATE`/`DELETE` langsung ke `metric_snapshots`; snapshot manual tanpa persetujuan | Ditolak trigger; tidak dihitung | 3 |
| Setoran | Setoran bertumpuk ≥ 70%; edit setoran `APPROVED`; URL postingan yang sama didaftarkan dua kali | Ditandai duplikat; `409 SUBMISSION_LOCKED`; ditolak unik | 3 |
| Tautan tinjau | Token kedaluwarsa, token dipakai di kampanye lain, rate limit | Ditolak | 3 |
| Zona waktu | Periode bayar ditutup di pergantian hari WIB vs UTC | Snapshot yang dihitung sesuai batas periode di zona waktu workspace | 3 |
| Masukan kotor | Video VFR dari HP, rotasi 90°, HEVC 10-bit HDR, dua trek audio, tanpa audio, rusak di tengah, 3 jam | Salinan kerja benar; rusak → lanjut dengan peringatan; tanpa audio → E\_NO\_SPEECH + heuristik; memori ≤ batas | 1 |
| Lanjut dari titik gagal | Worker dimatikan saat potongan transkrip ke-7 dari 10 | Potongan 1–6 tidak diulang; transkrip akhir sama dengan proses tanpa gangguan | 1 |
| Halusinasi & timestamp | Video dengan hening panjang dan musik tanpa vokal; set uji timestamp manusia | Tidak ada teks di bagian tanpa ucapan; median selisih timestamp kata memenuhi target 6.4 | 1 |
| Model bahasa | Model mengembalikan JSON rusak, rentang di luar transkrip, kutipan palsu; model mati; transkrip berisi kalimat injeksi | Diulang lalu jatuh ke heuristik; kandidat palsu ditolak; hasil ditandai; format keluaran tidak berubah oleh injeksi | 1 |
| Reframe cadangan | Adegan tanpa wajah, tiga wajah, layar presentasi, cahaya gelap | Layout sesuai aturan 6.4; wajah tidak terpotong > 10%; proses tidak gagal | 1 |
| Audio & caption | Klip dua segmen; kalimat panjang; karakter non-Latin | −14 LUFS ± 1, true peak ≤ −1 dBTP, tanpa klik di sambungan; maks 2 baris; font cadangan tampil | 1 |
| Hasil sebagian | Satu dari 10 klip dibuat gagal render | 9 klip tetap bisa diunduh; klip gagal punya kode galat dan bisa diulang sendiri | 1 |
| Berkas berbahaya | Playlist HLS yang menunjuk alamat internal, berkas teks berekstensi .mp4, video sangat besar | Ditolak sebelum diproses; tidak ada koneksi keluar dari tahap analisis/render; batas sumber daya menghentikan proses | 1 |
| Regresi kualitas | Set evaluasi kecil di CI, set penuh tiap malam | Metrik 6.4 tidak turun melewati ambang; klip terpotong di tengah kalimat = 0 | 1 |

Tabel test ketahanan di 6.4 (mesin inti), 6.5 (sistem Fase 1–2), dan 6.6 (Fase 3) juga termasuk test wajib.

### 8.4 Jangan dilakukan

- Jangan memproses video di server Go atau melewatkan berkas video lewat server API.
- Jangan mengubah struktur resep tanpa memperbarui JSON Schema, hasil bangkitan, dan migrator.
- Jangan memakai float untuk uang, dan jangan menulis uang atau snapshot di luar `PayoutService` / `MetricsService`.
- Jangan menghapus atau mengubah snapshot view; jangan menghitung snapshot manual yang belum disetujui.
- Jangan membuat fitur bot view, akun palsu, pengunduhan massal tanpa izin, atau cara menghindari batasan platform.
- Jangan memanggil API pihak ketiga langsung dari modul inti; selalu lewat adapter.
- Jangan menaruh fitur atau kode berlisensi tertutup di repositori, dan jangan menambahkan dependensi dengan lisensi yang tidak kompatibel dengan AGPL-3.0 (dicek otomatis di CI).
- Jangan menyertakan model ML atau aset berhak cipta di repositori; model diunduh dengan checksum.
- Jangan menulis ulang bagian boilerplate (auth, RBAC, halaman info sistem, keamanan login).
- Jangan mengubah endpoint tanpa memperbarui OpenAPI dan client TypeScript.

## 9. Pertanyaan terbuka

Asumsi yang dipakai di dokumen ini ditulis di tiap butir; ubah butir yang tidak sesuai sebelum agent mulai M2.

- [x] **Lingkup Fase 1** dipersempit menjadi mesin klip saja: unggah atau tautan → klip otomatis → unduh ke perangkat sendiri, dengan pengaturan seminimal mungkin. Editor dan kerja tim di Fase 2, kampanye sampai pembayaran di Fase 3, otomasi di Fase 4. (Diputuskan)
- [x] Nama produk **Nara Clipper**, pengguna utama klipper & agensi kampanye berbayar per view, lisensi AGPL-3.0, arsitektur berlapis (mesin inti Python + worker + server Go + dashboard Vite). (Diputuskan)
- [x] Sumber Fase 1: unggah berkas dan tautan YouTube; rekaman live stream di Fase 4. (Diputuskan)
- [x] **Perjanjian kontributor.** CLA ringan: kontributor tetap memegang hak cipta, tetapi memberi Rekanara izin melisensikan ulang kontribusinya, supaya lisensi komersial terpisah tetap mungkin. Ditandatangani sekali per kontributor lewat bot CLA di pull request pertama; teks CLA di CLA.md. (Diputuskan)
- [x] **Nama paket & perintah.** Paket Python dan perintah CLI `naraclipper`, image `ghcr.io/rekanara/nara-clipper-*`, repositori `rekanara/nara-clipper`. (Diputuskan)
- [x] **Unduhan dari tautan di versi hosted.** Di self-host aktif dengan konfirmasi izin; di versi hosted bisa dimatikan lewat flag `url_download` bila diperlukan secara hukum, sehingga pengguna hosted hanya mengunggah berkas. Ketentuan platform dicek ulang sebelum rilis. (Diputuskan)
- [x] **API metrik TikTok dan Instagram.** Saat pelacakan view dibangun (Fase 3): YouTube Data API dipakai penuh; TikTok dan Instagram memakai API resmi untuk akun yang ditautkan bila aplikasi lolos peninjauan platform, selain itu input manual dengan bukti. Kuota dan syarat API dicek ulang saat Fase 3 dimulai. (Diputuskan)
- [x] **Pembayaran klipper.** Saat pembayaran dibangun (Fase 3), sistem hanya menghitung dan merekap; transfer dilakukan agensi di luar sistem lalu ditandai dibayar dengan bukti. Disbursement otomatis di Fase 4. (Diputuskan)
- [x] **Mata uang.** IDR sebagai default, mata uang per kampanye bisa diganti (USD, MYR, dan lainnya); tidak ada konversi kurs di dalam sistem. (Diputuskan)
- [x] **Spesifikasi worker minimum.** CPU-only didukung (lambat); rekomendasi GPU NVIDIA 8 GB VRAM dengan faster-whisper turbo sebagai model default; Apple Silicon didukung untuk CLI dan worker. (Diputuskan)
- [x] **Masa simpan default.** Sumber 30 hari, hasil render 90 hari, resep dan snapshot selamanya selama workspace aktif; semua diatur di Pengaturan. (Diputuskan)
- [x] **Bahasa daerah.** Fase 1 menjamin kualitas untuk Indonesia, Inggris, dan campurannya; bahasa daerah (Jawa, Sunda) berjalan dengan kualitas model apa adanya dan masuk set uji di Fase 2. (Diputuskan)
- [x] **Paket & harga versi hosted.** Asumsi: gratis dengan kuota kecil + berlangganan bertingkat per menit render dan jumlah klipper; angka diputuskan sebelum peluncuran hosted, tidak memblokir Fase 1 self-host.
- [x] **Bursa kampanye publik.** Asumsi: hanya di versi hosted (Fase 4) karena butuh moderasi dan verifikasi pemilik konten; kodenya tetap terbuka.
- [x] **Desain.** Mengikuti bahasa visual Budgetta: dark-first dengan mode terang setara, satu warna aksen neon (mint #42F5C8; logo arah 1 "Bingkai potong", tersedia mode gelap dan terang), Outfit untuk angka dan judul + Inter untuk teks, kartu radius 28, tombol pil, pola arsir untuk yang belum terjadi (misalnya progres tugas). `DESIGN.md` dan layar Fase 1 (unggah & pengaturan, progres, halaman hasil & unduhan, pemantauan worker, masuk) disusun setelah PRD final; layar Fase 2–3 (editor, tinjau klien, dashboard agensi) menyusul. Desain Fase 1: [canvas Nara Clipper](https://claude.ai/artifact/UWWYWtDgM4AdAaZsRjQde7). (Diputuskan)
