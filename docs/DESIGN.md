# DESIGN.md — Nara Clipper

Panduan desain untuk dashboard web Nara Clipper (Vite) dan situs proyek (Astro). Dokumen ini pasangan dari **Spesifikasi Build — Nara Clipper** (`PRD-Nara-Clipper.md`) dan canvas desain *Nara Clipper — Desain Fase 1*. Bila ada beda antara dokumen ini dan canvas, token di dokumen ini yang dipakai. Bila ada beda soal perilaku fitur, PRD yang dipakai.

- Canvas desain: https://claude.ai/artifact/UWWYWtDgM4AdAaZsRjQde7
- PRD: https://claude.ai/artifact/U3BrXYxTfe27cZTmq9Mj9E
- Token siap pakai: folder `tokens/` (CSS variables, TypeScript, JSON, preset Tailwind opsional)
- Logo: folder `logo/` (lihat `logo/README.md`)
- Layar HTML yang bisa dibuka di browser: `design-html/index.html`

Bahasa visualnya satu keluarga dengan Budgetta: gelap sebagai bawaan, satu aksen neon, Outfit untuk angka dan judul, Inter untuk teks, kartu radius 28, tombol pil, dan arsir untuk hal yang belum terjadi. Aksen Nara Clipper adalah **mint**.

---

## 1. Prinsip

1. **Satu klik, lalu tunggu dengan tenang.** Fase 1 hanya punya satu tugas: video masuk, klip keluar. Layar utama adalah form unggah dengan pengaturan bawaan yang sudah benar. Setelah menekan **Buat klip**, pengguna boleh menutup halaman. Progres selalu bisa dilihat lagi.
2. **Progres jujur per tahap.** Proses ditampilkan per tahap mesin (unggah & siapkan, transkrip, analisis adegan & wajah, cari momen, render), dengan angka nyata (menit video, bagian transkrip ke-berapa, klip ke-berapa). Tidak ada spinner tanpa keterangan.
3. **Arsir = belum terjadi.** Pola garis miring dipakai untuk bagian progres yang belum selesai, area unggah yang masih kosong, thumbnail klip yang belum dirender, dan pita video di logo. Tidak dipakai untuk hal lain.
4. **Warna punya arti tetap.** Mint = aksi utama, selesai, skor. Lilac = sedang berjalan atau info. Koral = galat atau gagal. Warna tidak dipakai sebagai hiasan.
5. **Hasil sebagian tetap berguna.** Satu klip gagal tidak menyembunyikan sembilan klip yang berhasil. Klip gagal tampil di tempatnya dengan kode galat dan tombol ulangi.
6. **Video tetap gelap.** Bingkai pratinjau video dan caption selalu berlatar gelap, juga di mode terang, karena isinya video.
7. **Gelap sebagai bawaan, terang setara.** Semua layar punya dua versi dengan nama token yang sama.
8. **Tanpa trope AI.** Tidak ada gradasi warna-warni, kilau, ikon bintang ajaib, kartu bergaris kiri, atau emoji sebagai ikon. Alasan pemilihan momen ditulis sebagai kalimat biasa.

---

## 2. Token warna

Nama token sama di CSS (`--nc-<token>`), TypeScript (`colors.<camelCase>`), dan JSON. Nilai berganti per mode lewat `data-theme="light"` di `<html>` atau `prefers-color-scheme`.

### 2.1 Netral

| Token | Gelap | Terang | Dipakai untuk |
|---|---|---|---|
| `bg` | `#0B0B0C` | `#F2F1EC` | Latar halaman |
| `surface` | `#17181A` | `#FFFFFF` | Kartu, panel, tabel, kartu worker di sidebar |
| `surface-2` | `#1F2023` | `#EAE9E3` | Pil tidak aktif, tag netral, input, tombol bulat |
| `surface-3` | `#2A2B2E` | `#E0DFD8` | Garis input, tombol sekunder di atas surface-2 |
| `line` | `#232427` | `#E6E5DF` | Garis pemisah baris tabel dan daftar |
| `toggle-off` | `#3A3B3F` | `#CFCEC7` | Sakelar mati, lingkaran tahap yang menunggu (garis putus) |
| `text` | `#F4F4F2` | `#141416` | Teks utama |
| `text-muted` | `#9A9AA0` | `#5E5E64` | Teks pendukung, metadata, keterangan |
| `text-faint` | `#6C6C72` | `#77777D` | Label seksi huruf kapital, satuan kecil (mis. `%` di samping angka besar) |
| `ink` | `#F4F4F2` | `#141416` | Latar nav aktif, pil aktif |
| `on-ink` | `#0B0B0C` | `#FFFFFF` | Teks di atas `ink` |
| `hatch-a` / `hatch-b` | `#2A2B2E` / `#1B1C1E` | `#E1E0D9` / `#F0EFEA` | Dua warna pola arsir |

