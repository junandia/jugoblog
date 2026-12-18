# Aset AdminLTE (vendored, tanpa CDN)

Panel admin JuGoBlog memakai **AdminLTE 3.2.0** (rilis stabil seri 3.2.x).
Aset di folder ini diunduh dari paket npm resmi dan di-embed ke binary Go
(`web/web.go`), jadi admin jalan tanpa CDN dan tanpa internet.

| Paket | Versi | File yang diambil |
|---|---|---|
| `admin-lte` | 3.2.0 | `css/adminlte.min.css` (sudah termasuk Bootstrap 4.6.1 CSS), `js/adminlte.min.js` |
| `bootstrap` | 4.6.1 | `js/bootstrap.bundle.min.js` (termasuk Popper) |
| `jquery` | 3.6.4 | `js/jquery.min.js` |
| `@fortawesome/fontawesome-free` | 5.15.4 | `css/fontawesome.min.css`, `css/solid.min.css`, `css/regular.min.css`, `webfonts/fa-solid-900.woff2`, `webfonts/fa-regular-400.woff2` |

Sumber tarball: registry.npmjs.org (`admin-lte/-/admin-lte-3.2.0.tgz`, dst.).
Hanya CSS/JS/ikon yang dipakai panel admin yang di-vendor — demo, plugin
(Select2, DataTables, chart, dll.), dan halaman contoh AdminLTE tidak dibawa.
Font Source Sans Pro tidak di-vendor; browser memakai fallback font sistem
dari CSS AdminLTE.

Lisensi: AdminLTE, Bootstrap, dan jQuery MIT; Font Awesome Free sesuai
`LICENSE-fontawesome`. File lisensi masing-masing ada di folder ini
(`LICENSE`, `LICENSE-bootstrap`, `LICENSE-jquery`, `LICENSE-fontawesome`).
`bootstrap.bundle.min.js` juga memuat Popper.js 1.16.1 (MIT, Copyright (c)
2016 Federico Zivolo and contributors). Atribusi lengkap semua komponen
pihak ketiga ada di `THIRD-PARTY-NOTICES.md` di root repo; JuGoBlog sendiri
MIT (file `LICENSE` di root repo).

Override brand navy-teal Junandia ada di `web/static/css/admin.css`,
JS admin kecil di `web/static/js/admin.js` — jangan edit file minified di sini.
Update versi: unduh tarball rilis baru, ganti file di atas, catat versi baru
di tabel ini dan di README utama.
