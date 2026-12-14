# M7b · Banyak provider AI, model fallback, round robin

## Tujuan

Satu workspace bisa menyimpan beberapa koneksi AI (Claude-compatible atau OpenAI-compatible) dan menyusun **rantai model** untuk pemilihan momen:

- model dengan prioritas sama dipakai bergiliran per run (round robin);
- prioritas yang lebih rendah menjadi fallback;
- heuristik offline tetap menjadi lapisan terakhir.

Fitur ini masuk sebelum tag v1.0.0. Permintaan pengguna tanggal 14 Desember 2026.

## Bagian PRD

- §4.18 "Provider AI": protokol, base URL, kunci sendiri, model per tugas, bisa sepenuhnya lokal. Fitur ini memperluasnya dari satu provider menjadi banyak. Penyimpangan dicatat di `docs/decisions.md` sebagai D50.
- §6.3 dan aturan nomor 2 di bagian keluaran model:
  - JSON rusak diulang maksimal 2 kali;
  - model tidak bisa dihubungi → heuristik (`E_LLM_UNAVAILABLE`).

  Aturan ini diperluas: sebelum jatuh ke heuristik, worker mencoba model berikutnya di rantai.
- §5.5: invarian domain (uang, snapshot) tidak tersentuh.
- Flag `llm_moments` tetap berlaku. Kalau off, rantai tidak dikirim ke worker.

## Temuan kode

- Tabel `ai_provider` (migrasi 00003): satu baris per tenant (PK `tenant_id`). Isinya `protocol`, `base_url`, `api_key_enc`, `api_key_hint`, `models` JSONB `{moments: …}`. Tabel ber-RLS.
- `be/internal/ai`:
  - `Service.Get/Put/Credentials`;
  - HTTP `GET/PUT /ai-providers` dengan permission `aiProviders.manage`;
  - kunci dienkripsi dengan keyring `APP_ENCRYPTION_KEYS`; API hanya mengembalikan hint 4 karakter (D-M4).
- `wire.go` → `jobs.Service.LLM`: membangun satu `jobsdomain.LLM{Protocol, BaseURL, APIKey, Model}`. `worker.go` mengirimnya sebagai `params.llm` di job `moments.suggest`. Pada rerun dengan `candidates`, `llm = nil`.
- Engine:
  - `worker/stage.py:llm(spec)` → satu adapter;
  - `moments.pick(analysis, settings, adapter)`, dengan cache dikunci `adapter.name`;
  - di `_pick`, `LlmUnavailable` mematikan LLM untuk seluruh video, dan JSON rusak setelah 2 kali ulang membuat bagian itu memakai heuristik;
  - CLI `--llm SPEC` dan `doctor --llm`.
- Dashboard: `features/ai/ai-provider-page.tsx` (satu form) dan route `admin.administration.ai-provider`.
- Kontrak: `AiProviderRequest/Response` di `@app/contracts`, plus OpenAPI `/api/v1/ai-providers`.

## Asumsi

Asumsi 1 sampai 4 sudah dikonfirmasi pengguna lewat picker pada 14 Desember 2026.

1. **Struktur dua tingkat** (dikonfirmasi):
   - `ai_connection`: nama, protokol, base URL, kunci terenkripsi, hint;
   - `ai_model`: koneksi, tugas, model, prioritas, aktif.

   Satu kunci bisa dipakai beberapa model.
2. **Round robin per prioritas** (dikonfirmasi):
   - Server menyusun rantai saat job `moments.suggest` di-claim.
   - Dari grup prioritas terkecil, model aktif yang `last_used_at`-nya paling lama dipakai lebih dulu. Model itu diberi `last_used_at = now()`.
   - Urutan rantai: model terpilih, sisa grup yang sama (urut `last_used_at`), lalu grup prioritas berikutnya.
3. **Pemicu fallback** (dikonfirmasi):
   - Gagal hubung (timeout, rate limit, 5xx, kunci salah, model tidak ada) → model berikutnya. Model yang gagal dilewati untuk sisa video.
   - JSON masih rusak setelah 2 kali ulang → bagian itu dicoba dengan model berikutnya. Bagian selanjutnya kembali memakai model sehat pertama.
   - Heuristik dipakai hanya bila semua model gagal.
4. **Rilis**: sebelum v1.0 (dikonfirmasi).
5. Migrasi `00006_ai_chain.sql`:
   - Data baris `ai_provider` dipindahkan menjadi 1 koneksi ("Default") dan 1 model prioritas 1.
   - Setelah itu `ai_provider` di-drop di migrasi yang sama. Ini aman karena belum ada rilis publik; pola expand → contract baru wajib setelah v1.0.
