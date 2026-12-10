# Logo Nara Clipper

Arah terpilih: **Bingkai potong**: bingkai vertikal mint dengan tombol putar, dipotong dari pita video yang diarsir. Aturan pemakaian ada di `DESIGN.md` bagian 7.

## SVG (`svg/`)

| Berkas | Pakai untuk |
|---|---|
| `nara-clipper-lockup-color-on-dark.svg` | Header di latar gelap (bawaan dashboard) |
| `nara-clipper-lockup-color-on-light.svg` | Header di latar terang, dokumen, situs |
| `nara-clipper-lockup-on-mint.svg` | Di atas latar mint (panel Masuk, banner) |
| `nara-clipper-lockup-mono-black.svg` / `-mono-white.svg` | Satu warna: watermark, cetak, di atas foto |
| `nara-clipper-symbol-*.svg` | Simbol saja, ukuran > 40 px |
| `nara-clipper-symbol-*-small.svg` | Simbol ukuran ≤ 40 px (pita polos 45%, tanpa arsir) |
| `nara-clipper-wordmark-*.svg` | Tulisan saja (path, tanpa font) |
| `app-icon-dark.svg` / `app-icon-mint.svg` | Ikon aplikasi/PWA bersudut membulat |
| `app-icon-dark-square.svg` | Sumber ikon persegi (iOS/Apple touch menambah sudut sendiri) |

Semua SVG berlatar transparan (potongan memakai mask), jadi aman di latar apa pun yang sesuai variannya.

## PNG (`png/`)

- `symbol-color-on-dark-{1024,512,256,128,64,48}.png`, `symbol-color-on-light-{1024,512,256,128}.png`
- `app-icon-dark-{1024,512,192}.png`, `app-icon-mint-{1024,512,192}.png`, `app-icon-dark-square-1024.png`
- `apple-touch-icon-180.png`, `favicon-{16,32,48}.png`
- `lockup-<varian>-240h.png`

## Favicon

`favicon.svg` (utama) + `favicon.ico` (16/32/48) untuk browser lama.

```html
<link rel="icon" href="/favicon.svg" type="image/svg+xml">
<link rel="icon" href="/favicon.ico" sizes="any">
<link rel="apple-touch-icon" href="/apple-touch-icon-180.png">
```

Warna: mint `#42F5C8` (di mode terang untuk garis/logo `#0FB98E`), tinta `#141416`, gelap `#0B0B0C`, putih hangat `#F4F4F2`. Wordmark: Outfit SemiBold (SIL Open Font License).