`text-faint` kontrasnya 3,4–4,5:1, jadi hanya untuk label pendukung yang informasinya juga ada di tempat lain. Teks penting memakai `text` atau `text-muted`.

### 2.2 Aksen

Aksen sebagai **latar** (tombol utama, lingkaran tahap selesai, panel Masuk) sama di dua mode, selalu dengan teks `on-mint` `#0B0B0C`. Aksen sebagai **teks atau garis** di mode terang memakai varian gelap supaya kontrasnya cukup.

| Token | Gelap | Terang | Arti |
|---|---|---|---|
| `mint` | `#42F5C8` | `#42F5C8` | Latar aksi utama: **Buat klip**, **Unduh semua (ZIP)**, **Masuk**, tahap selesai |
| `on-mint` | `#0B0B0C` | `#0B0B0C` | Teks dan ikon di atas mint |
| `mint-text` | `#42F5C8` | `#087A5E` | Tautan, angka skor, kata yang disorot |
| `mint-hover` | `#9DFBE3` | `#0A6B53` | Hover tautan |
| `mint-graphic` | `#42F5C8` | `#0FB98E` | Isi bilah progres, garis cincin terpilih, warna logo, fokus |
| `coral-text` / `coral-graphic` | `#FF6B5B` | `#B5371F` / `#E5604B` | Galat, gagal, hapus |
| `lilac-text` / `lilac-graphic` | `#B9A8FF` | `#5A3ECF` / `#8C74F0` | Sedang berjalan, info |

### 2.3 Tint (latar tag dan ikon)

| Token | Gelap | Terang | Pasangan teks | Contoh |
|---|---|---|---|---|
| `mint-tint` | `#13342C` | `#D6F7EC` | `mint-text` | Tag `Selesai`, tag `Skor 92`, angka jumlah klip |
| `lilac-tint` | `#1E1B2A` | `#ECE8FF` | `lilac-text` | Tag `Cari momen 60%` |
| `coral-tint` | `#2A1F1D` | `#FFE7E2` | `coral-text` | Tag `Gagal: berkas rusak di menit 31` |

### 2.4 Video

| Token | Gelap | Terang | Dipakai untuk |
|---|---|---|---|
| `video-frame` | `#0B0B0C` | `#0B0B0C` | Bingkai pemutar dan pratinjau caption (tetap gelap) |
| `video-placeholder` | `#2E2F33` | `#E0DFD8` | Siluet di thumbnail yang belum dirender |

Overlay di atas video (durasi, label) memakai `rgba(11,11,12,.75)` dengan teks `#F4F4F2` di dua mode.

### 2.5 Pemetaan status

| Status | Tampilan |
|---|---|
| Proses `DONE` | Tag `mint-tint` + `mint-text` "Selesai" |
| Proses `DONE_WITH_WARNINGS` | Tag mint "Selesai · 1 peringatan" + daftar peringatan di halaman hasil |
| Proses berjalan (`PREPARING` … `RENDERING`) | Tag `lilac-tint` + `lilac-text` dengan nama tahap dan persen |
| Proses `FAILED` | Tag `coral-tint` + `coral-text` dengan alasan singkat |
| `CANCELING` / `CANCELED` | Tag `surface-2` + `text-muted` |
| Tahap selesai | Lingkaran 36 px `mint` dengan centang `on-mint` |
| Tahap berjalan | Lingkaran 36 px bergaris 2 px `mint-text` berisi persen, bilah arsir 10 px terisi `mint-graphic` |
| Tahap menunggu | Lingkaran 36 px bergaris putus 2 px `toggle-off`, judul `text-muted` |
| Worker online / sibuk / offline | Titik 8–10 px `mint-graphic` / `mint-graphic` + tag "Mengerjakan" / `text-muted` + tag "Offline" |

