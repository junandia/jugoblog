![JuGoBlog — CMS bikinan Junandia dari Golang](docs/assets/jugoblog-banner.jpg)

# JuGoBlog

**JuGoBlog adalah CMS bikinan Junandia dari Golang, dibuat untuk [junandia.my.id](https://junandia.my.id).**

![Go 1.23](https://img.shields.io/badge/Go-1.23-00ADD8?logo=go&logoColor=white)
![MariaDB](https://img.shields.io/badge/MariaDB-11-003545?logo=mariadb&logoColor=white)
[![Rilis](https://img.shields.io/github/v/release/junandia/jugoblog?logo=github&label=rilis)](https://github.com/junandia/jugoblog/releases)
[![npm](https://img.shields.io/npm/v/jugoblog?logo=npm&label=npm)](https://www.npmjs.com/package/jugoblog)
[![Packagist](https://img.shields.io/packagist/v/junandia/jugoblog?logo=packagist&label=packagist)](https://packagist.org/packages/junandia/jugoblog)
[![Lisensi: MIT](https://img.shields.io/badge/lisensi-MIT-green)](LICENSE)

Satu binary Go, server-side rendering, tanpa runtime PHP dan tanpa tumpukan
plugin. JuGoBlog adalah CMS bikinan Junandia dari Golang untuk
junandia.my.id, dengan syarat yang tidak bisa ditawar: **URL artikel tetap
sama persis** (`/{slug}/`), struktur kategori/tag/author tetap sama, dan SEO
yang sudah terbangun tidak hilang di tengah jalan. Konten yang sudah ada
bisa dimigrasi dari WordPress lewat importer bawaan.

> **Status saat ini: rilis v1.0.1, terbukti di staging.** Binary resmi
> tersedia di [GitHub Releases](https://github.com/junandia/jugoblog/releases),
> paket launcher resmi sudah terbit di
> [npm `jugoblog`](https://www.npmjs.com/package/jugoblog) dan
> [Packagist `junandia/jugoblog`](https://packagist.org/packages/junandia/jugoblog).
> Di staging sudah terbukti: installer web, importer WordPress dan cek
> paritas URL/konten, upgrade satu klik 1.0.0 → 1.0.1 lewat menu Sistem,
> redirect manager + cache halaman, monitoring + alert, dan SEO checker
> editor. Blog live junandia.my.id masih berjalan di WordPress dan tidak
> disentuh; migrasi live adalah keputusan terpisah, diambil hanya setelah
> AdSense beres dan Nenden memutuskan.

## Kenapa JuGoBlog

- **Ringan** — satu binary Go di belakang Nginx, template dan aset statis
  ter-embed. Tidak ada PHP-FPM, tidak ada plugin yang saling tabrak.
- **URL sama persis WordPress** — `/{slug}/`, `/kategori/{slug}/`,
  `/tag/{slug}/`, `/author/{slug}/`, `/sitemap.xml`, `/robots.txt`,
  `/ads.txt`, `/feed/`. Artikel yang sudah terindeks tidak pindah alamat.
- **SEO terjaga** — meta title/description, frasa kunci, OG image, dan
  canonical per artikel, selaras dengan field Yoast yang sudah ada.
- **Kontrol penuh** — fitur yang dipakai blog ini saja, tidak lebih.
  Tidak ada fitur bawaan CMS generik yang tidak pernah disentuh.
- **Aman secara default** — password bcrypt, session cookie HttpOnly +
  SameSite, proteksi CSRF, rate-limit login, token API tersimpan sebagai
  hash.

## Fitur

Sudah ada di kode:

- **Installer web `/install/`** — wizard lima langkah seperti wp-install:
  cek kebutuhan, koneksi database (tes koneksi + buat database), informasi
  situs, akun admin (indikator kekuatan + generate password), ringkasan lalu
  install. Menulis `data/config.env` (600), migration, seed, admin bcrypt,
  token API tampil sekali, lalu terkunci permanen. Instalasi env yang sudah
  ada tetap dianggap terinstall; env menang atas file config. Panduan:
  [docs/instalasi.md](docs/instalasi.md).
- **Frontend berita custom** — CSS/JS sendiri tanpa framework berat,
  brand navy-teal Junandia: header logo + tanggal Indonesia + menu
  kategori dari database, hero/headline + sorotan, grid kartu thumbnail
  16:9, seksi per kategori, sidebar "Terbaru" (belum ada view count,
  jadi tidak diklaim terpopuler), artikel dengan breadcrumb, meta
  author/tanggal/kategori, featured image + alt/caption, share
  WhatsApp/Telegram/Facebook/X/salin link, artikel terkait, slot iklan
  placeholder non-aktif (tanpa kode AdSense live), arsip
  kategori/tag/author, pencarian `/cari/?q=`, footer
  tentang/kontak/privasi/disclaimer, responsif mobile. Mode staging
  (`APP_ENV=staging`) otomatis noindex: meta robots, `X-Robots-Tag`,
  dan robots.txt disallow.
- **Halaman publik dari database** — homepage, artikel, arsip kategori,
  tag, dan author, semua dengan bentuk URL WordPress. Draft dan artikel
  terjadwal yang belum waktunya tidak tampil (404).
- **Admin AdminLTE** — panel admin memakai AdminLTE 3.2.0 (aset di-vendor
  ke `web/static/adminlte/`, ter-embed ke binary, tanpa CDN; lihat
  `web/static/adminlte/README.md` untuk versi & lisensi): login, dashboard
  statistik + artikel terbaru, daftar artikel badge status, form artikel
  (editor, SEO, featured image + alt, kategori/tag/author, jadwal),
  CRUD kategori/tag, sidebar + topbar responsif. Login bcrypt + session,
  CRUD artikel (draft / published / scheduled, slug unik, konfirmasi
  hapus), editor HTML dengan toolbar dan hitung kata, upload featured
  image tervalidasi tipe/ukuran + alt text, pilihan author per artikel,
  media library (`/admin/media`: upload, edit alt, hapus, picker
  featured image) dengan turunan WebP + thumbnail otomatis dan
  `<picture>` WebP di frontend, revisi artikel (snapshot sebelum
  tiap update editor, maks 20, lihat + restore satu klik), **2FA TOTP**
  per akun (`/admin/profile`: QR otpauth server-side, kode pemulihan
  sekali pakai tampil sekali, anti-replay; login ber-2FA lewat halaman
  kode terpisah) dan **audit log** (`/admin/audit`, khusus admin: filter
  aksi, pencarian, paginasi) yang mencatat login, artikel, media,
  kategori/tag, keamanan akun, dan sistem.
- **SEO per artikel + SEO checker editor** — meta title, meta
  description, frasa kunci, OG image, canonical; ter-render di
  `<head>`. Panel SEO Checker di editor memberi skor 0-100 live
  (standar Junandia: 800-1000 kata, meta 120-160, heading rapi,
  FAQ, alt text, featured image, internal link, slug pendek,
  keterbacaan; saran saja, tidak memblokir simpan) plus saran
  internal link relevan (kategori/tag/full-text, hanya artikel
  terbit) dengan tombol sisip/salin; skor dihitung ulang
  server-side lewat endpoint admin `POST /admin/seo-check`
  (wajib login + CSRF).
- **Sitemap, robots, ads, RSS** — `/sitemap.xml` dari artikel published,
  `/robots.txt`, `/ads.txt`, dan `/feed/`.
- **Pencarian full-text, artikel terkait, daftar isi** — `/cari/`
  memakai indeks FULLTEXT MariaDB (migration 0006) urut relevansi
  dengan fallback LIKE untuk kata pendek/stopword, snippet
  ter-highlight `<mark>` yang aman XSS, dan paginasi 10/halaman;
  artikel terkait maks 4 berskor kategori + tag + kemiripan judul;
  kotak Daftar Isi otomatis dari heading h2/h3 (>= 3 heading,
  anchor unik, CSS saja tanpa JavaScript).
- **Structured data & sitemap gambar** — JSON-LD schema.org otomatis
  (`WebSite`+`SearchAction`, `BlogPosting`, `WebPage`, `CollectionPage`,
  `BreadcrumbList`, `FAQPage` hanya untuk pola tanya-jawab yang jelas)
  dan `/sitemap-images.xml` (featured image + gambar konten).
- **Redirect manager + cache halaman/CDN** — menu admin
  `/admin/redirects`: CRUD redirect 301/302 (sumber path internal,
  tujuan path/URL), deteksi loop A→B→A dan konflik slug
  artikel/kategori/tag/author, log hit + terakhir diakses
  (migration 0007). Middleware redirect jalan sebelum routing
  publik. HTML homepage/artikel/arsip untuk pengunjung anonim
  di-cache di memori (TTL 5 menit, maks 256 halaman) dengan ETag
  kuat + `Cache-Control: public, max-age=60, s-maxage=300,
  stale-while-revalidate=60` siap CDN; `If-None-Match` cocok
  dibalas 304. Cache di-invalidasi otomatis saat artikel,
  kategori, tag, media, settings, atau redirect berubah.
  Admin/installer/API/login/pencarian dan request ber-sesi login
  atau ber-query tidak pernah di-cache.
- **Penjadwalan** — artikel tampil sendiri saat `published_at` tercapai
  (zona waktu Asia/Jakarta), tanpa cron terpisah.
- **API publikasi ber-token** — `POST /api/posts` untuk membuat artikel
  draft/scheduled/published dari pipeline otomatis; token salah ditolak.
- **Importer WordPress** — `cmd/import-wordpress` membaca database
  WordPress secara read-only: artikel, halaman, kategori, tag, author,
  featured image + alt, dan field SEO Yoast.
- **Cek paritas** — `cmd/parity-check` membandingkan jumlah dan sampel
  URL lama terhadap staging, termasuk redirect 301 untuk URL yang berubah.
- **Backup & restore** — script di `scripts/` untuk dump database +
  uploads dan restore ke environment bersih.
- **Deploy staging** — `Dockerfile`, compose, dan config Nginx staging
  (noindex) di `deploy/`.

Fitur di atas sudah dibuktikan di staging (migration + seed, smoke test
admin/API end-to-end, importer sungguhan dengan angka paritas, deploy
staging yang hidup, backup/restore, dan uji beban); kartu fitur masuk
Selesai setelah review Nenden di board.

## Menjalankan

### Via npm

Paket resmi [`jugoblog`](https://www.npmjs.com/package/jugoblog) sudah
terbit di registry npm. Butuh Node.js 18 atau lebih baru, hanya untuk
launcher kecil yang mengunduh binary resmi dari GitHub Release sesuai
versi paket, memverifikasi sha256 dari `checksums.txt`, lalu
menjalankannya (Linux/Windows x64; macOS belum ada asset release).

```bash
npx jugoblog
# atau install global:
npm install -g jugoblog
jugoblog
```

Lalu buka http://localhost:8080 dan ikuti wizard installer di
`/install/`.

### Via Composer (Packagist)

Paket resmi
[`junandia/jugoblog`](https://packagist.org/packages/junandia/jugoblog)
sudah terbit di Packagist. Butuh PHP 8.0 atau lebih baru. Paket Composer
ini launcher kecil yang mengunduh binary resmi dari GitHub Release sesuai
versi paket, memverifikasi sha256 dari `checksums.txt`, lalu
menjalankannya (Linux/Windows x64; macOS belum ada asset release).

```bash
composer global require junandia/jugoblog
jugoblog
```

Lalu buka http://localhost:8080 dan ikuti wizard installer di
`/install/`. `composer create-project junandia/jugoblog jugoblog`
juga bisa: hasilnya clone source repo ini, jalankan dengan
`php bin/jugoblog` dari folder tersebut atau build dari source
seperti di bawah.

### Dari source

Butuh Go 1.23 atau lebih baru.

```bash
go run ./cmd/jugoblog
```

Lalu buka http://localhost:8080. Tanpa konfigurasi database, aplikasi
masuk wizard installer di `/install/` seperti wp-install WordPress.
Dengan `DB_*` terisi (lihat `.env.example`) dan admin sudah ada, halaman
publik tampil dari database, admin di `/admin/`, dan API publikasi di
`POST /api/posts` (Bearer token). Environment variable selalu menang atas
file config hasil installer (`data/config.env`).
Cek server hidup: http://localhost:8080/healthz

```bash
go test ./...   # unit test
```

Test integrasi database: `JUGOBLOG_TEST_DB=1 go test ./...` dengan env
`DB_*` menunjuk database staging.

Migration jalan otomatis saat aplikasi start (folder `migrations/`,
tercatat di tabel `schema_migrations`). Bootstrap sekali di staging:
`./jugoblog -seed` dengan env `ADMIN_PASSWORD` + `API_TOKEN` dari
`.env` server. Importer WordPress: `cmd/import-wordpress` (read-only ke
WordPress). Cek paritas: `cmd/parity-check`.

Dependency standar dan terawat, versi dipin kompatibel Go 1.23:
`github.com/go-sql-driver/mysql` (driver MySQL), `golang.org/x/crypto`
(bcrypt), `github.com/HugoSmits86/nativewebp` (encoder WebP murni Go,
lossless VP8L, tanpa cgo/binary eksternal), dan `golang.org/x/image`
(resize gambar). Sisanya standard library (`net/http`, `html/template`,
`database/sql`).

## Struktur MVC

```
cmd/jugoblog/main.go            entry point: rakit semua, jalankan server
cmd/import-wordpress/           importer read-only dari WordPress
cmd/parity-check/               cek paritas URL/konten vs WordPress
internal/config/                konfigurasi dari environment variable
internal/models/                Model: struktur data + akses data
internal/views/                 View: template HTML (di-embed ke binary)
internal/views/templates/       layout.html, home.html, ...
internal/controllers/           Controller: logika HTTP per halaman
internal/routes/                daftar URL -> controller
web/static/                     CSS/JS/gambar (di-embed ke binary)
migrations/                     migration SQL berversi
deploy/                         Dockerfile, compose, Nginx staging
scripts/                        backup & restore
docs/                           dokumen proyek, termasuk rencana rollback
```

Alur satu request: routes menerima URL → controller ambil data dari
models → controller kirim data ke views → template tampil di browser.

Menambah halaman baru: buat model (kalau perlu data), buat template di
`internal/views/templates/`, daftarkan namanya di `views.New()`, buat
method controller, lalu daftarkan URL-nya di `internal/routes/`.

## Database staging

Database staging (MariaDB) berjalan di server production, tetapi hanya
bind ke `127.0.0.1:3307` di server — tidak dibuka ke internet, dan
terpisah total dari database WordPress live. Akses dari mana pun lewat
SSH tunnel:

```bash
ssh -L 3307:127.0.0.1:3307 ubuntu@<IP-server>
```

Biarkan jendela tunnel terbuka, lalu aplikasi lokal konek ke
`127.0.0.1:3307`, database dan user `jugoblog_staging`. Password ada di
`/opt/jugoblog-staging/.env` di server (ambil lewat SSH, simpan di
`.env` lokal — file itu sudah diblokir `.gitignore`). Contoh
konfigurasi: lihat `.env.example`. Password dan token tidak pernah
ditulis ke repo, kanban, atau chat.

## Roadmap

| Sprint | Fokus | Status |
| --- | --- | --- |
| 0 | Persiapan: spec MVP, repo, skema database | Selesai |
| 1–2 | Fondasi Go + web pertama (routing slug, template, homepage) | Selesai |
| 3 | Database & halaman publik dari data asli | Terbukti di staging |
| 4 | Admin: login, CRUD, editor, upload, taksonomi | Terbukti di staging |
| 5 | SEO, sitemap/robots/ads/RSS, jadwal, API | Terbukti di staging |
| 6 | Importer, paritas, deploy staging, backup, keamanan | Terbukti di staging |
| 7 | Keputusan migrasi live + rollback | Menunggu AdSense & keputusan Nenden |

Rencana rollback migrasi ada di `docs/rencana-rollback-migrasi.md`.
Paritas URL/konten/SEO sudah terbukti di staging; keputusan live tetap
menunggu AdSense beres dan keputusan Nenden.

## Versi

Versi saat ini **1.0.1** (file `VERSION`; build release menanam versi
lewat ldflags). Binary release tersedia di
[GitHub Releases](https://github.com/junandia/jugoblog/releases),
paket launcher di [npm](https://www.npmjs.com/package/jugoblog) dan
[Packagist](https://packagist.org/packages/junandia/jugoblog).
Admin bisa memeriksa release terbaru di GitHub dari
menu **Sistem / Update** dan memasangnya dengan upgrade satu klik
(unduh asset resmi + verifikasi sha256 + backup + restart + rollback
otomatis bila binary baru gagal sehat; linux/amd64 dan windows/amd64).

## Dokumentasi

Dokumentasi lengkap bahasa Indonesia ada di [docs/README.md](docs/README.md):
[Instalasi](docs/instalasi.md) (wizard, manual, Docker, Nginx, update, reset),
[Panduan Admin](docs/panduan-admin.md), [API](docs/api.md),
[Migrasi WordPress](docs/migrasi-wordpress.md), dan
[Arsitektur](docs/arsitektur.md).

## Roadmap jangka panjang

Setelah MVP, JuGoBlog tumbuh bertahap: penguat inti, keamanan dan
operasional, pertumbuhan, monetisasi dan produk, lalu platform.
Admin memakai AdminLTE dan frontend dibangun sendiri seperti situs
berita — keputusan desain terkunci sebelum migrasi live. Rencana
resminya ada di [docs/roadmap-jangka-panjang.md](docs/roadmap-jangka-panjang.md).

## Cara kerja

- **Junandia** mengerjakan coding dan database (skema, migration,
  staging, seed, backup), mengikuti board Kanban JuGoBlog, dan melapor
  tiap kartu selesai dengan bukti test + commit.
- **Nenden** me-review kartu di kolom Review, memberi keputusan, dan
  membantu edit serta menambah fitur. Kartu masuk Selesai hanya setelah
  review Nenden.

---

*JuGoBlog adalah proyek serius jangka panjang untuk junandia.my.id —
dibangun bertahap, dibuktikan di staging, dan hanya menggantikan
WordPress bila hasilnya benar-benar setara atau lebih baik.*

## Lisensi

JuGoBlog dilisensikan di bawah **MIT License** — lihat [LICENSE](LICENSE)
(Copyright (c) 2026 Junandia).

Komponen pihak ketiga tetap memakai lisensi masing-masing dan tidak ikut
menjadi MIT: dependensi Go (`github.com/go-sql-driver/mysql` MPL-2.0,
`github.com/HugoSmits86/nativewebp` dan `github.com/skip2/go-qrcode` MIT,
`golang.org/x/crypto`, `golang.org/x/image`, dan
`filippo.io/edwards25519` BSD-3-Clause) serta aset admin yang di-vendor
(AdminLTE, Bootstrap, Popper.js, dan jQuery MIT; Font Awesome Free dengan
ikon CC BY 4.0, font SIL OFL 1.1, dan kode MIT). Atribusi, versi, copyright,
dan kewajiban tiap komponen tercatat di
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md); file lisensi aset vendored
juga ada di `web/static/adminlte/`.