6. Tugas yang punya model tetap hanya `moments`. Transkripsi tetap lokal (whisper). Kolom `task` disiapkan agar Fase 2 bisa menambah tugas tanpa migrasi bentuk.
7. `model` boleh kosong. Kosong berarti default engine sesuai protokol: `claude-opus-5-5` untuk Claude. Untuk OpenAI, model wajib diisi.
8. Batas: 20 koneksi dan 20 model per workspace. Prioritas berupa bilangan bulat 1–99.
9. **API**, semuanya di bawah `aiProviders.manage` dan diaudit:
   - `GET /ai-connections`, `POST /ai-connections`, `PATCH /ai-connections/:id`, `DELETE /ai-connections/:id`.
     - Kunci tidak pernah dikembalikan; respons hanya membawa `keyHint`.
     - Di PATCH, `apiKey` yang dikosongkan menghapus kunci, sedangkan field yang tidak dikirim membuat kunci tetap.
     - Menghapus koneksi juga menghapus model-modelnya (cascade).
   - `GET /ai-models`, `POST /ai-models`, `PATCH /ai-models/:id`, `DELETE /ai-models/:id`.

   Endpoint lama `/ai-providers` dihapus. Endpoint itu belum pernah dirilis.
10. **Kontrak worker**:
    - `params.llm` (objek) diganti `params.llms` (array berurutan `{protocol, base_url, api_key, model}`).
    - Worker lama tidak perlu didukung karena belum ada rilis.
    - Saat rerun dengan `candidates`, `llms` tidak dikirim.
11. **Engine**:
    - Adapter baru `Chain(adapters)`, dibuat dari `llms`.
    - CLI `--llm` menerima daftar yang dipisah koma: `--llm claude,openai:qwen3@http://gpu:11434/v1`.
    - `doctor --llm` memeriksa setiap entri.
    - Kunci cache momen memakai nama semua adapter sesuai urutan rantai.
12. **Jejak model**:
    - Peringatan `E_LLM_UNAVAILABLE` dan `E_LLM_INVALID` menyebut model yang gagal dan model penggantinya. Kode baru `W_LLM_FALLBACK` (prefiks `W_` seperti `W_HDR_NOT_TONEMAPPED`, karena tidak ada di tabel PRD) dipakai bila ada model yang dilewati tetapi hasil tetap dari LLM. `E_LLM_UNAVAILABLE`/`E_LLM_INVALID` hanya muncul bila hasilnya heuristik.
    - `Moment.method` tetap `llm`/`heuristic`. Field `model` ditambahkan ke kandidat yang disimpan di run.
    - Halaman hasil menampilkan satu baris kecil: "Momen dipilih oleh MODEL", ditambah "(fallback)" bila model pertama dilewati. Dikonfirmasi pengguna.
   - Run menyimpan `moments_model` (teks, boleh null untuk heuristik) dan `moments_fallback` (bool).
13. Wizard setup tidak menyentuh provider AI, jadi tidak diubah.
14. **Uji koneksi lewat worker** (dikonfirmasi):
    - `POST /ai-connections/:id/test` membuat job `llm.ping` tanpa run, mirip `source.download`. `dedup_key` = `llm.ping:<connection>`.
    - Saat claim, worker menerima kredensial koneksi itu dan model pertamanya (atau default protokol).
    - Engine mengirim satu permintaan kecil berskema JSON dengan `max_tokens` kecil, lalu melaporkan `{ok, latency_ms, model, error}`.
    - Server menyimpan `last_test_at`, `last_test_ok`, `last_test_ms` dan `last_test_error` di `ai_connection`.
    - Dashboard menampilkan status "menguji…" lalu hasilnya lewat polling `GET /ai-connections` setiap 2 detik selama ada uji berjalan.
    - Tanpa worker online, uji tetap antre dan UI menampilkan "menunggu worker".

## Langkah