---

## 3. Tipografi

- **Outfit** (600, 700) untuk judul, angka besar, dan logo. Tracking −0,02em.
- **Inter** (400, 500, 600) untuk teks, label, tombol, dan tabel.
- **Monospace sistem** untuk perintah terminal dan token (`ui-monospace, Menlo, Consolas`).
- Angka di tabel memakai Outfit agar lebar digitnya rapi; durasi ditulis `1:32:10`.

| Gaya | Ukuran / tinggi baris | Berat | Font | Contoh |
|---|---|---|---|---|
| `display` | 60 / 1,02 | 700 | Outfit | Judul panel Masuk |
| `h1` | 36 / 1,1 | 700 | Outfit | Judul halaman ("Buat klip", "10 klip siap") |
| `stat-xl` | 56 / 1 | 700 | Outfit | Persen progres proses |
| `stat` | 30 / 1,1 | 700 | Outfit | Angka kartu ringkas |
| `h2` | 24 / 1,2 | 700 | Outfit | Nilai jumlah klip |
| `title` | 15–16 / 1,35 | 600 | Inter | Judul kartu, judul klip, nama tahap |
| `body` | 14,5 / 1,55 | 400 | Inter | Teks biasa |
| `body-sm` | 13 / 1,5 | 400 | Inter | Subjudul halaman, metadata |
| `caption` | 12 / 1,45 | 500 | Inter | Keterangan di bawah judul klip |
| `label` | 12 / 1,3 | 600, tracking 0,06em, kapital | Inter | RASIO, DURASI KLIP, GAYA CAPTION |
| `button` | 13,5–15 | 600 | Inter | Pil dan tombol |
| `tag` | 11,5 / 1,3 | 600 | Inter | Tag status dan skor |

Subjudul halaman ditaruh **di atas** judul dalam `body-sm` `text-muted` (mis. "Proses berjalan · mulai 19.12 · podcast 1:32:10 · unggahan").

---

## 4. Bentuk, jarak, dan layout

### 4.1 Radius

| Token | Nilai | Dipakai untuk |
|---|---|---|
| `pill` | 999 px | Tombol, pil, tag, nav, bilah progres |
| `hero` | 32 px | Panel besar halaman Masuk, bingkai ponsel |
| `card` | 28 px | Kartu utama, area unggah |
| `xl` | 22 px | Kartu kecil di sidebar, kartu di dalam panel mint |
| `lg` | 20 px | Kartu gaya caption, kartu klip |
| `md` | 16 px | Input, thumbnail 9:16, blok kode |
| `sm` | 12 px | Bingkai pratinjau caption, thumbnail kecil |
| `xs` | 6 px | Kotak caption gaya "Kotak" |

### 4.2 Jarak

Skala 4 px: 4, 8, 12, 16, 20, 24, 28, 32, 40, 48. Bawaan: padding kartu 22 px (28 px untuk kartu utama), jarak antar kartu 16–20 px, padding halaman 28 px atas dan 32 px samping, jarak antar baris form 14 px.

### 4.3 Layout dashboard

- **Sidebar** 220–260 px (fleksibel), padding 26 × 18 px: lockup logo 34 px di atas, enam item nav (Buat klip, Proses, Hasil, Riwayat, Worker, Pengaturan), kartu status worker di bawah.
- **Konten** fleksibel (minimal 560 px), kolom utama dan kolom samping 300 px yang turun ke bawah di layar sempit.
- **Breakpoint**: di bawah ~900 px sidebar turun menjadi baris atas, kolom samping turun ke bawah. Di HP, halaman hasil berupa daftar satu kolom (lihat `HP-Hasil`).
- Semua layout memakai flex-wrap tanpa lebar tetap, sehingga desktop dan tablet memakai markup yang sama.

---

## 5. Komponen

