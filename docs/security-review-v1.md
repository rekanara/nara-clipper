# Pemeriksaan keamanan v1.0 (M7)

Tanggal: 2026-12-13. Cakupan sesuai PRD §8.1 M7: token, URL bertanda tangan, sandbox unduhan, ditambah header, CORS, IDOR, log, dan audit. Review dikerjakan oleh reviewer independen (read-only) lalu diverifikasi di kode. Semua temuan HIGH dan MEDIUM diperbaiki sebelum rilis; temuan LOW dicatat di bawah beserta keputusannya.

## Temuan yang diperbaiki

| # | Tingkat | Temuan | Perbaikan | Bukti |
| --- | --- | --- | --- | --- |
| 1 | HIGH | IP klien bisa dipalsukan. nginx menambahkan `X-Forwarded-For` kiriman klien, dan Fiber mengembalikan header itu mentah-mentah. Akibatnya semua rate limit (login, 2FA, lupa sandi) bisa dilewati dan IP di audit `source.rights_confirmed` bisa dipalsukan. | nginx kini **menimpa** header (`proxy_set_header X-Forwarded-For $remote_addr`) dan Fiber memakai `EnableIPValidation`. Bila ada proxy TLS di depan, dokumentasi menyarankan `set_real_ip_from`. | `fe/apps/admin/nginx.conf`, `be/internal/server/server.go`; `nginx -t` OK |
| 2 | MEDIUM | Tantangan 2FA (TOTP) tidak membatasi jumlah kode salah. Ditambah #1, kode 6 digit bisa ditebak habis-habisan selama 5 menit. | Setiap kode salah menambah `attempts` token tantangan. Setelah `MaxCodeAttempts` (5), token mati, sehingga kode benar pun ditolak. | `auth/application/twofactor.go`, query `FindUserToken`; test `TestRoleRequiredTwoFactorAndBackupCodes` |
| 3 | MEDIUM (fungsional) | CSP `connect-src 'self'` tanpa `media-src` memblokir unggahan bagian langsung ke storage dan pratinjau video dari origin MinIO di stack produksi. | CSP dirender saat container start dari `STORAGE_ORIGIN` (template envsubst image nginx) ke `connect-src` dan `media-src`. | `fe/apps/admin/security-headers.conf`, `Dockerfile`; header diverifikasi di image |
| 4 | — | URL worker 2 jam (PRD: 60 menit). | `urlTTL` = 60 menit (D45). | `jobs/application/worker.go` |

## Temuan LOW yang diterima atau ditunda

| # | Temuan | Keputusan |
| --- | --- | --- |
| L1 | Access token (15 menit) tetap berlaku setelah logout atau pencabutan sesi; aliran SSE paling lama 50 detik. | Diterima untuk v1.0. Refresh token dicabut seketika dan dideteksi bila dipakai ulang. Daftar cabut `sid` di Redis bisa ditambahkan bila dibutuhkan. |
| L2 | URL unduhan pengguna tanpa `Content-Disposition`, dan URL PUT worker tidak mengunci Content-Type/ukuran. | Ditunda ke v1.0.x. Dampaknya: klip terbuka di tab alih-alih tersimpan dengan nama rapi. Worker jahat hanya bisa menyajikan HTML di origin storage, bukan origin app. |
| L3 | Server memercayai sha256 sumber yang dilaporkan worker; `URLMaxBytes` tidak dicek ulang di server. | Ditunda. Butuh token worker milik workspace yang sama, jadi dampaknya hanya salah dedup di workspace sendiri. |
| L4 | Media yang dibuat khusus bisa membuat ffmpeg diam tanpa output dan menahan worker; tidak ada batas waktu per tahap; `NARACLIPPER_MEM_LIMIT_MB` bawaannya 0. | Ditunda ke v1.0.x: batas waktu per jenis tugas di `_stage`. Mitigasi sekarang: batas memori/CPU di contoh compose dan pembatalan job dari dashboard. |
| L5 | Worker menerima URL server `http://`, sehingga token bisa lewat tanpa enkripsi bila salah konfigurasi. | Ditunda. Dokumentasi memakai https; compose memakai jaringan internal. |
| L6 | Unduhan YouTube bisa memakai disk ±2× batas ukuran sebelum ditolak (video + audio). | Diterima. Batas akhir tetap ditegakkan. |
| L7 | Admin workspace bisa menghapus worker bersama. | Relevan di Fase 2 (multi-workspace). Dicatat untuk Fase 2. |
| L8 | Sumber dipakai bersama dalam satu workspace. | Sesuai PRD §2 Fase 1. Ditinjau ulang untuk isolasi clipper di Fase 2. |

## Diperiksa dan aman

- **Token worker:** disimpan sebagai hash SHA-256 (256 bit acak, ditampilkan sekali). Pencabutan langsung berlaku dan job yang dipegang worker itu kembali ke antrean.
- **Pemisahan token:** `/worker/v1` hanya menerima prefiks `ncw_`, sedangkan `/api/v1` hanya JWT HS256 dengan exp.
- **Lingkup worker:** klaim hanya di tenant worker sendiri. Heartbeat, unggah, selesai, dan gagal mensyaratkan `worker_id` pemegang job.
- **Nama berkas unggahan worker:** dibatasi regex dengan templat kunci tetap per jenis tugas, jadi tidak ada path traversal.
- **Sesi pengguna:**
  - cookie refresh `HttpOnly; Secure; SameSite=Strict` dengan path terbatas;
  - rotasi refresh dengan deteksi pemakaian ulang yang mencabut seluruh keluarga token;
  - access token 15 menit.
- **URL bertanda tangan:**
  - unggah bagian 15 menit, terikat sha256 bagian;
  - unduh pengguna dan worker 60 menit;
  - satu URL untuk satu kunci objek;
  - kebijakan bucket hanya membuka `*/public/*`.
- **Tautan YouTube:**
  - https saja, tanpa port atau kredensial, dengan allowlist host, regex ID, dan URL kanonik, jadi tidak ada SSRF;
  - yt-dlp dijalankan dengan `--ignore-config --no-playlist` dan `--`, dengan batas durasi, ukuran, dan waktu.
- **ffmpeg/ffprobe:** `-protocol_whitelist file,pipe`, format dideteksi dari magic bytes, dengan timeout.
- **Worker:**
  - satu `mkdtemp` per job, dihapus setelah selesai;
  - container non-root, read-only, `cap_drop: ALL`, `no-new-privileges`;
  - entri ZIP hanya nama berkas (basename).
- **Endpoint run:** semuanya lewat `ownRun` (pemilik = pemanggil), jadi tidak ada IDOR.
- **SSE:** bearer dikirim lewat header, bukan query string.
- **CORS:** mati bila origin-nya sama.
- **Batas body:** 12 MiB di Fiber dan nginx.
- **Log dan audit:** access log hanya mencatat metode dan path; baris request httpx di worker (berisi URL bertanda tangan) dibungkam; audit meredaksi rahasia di semua kedalaman.
- **Belum di app:** HSTS harus dipasang di titik TLS berakhir.

## Proses rilis

- Pemindaian dependensi dan image di CI (job `security`, workflow `release`).
- Image ditandatangani cosign dan disertai SBOM SPDX.
- Laporan kerentanan lewat [SECURITY.md](../SECURITY.md).