1. Migrasi 00006: tabel baru dengan RLS dan kebijakan `tenant_isolation`, indeks `(tenant_id, task, priority)`, pemindahan data, lalu drop `ai_provider`.
2. Query sqlc di `queries/ai.sql`, berisi CRUD dan `PickModels(task)`. `PickModels` membaca model aktif berurutan dengan `FOR UPDATE SKIP LOCKED` lalu memperbarui `last_used_at` model terpilih. Setelah itu jalankan `sqlc generate`.
3. Ubah `be/internal/ai` ke pola modul (domain, application, infrastructure, http): `Connection`, `Model`, validasi URL yang sama dengan sekarang, audit, dan `Chain(ctx)` yang mengembalikan kredensial terdekripsi.
4. `jobs`: `domain.LLM` menjadi `[]LLM`, `params.llms`, dan rakitan baru di `wire.go`.
5. Tambahkan endpoint baru ke OpenAPI dan hapus `/ai-providers`. Perbarui tipe di `@app/contracts` dan TRUNCATE list di tes.
6. Engine:
   - `Chain` di `moments/llm.py`;
   - logika fallback per bagian di `_pick`;
   - kode peringatan baru;
   - `stage.py` membaca `llms`;
   - CLI koma dan `doctor`.
7. Dashboard, halaman "AI provider" dengan dua bagian:
   - Koneksi: tabel, dialog tambah/ubah, hapus dengan konfirmasi.
   - Rantai model: tabel yang dikelompokkan per prioritas, dengan input prioritas, toggle aktif, dan label "bergiliran" bila satu grup berisi lebih dari satu model.

   Teks halaman ini berbahasa Inggris, sama seperti halaman admin lain dari boilerplate (Workers, Users, dan seterusnya). Baris "Momen dipilih oleh…" di halaman hasil dan teks peringatan memakai i18n ID/EN.
8. Dokumentasi:
   - `docs/decisions.md` D50;
   - CHANGELOG;
   - halaman konfigurasi di repo situs bila menyebut `/ai-providers`.
9. Screenshot `ai-provider.png` diambil ulang dengan kunci dummy, tanpa hint kunci asli.

## Berkas yang disentuh

- Server:
  - `be/internal/platform/postgres/migrations/00006_ai_chain.sql`, `queries/ai.sql`, `queries/sources.sql` (hapus query lama), `store/*` (hasil generate);
  - `be/internal/ai/**`, `be/internal/jobs/{domain,application}`, `be/internal/server/wire.go`;
  - `be/internal/platform/docs/openapi.json`;
  - `be/internal/server/{nara_test,server_test,results_test}.go`.
- Engine:
  - `engine/src/naraclipper/core/moments/{__init__,llm}.py`, `worker/stage.py`, `cli/__init__.py`;
  - `engine/tests/test_moments*.py`, `test_worker*.py`.
- Dashboard dan kontrak:
  - `fe/apps/admin/src/features/ai/*`, i18n;
  - `fe/packages/contracts/src/*`.
- Dokumen: `docs/decisions.md`, `CHANGELOG.md`, `screenshots/ai-provider.png`.

## Skema, resep, dan migrasi

- Skema resep tidak berubah.
- Migrasi: `00006_ai_chain.sql` dengan Down yang membuat ulang `ai_provider` dari model prioritas teratas.

## Tes

- Go e2e:
  - CRUD koneksi/model, RLS, kunci tidak pernah keluar, audit tanpa rahasia;
  - urutan rantai di params job;
  - rotasi round robin pada dua run berturut-turut;
  - prioritas rendah selalu di belakang;
  - flag `llm_moments` off → tanpa `llms`;
  - rerun → tanpa `llms`;
  - migrasi memindahkan baris lama.
- Engine:
  - `Chain`: model 1 tidak bisa dihubungi → model 2 dipakai, dan peringatannya menyebut keduanya;
  - JSON rusak di model 1 untuk satu bagian → model 2 hanya untuk bagian itu;
  - semua gagal → heuristik;
  - kunci cache berubah bila urutan berubah;
  - parsing CLI koma.
- Dashboard: tes vitest halaman (render grup, label bergiliran) dan e2e Playwright yang ada diperbarui.

## Risiko

- **Kualitas klip berbeda antar run** bila satu grup berisi model yang berbeda. Mitigasinya: dokumentasi menyarankan satu grup = model setara (misalnya beberapa kunci atau beberapa server untuk model yang sama).
- **Kunci lebih banyak di params job.** Semua kunci di rantai ikut terkirim ke worker yang meng-claim job, sama seperti sekarang (D-M5 A13). Kredensial dirakit saat claim dan tidak disimpan di `job.params`. `Job.Params` juga tidak pernah diserialisasi ke API (`json:"-"`).
- **Biaya**: fallback karena JSON rusak bisa memanggil model kedua. Batasnya tetap 3 percobaan per model per bagian.
- **Contention `last_used_at`**: `SKIP LOCKED` membuat dua claim serentak memilih model berbeda, bukan saling menunggu.