| Komponen | Spesifikasi |
|---|---|
| **Nav item** | Tinggi 44, radius pill, ikon 19 px + label Inter 500 14. Aktif: latar `ink`, teks `on-ink` 600. Hover: latar `surface`, teks `text` |
| **Tombol utama** | Tinggi 52–54, radius pill, latar `mint`, teks `on-mint` Inter 600 15. Satu per layar |
| **Pil / tombol sekunder** | Tinggi 40, padding 0 16, latar `surface-2`, teks `text` 600 13,5. Terpilih: latar `ink`, teks `on-ink`. Tombol ikon bulat 40 × 40 |
| **Tag** | Padding 3 × 9, radius pill, Inter 600 11,5, pasangan tint + teks (2.3) |
| **Kartu** | Latar `surface`, radius 28, padding 22, tanpa garis dan bayangan |
| **Area unggah** | Kartu berarsir, tinggi minimal 220, ikon unggah dalam lingkaran `mint` 64 px, judul `title` 20, keterangan format dan batas ukuran. Saat menyeret berkas: garis 2 px `mint-graphic` |
| **Input** | Tinggi 48–50, radius 16, latar `surface`, garis 1 px `surface-3`, teks 14–15. Fokus: cincin `--nc-focus` |
| **Kotak centang izin** | Wajib dicentang sebelum tautan YouTube diproses; teks penuh terlihat, tidak disembunyikan di tooltip |
| **Penghitung** | Tombol − / + bulat 40 px mengapit angka Outfit 24 |
| **Kartu gaya caption** | Radius 20, latar `surface-2`, berisi bingkai `video-frame` 64 px dengan contoh caption, nama, dan deskripsi. Terpilih: cincin dalam 2 px `mint-graphic` |
| **Baris tahap** | Lingkaran status 36 px (2.5), nama tahap `title`, metadata kanan `body-sm` muted, bilah arsir 10 px untuk tahap berjalan |
| **Bilah progres** | Tinggi 8–10, radius pill, trek arsir, isi `mint-graphic`. Bagian yang belum selesai selalu arsir, bukan warna polos |
| **Thumbnail klip 9:16** | Radius 16, arsir sebelum dirender, frame video setelahnya. Durasi di kanan atas (overlay gelap), caption contoh dengan satu kata disorot `mint-text` |
| **Kartu klip** | Thumbnail + tag skor (`mint-tint`), durasi, judul usulan `title`, alasan singkat `caption` muted, tombol **Unduh MP4** (mint, kecil) dan **Putar** (pil). Klip gagal: thumbnail koral-tint, kode galat, tombol **Ulangi** |
| **Tabel** | Tanpa garis luar, baris dipisah `line`, padding sel 14 × 12, kepala kolom `label`. Kolom angka rata kanan dengan Outfit |
| **Kartu worker** | Titik status, nama Outfit 20, tag status, spesifikasi `body-sm`, tugas berjalan dengan bilah progres, tiga angka ringkas (tugas hari ini, kecepatan × waktu nyata, detak terakhir) |
| **Blok perintah** | Radius 18, latar `bg`, garis `line`, monospace 13 / 1,7, tombol **Salin perintah**. Token disamarkan `••••` |
| **Sakelar** | 40 × 24, mati `toggle-off`, hidup `mint-graphic` |
| **Tombol Google** | Mengikuti pedoman merek Google: latar putih, garis `#747775`, teks `#1F1F1F`, logo G berwarna; sama di dua mode |

---

## 6. Ikon

Gaya garis 24 × 24, stroke 2, ujung dan sambungan membulat (setara Lucide). Ukuran 18–20 px di nav dan tombol. Ikon selalu disertai label teks atau `aria-label`. Tidak memakai emoji.

---

## 7. Logo

Logo terpilih: **arah 1 · Bingkai potong**, yaitu bingkai vertikal mint dengan tombol putar, dipotong dari pita video yang diarsir. Maknanya: video panjang menjadi klip 9:16.

- **Simbol** dan **lockup** (simbol + wordmark "Nara Clipper" Outfit 600). Wordmark disimpan sebagai path, jadi tidak butuh font terpasang.
- **Varian warna**: `color-on-dark` (pita putih, bingkai mint), `color-on-light` (pita tinta, bingkai `#0FB98E`), `on-mint` (semua `#0B0B0C` di atas mint), `mono-black`, `mono-white`.
- **Ukuran kecil**: di 40 px ke bawah, pakai berkas `-small` yang pitanya warna polos 45%, karena arsir tidak terbaca. Ukuran minimal simbol 16 px, lockup 20 px tinggi.
- **Ruang kosong**: minimal setinggi bingkai tombol putar (± 25% tinggi simbol) di semua sisi.
- **Jangan**: mengganti warna mint dengan warna lain, memutar simbol, memberi bayangan atau gradasi, memisahkan tombol putar dari bingkai, atau menaruh varian berwarna di atas foto yang ramai (pakai mono).
- Ikon aplikasi, favicon, dan PNG ada di `logo/`.

---

## 8. Mode terang

- Pergantian lewat `document.documentElement.dataset.theme = "light" | "dark"`; bawaan mengikuti sistem, pilihan pengguna disimpan per akun.
- Semua token berpasangan; komponen tidak boleh memakai nilai hex langsung.
- Yang **tidak** berubah: latar mint dan teks di atasnya, bingkai video dan pratinjau caption, overlay video, tombol Google.
- Contoh lengkap: semua layar `Light-*` di canvas dan di `design-html/`.

---

## 9. Aksesibilitas

- Kontras teks minimal 4,5:1 untuk `text`, `text-muted`, `mint-text`, `coral-text`, dan `lilac-text` di atas `bg`, `surface`, dan tint pasangannya, di dua mode (sudah diperiksa). Teks di atas mint 14:1.
- Target sentuh minimal 40 × 40 px (44 px untuk nav dan tombol di HP).
- Fokus keyboard terlihat: cincin 2 px `mint-graphic` dengan jarak 2 px (`--nc-focus`).
- Status tidak hanya dibedakan dengan warna: tag selalu berisi kata ("Selesai", "Gagal: …"), dan tahap memakai bentuk berbeda (centang, persen, garis putus).
- Progres diumumkan lewat `aria-live="polite"` per perubahan tahap, bukan per persen.
- Gerakan: transisi 150–200 ms ease-out untuk hover dan pergantian pil. Bilah progres bergerak halus. Tidak ada animasi berulang selain arsir yang diam. Hormati `prefers-reduced-motion`.

---

## 10. Bahasa & teks antarmuka

- Antarmuka ID dan EN sejak Fase 1; teks ditulis singkat, kata kerja di tombol ("Buat klip", "Unduh semua (ZIP)", "Ulangi dengan pengaturan lain").
- Angka format Indonesia (`1,8 GB`, `30–60 dtk`, `19.12`) di bahasa ID, format Inggris di bahasa EN.
- Pesan galat menyebut apa yang terjadi dan apa yang bisa dilakukan, mengikuti kode galat mesin di PRD 6.4 (mis. "Gagal: berkas rusak di menit 31. Klip lain tetap bisa diunduh.").
- Nama produk selalu "Nara Clipper" (dua kata, C kapital); perintah CLI `naraclipper`.

---

## 11. Daftar layar Fase 1

| Layar | Berkas canvas | Isi |
|---|---|---|
| Buat klip | `Main` / `Light-Main` | Area unggah, tautan YouTube + konfirmasi izin, pengaturan bawaan (rasio, durasi, jumlah klip, bahasa, gaya caption), proses berjalan & selesai terakhir |
| Progres proses | `Proses` | Persen besar, lima tahap, pengaturan proses, worker yang mengerjakan, kandidat momen sementara, tombol batal |
| Hasil & unduhan | `Hasil` | 10 klip urut skor, unduh per klip dan ZIP, ulangi dengan pengaturan lain |
| Riwayat proses | `Riwayat` | Tabel proses dengan filter status |
| Worker | `Worker` | Kartu per worker, perintah pasang worker baru |
| Pengaturan | `Pengaturan` | Model AI, bawaan klip, penyimpanan & masa simpan, umum |
| Masuk | `Masuk` | Panel mint dengan pesan produk, Google + email |
| Hasil di HP | `HP-Hasil` | Daftar klip satu kolom untuk unduh dari ponsel |

Layar Fase 2–3 (editor transkrip + pratinjau, tinjau klien, dashboard agensi) disusun mengikuti dokumen ini saat fase itu dimulai.
