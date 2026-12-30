![JuGoBlog — CMS bikinan Junandia dari Golang](docs/assets/jugoblog-banner.jpg)

# JuGoBlog

**Bahasa Indonesia** | [English](README.en.md)

**JuGoBlog adalah CMS bikinan Junandia dari Golang, dibuat untuk [junandia.my.id](https://junandia.my.id).**

![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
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

> **Versi saat ini: v1.1.0.** Binary resmi tersedia di
> [GitHub Releases](https://github.com/junandia/jugoblog/releases), dan paket
> launcher resmi sudah terbit di
> [npm `jugoblog`](https://www.npmjs.com/package/jugoblog) dan
> [Packagist `junandia/jugoblog`](https://packagist.org/packages/junandia/jugoblog).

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
  kategori/tag/author, seri artikel dwibahasa (kotak seri
  prev/next + arsip `/seri/{slug}/` dan `/en/series/{slug}/`),
  kotak author + profil author kaya E-E-A-T (avatar, bio dwibahasa,
  keahlian, tautan profil, artikel lain author),
  pencarian `/cari/?q=`, footer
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
  (editor, SEO, featured image + alt, kategori/tag/author, seri +
  nomor bagian, jadwal), CRUD kategori/tag/seri, sidebar + topbar responsif. Login bcrypt + session,
  CRUD artikel (draft / menunggu review / disetujui / terjadwal / terbit,
  slug unik, konfirmasi
  hapus), editor HTML dengan toolbar dan hitung kata, upload featured
  image tervalidasi tipe/ukuran + alt text, pilihan author per artikel,
  media library (`/admin/media`: upload, edit alt, hapus, picker
  featured image) dengan optimasi gambar v2: WebP lossy/lossless
  cerdas (terkecil per gambar), varian responsif 320/640/960/1280
  untuk `srcset`/`sizes` kartu/hero/featured/isi artikel,
  `width`/`height` anti-CLS, preload + `fetchpriority` untuk gambar
  LCP dan lazy loading sisanya, plus regenerasi varian media lama
  satu klik dengan laporan penghematan, revisi artikel (snapshot sebelum
  tiap update editor, maks 20, lihat + restore satu klik), **2FA TOTP**
  per akun (`/admin/profile`: QR otpauth server-side, kode pemulihan
  sekali pakai tampil sekali, anti-replay; login ber-2FA lewat halaman
  kode terpisah) dan **audit log** (`/admin/audit`, khusus admin: filter
  aksi, pencarian, paginasi) yang mencatat login, artikel, media,
  kategori/tag, keamanan akun, dan sistem.
- **Blok tutorial di editor** — tombol sisip satu klik untuk blok
  kode (label bahasa, tombol Salin, syntax highlight self-host tanpa
  CDN), callout info/peringatan/bahaya/tips, langkah bernomor, tabel
  responsif, checklist siap pakai, tombol CTA (URL tervalidasi), dan
  embed YouTube lite (thumbnail dulu, iframe `youtube-nocookie`
  setelah klik, tanpa autoplay), plus pratinjau per tema
  (berita/minimal/gelap/majalah) di editor. Markup `jb-*` lolos
  sanitizer allowlist; script/event handler di dalam blok tetap
  dibuang, artikel lama tanpa blok tidak berubah.
- **Form kontak + form builder ringan** — form kontak bawaan di
  `/kontak/` (Inggris `/en/contact/`, tautan di header/footer)
  dan form buatan admin di `/form/{slug}/` (menu **Formulir /
  Kontak**, khusus admin): field teks/email/telepon/URL/angka/
  tanggal/textarea/select/radio/checkbox persetujuan dengan
  validasi server per tipe, kiriman tersimpan sebagai salinan
  inbox admin (tandai dibaca, hapus, retensi otomatis default
  180 hari) dan diteruskan ke email admin via SMTP existing
  dengan Reply-To pengirim (status email dicatat jujur bila
  SMTP belum diatur), halaman terima kasih, anti-spam honeypot
  + rate-limit hash IP, captcha Cloudflare Turnstile opsional
  yang hanya aktif dengan kunci milik admin sendiri.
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
- **Audit kualitas konten & internal link se-situs** — menu admin
  **Audit Konten** (`/admin/content-audit`, admin/editor) memindai
  semua artikel terbit: konten tipis, tanpa featured image/meta
  description/FAQ/internal link, alt gambar kosong, judul/meta/
  focus keyword duplikat, artikel yatim, artikel basi >6 bulan,
  kemiripan judul/isi; skor 0-100 per artikel + ringkasan
  se-situs per bahasa/jenis masalah (internal link dihitung per
  bahasa), filter bahasa/jenis/kategori/author, sortir, penanda
  terakhir diperbarui, saran tautan relevan 1-klik sisip
  (paragraf Baca juga, revisi tersimpan dulu), tautan edit,
  ekspor CSV/JSON mengikuti filter.
- **Monitor broken link + log 404** — menu admin **Monitor Link
  & 404** (`/admin/link-monitor`, admin/editor): log 404 publik
  teragregasi per host+path (hit, referrer tanpa query, tanpa IP
  mentah; probe bot tidak dicatat) dengan saran target dari
  kemiripan slug dan redirect 301 satu klik (khusus admin), plus
  pemindaian broken link artikel terbit otomatis mingguan/manual
  (internal dicocokkan ke path dikenal aplikasi, eksternal
  HEAD/GET berpenjaga SSRF; hanya 404/410 yang disebut rusak,
  timeout/403/429/5xx dicatat tidak dapat dipastikan), perbaikan
  link satu klik dengan revisi tersimpan, abaikan/tandai selesai
  (migration 0022).
- **Wawasan pencarian pembaca** — menu admin **Wawasan
  Pencarian** (`/admin/search-insights`, admin/editor): kata
  kunci pencarian publik `/cari/` + `/en/cari/` dicatat
  teragregasi per kata kunci ternormalisasi+bahasa+host beserta
  jumlah hasil (dicari berapa kali, kosong berapa kali, hasil
  terakhir/rata-rata, pertama/terakhir), tanpa IP mentah/user
  agent; bot, pengguna login, kata kunci mirip email/token/nomor
  panjang, dan query terlalu panjang tidak dicatat, refresh
  semenit ter-deduplikasi dan pencatatan ter-rate-limit. Laporan
  kata kunci teratas + hasil-kosong (celah konten) dengan filter
  bahasa/periode, tombol buat draft dari kata kunci (judul dari
  kata kunci, author pengguna login, slug unik anti duplikat,
  langsung ke editor), bisa dimatikan, retensi default 90 hari
  (7–730) di-purge otomatis berkala + hapus per baris/semua data
  (migration 0026).
- **Manajer tautan afiliasi + disclosure otomatis** — menu admin
  **Tautan Afiliasi** (`/admin/affiliate`): shortlink
  `/go/{slug}/` redirect 302 ke URL tujuan https tervalidasi
  (http/javascript/data/kredensial/host lokal ditolak), klik
  teragregasi per hari tanpa IP mentah (bot/login tidak
  dihitung, refresh semenit ter-deduplikasi),
  `rel="sponsored nofollow noopener"` otomatis + blok disclosure
  dwibahasa pada artikel yang memuat tautan aktif, picker sisip
  di editor artikel, ekspor CSV, dan URL tujuan ikut dipindai
  monitor broken link (status cek terakhir di daftar). RBAC:
  admin mengelola, editor melihat/menyisipkan, author ditolak.
  **DEFAULT MATI TOTAL demi pemulihan AdSense**: selama mati
  shortlink 404, disclosure tidak tampil, dan tautan afiliasi
  tidak ditampilkan publik; menyalakan hanya manual oleh admin
  dengan checkbox pernyataan pemulihan AdSense + teks konfirmasi
  persis (migration 0027).
- **IndexNow** — menu admin **IndexNow** (`/admin/indexnow`, khusus
  admin): kunci dibuat sendiri dari admin dan disajikan persis di
  `/{kunci}.txt`, ping otomatis berantre+retry (maks 5 percobaan,
  backoff) ke endpoint resmi `api.indexnow.org` saat artikel/
  halaman terbit, berubah, diturunkan dari terbit, atau dihapus
  (URL kanonis dwibahasa, deduplikasi antrean; draft/pending/
  approved tidak diping, terjadwal diping pada jam terbit), log
  hasil per URL di admin tanpa kunci, dan mati total di
  staging/noindex (tidak mengantre, tidak mengirim, file kunci
  404). **Google tidak mendukung IndexNow** — ping ini untuk Bing,
  Yandex, Seznam, Naver, Yep, dan peserta lain; untuk Google tetap
  sitemap + Search Console (migration 0025).
- **Gambar OG/featured otomatis** — artikel tanpa OG image manual
  dan tanpa featured image mendapat fallback `og:image` +
  `twitter:image` PNG 1280×720 navy-teal (badge kategori, judul
  besar wrap otomatis, nama situs, tanpa wajah) di
  `/og/{slug}.png` (Inggris `/en/og/{slug}.png`), hanya untuk
  artikel terbit (draft 404), deterministik dengan ETag/304 dan
  URL berversi hash sehingga judul/kategori berubah otomatis
  menginvalidasi cache. Font Go Bold/Regular ter-embed dari
  `golang.org/x/image` (BSD-3-Clause). Editor artikel menampilkan
  pratinjau langsung (termasuk draft, wajib login) dan picker OG
  manual dari media library; featured/OG manual selalu menang —
  generator ini fallback, bukan pengganti gambar utama/Canva.
- **Sitemap, robots, ads, RSS** — `/sitemap.xml` dari artikel published,
  `/sitemap-news.xml` format Google News (artikel 2 hari terakhir,
  dwibahasa), `/robots.txt` mengumumkan ketiganya di mode normal,
  `/ads.txt` (isi dari env `ADS_TXT`/setting, kosong = 404), RSS utama `/feed/` + `/en/feed/`, dan RSS per arsip
  `/kategori/{slug}/feed/`, `/tag/{slug}/feed/`,
  `/author/{slug}/feed/` (versi Inggris di `/en/category/...`).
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
- **Workflow editorial + kalender konten** — author mengirim artikel ke
  menunggu review, editor/admin menyetujui/meminta revisi lalu
  menjadwalkan/menerbitkan; komentar internal + penugasan reviewer per
  artikel, kalender editorial bulanan per kategori/author
  (`/admin/calendar`), dan checklist pra-terbit SEO wajib (tanpa cek
  gagal) untuk disetujui/terjadwal/terbit. Semua transisi masuk audit log.
- **API publikasi ber-token** — `POST /api/posts` untuk membuat artikel
  draft/pending/approved/scheduled/published dari pipeline otomatis
  (author hanya draft/pending); token salah ditolak.
- **MCP untuk agent AI** — server Model Context Protocol resmi
  (Streamable HTTP `POST /mcp` + stdio `jugoblog mcp`) dengan 29 tools:
  artikel (buat/edit/publish/jadwal/hapus), kategori/tag/seri, media,
  komentar, analytics, redirect, newsletter, plus resources + prompts.
  Token ber-scope terikat user pemilik (RBAC author/editor/admin),
  HTML disanitasi, semua aksi diaudit. Panduan: [docs/mcp.md](docs/mcp.md).
- **Importer WordPress** — `cmd/import-wordpress` membaca database
  WordPress secara read-only: artikel, halaman, kategori, tag, author,
  featured image + alt, dan field SEO Yoast.
- **Cek paritas** — `cmd/parity-check` membandingkan jumlah dan sampel
  URL lama terhadap instalasi JuGoBlog, termasuk redirect 301 untuk URL
  yang berubah.
- **Backup & restore** — script di `scripts/` untuk dump database +
  uploads dan restore ke environment bersih, plus backup otomatis
  harian terenkripsi AES-256-GCM ke object storage kompatibel S3
  (retensi + restore 1 klik di admin > Sistem).
- **Monitoring & alert** — halaman admin Monitoring (status database,
  error rate, latensi), alert webhook, dan `/healthz` untuk monitor
  eksternal.
- **Multi-bahasa (bilingual)** — artikel bahasa Indonesia di path
  biasa dan versi Inggris berpasangan di prefix `/en/` (mis.
  `/halo-dari-jugoblog/` ⇄ `/en/hello-from-jugoblog/`), pengalih
  ID|EN di header, label antarmuka + tanggal dwibahasa, arsip dan
  pencarian per bahasa, `hreflang` id/en/x-default + `xhtml:link`
  di sitemap hanya untuk pasangan yang benar-benar ada, slug boleh
  sama antar bahasa. Admin memilih bahasa + pasangan terjemahan per
  artikel dan memfilter daftar per bahasa. Fresh install men-seed
  artikel pertama dwibahasa berpasangan. Prefix `/en/` dipilih
  karena subdomain `en.` butuh DNS + sertifikat tersendiri; prefix
  bisa dipetakan ke subdomain nanti.
- **Auto-translate ID ⇄ EN** — tombol "Terjemahkan otomatis" di daftar
  artikel/editor membuat **draft** pasangan bahasa lain (tidak pernah
  auto-publish, wajib review): judul, excerpt, meta SEO, focus keyword,
  dan isi HTML (tag/link/gambar utuh) diterjemahkan; kategori, author,
  featured image, dan tag disalin. Provider default **MyMemory**,
  gratis tanpa API key dengan kuota harian terbatas (email opsional
  menaikkan kuota). Alternatif di Pengaturan Terjemahan (halaman
  Sistem): LibreTranslate self-host, DeepL, atau Google Cloud
  Translation resmi dengan API key. Env override:
  `TRANSLATE_PROVIDER`, `LIBRETRANSLATE_URL`, `DEEPL_API_KEY`,
  `GOOGLE_TRANSLATE_API_KEY`, `MYMEMORY_EMAIL`.
- **Komentar, analytics, newsletter** — komentar + balasan dengan
  moderasi dan anti-spam, analytics agregat tanpa cookie/IP mentah +
  A/B test judul/thumbnail, newsletter double opt-in dengan campaign
  terjadwal dan share terjadwal via webhook.
- **Membership, produk, donasi** — paywall paragraf bebas, paket +
  kupon, checkout dengan webhook pembayaran HMAC; katalog produk
  `/produk` dan halaman donasi `/donasi` (tautan/QRIS dari admin).
- **Tema, multi-site, Editor CSS & HTML** — tema berita/minimal/
  gelap/majalah + aksen, multi-site per host, dan editor CSS/HTML
  kustom tersanitasi seperti WordPress Customizer.
- **Pengguna & Role (RBAC)** — admin/editor/author ditegakkan
  server-side; author hanya artikel/media sendiri dan hanya draft/menunggu review.
- **Kotak author + profil E-E-A-T** — tiap artikel menampilkan kotak
  author (avatar dari media library atau inisial, bio ID/EN, keahlian,
  tautan website/sosial, artikel lain author yang sama) dan halaman
  `/author/{slug}/` + `/en/author/{slug}/` kaya dengan schema
  `ProfilePage`/`Person`; `sameAs` hanya berisi tautan https yang
  benar-benar diisi admin/author. Profil diedit admin di Pengguna &
  Role atau sendiri di Profil & Keamanan (author hanya profil
  sendiri, tidak bisa mengubah role/email/status). Email author
  tidak pernah ditampilkan publik.
- **Import/export portabel + PWA** — export JSON tanpa secret
  (semua artikel), import upsert slug+bahasa, manifest + service
  worker + halaman offline.
- **Docker** — `Dockerfile` resmi (multi-arch amd64/arm64, non-root,
  healthcheck `/healthz`) untuk build image lokal, dan contoh compose
  + Nginx di `deploy/`. Workflow publish image resmi ke GitHub
  Packages (`ghcr.io/junandia/jugoblog`) sudah disiapkan; image-nya
  akan terbit setelah publish pertama.

## Install

### Binary langsung (tanpa PHP/Node)

Unduh binary sesuai sistem operasi dari
[GitHub Releases](https://github.com/junandia/jugoblog/releases)
(`jugoblog-linux-amd64` atau `jugoblog-windows-amd64.exe`), verifikasi
dengan `checksums.txt`, lalu jalankan. Siapkan database MariaDB/MySQL
kosong dan user-nya, buka http://localhost:8080, dan ikuti wizard
installer di `/install/`. Panduan lengkap: [docs/instalasi.md](docs/instalasi.md).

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

### Via Docker

Workflow publish image resmi ke GitHub Packages
(`ghcr.io/junandia/jugoblog`, multi-arch linux/amd64 + linux/arm64)
sudah disiapkan, tetapi image-nya belum terbit — untuk sekarang build
image-nya lokal dari `Dockerfile` resmi. Database MariaDB/MySQL tetap
terpisah; volume `/data` menyimpan config, uploads, dan backup.

```bash
docker build -t jugoblog .
docker run -d --name jugoblog -p 127.0.0.1:8080:8080 \
  -v jugoblog-data:/data jugoblog
```

Lalu buka http://localhost:8080 dan ikuti wizard installer di
`/install/` (host database adalah nama/host server database Anda,
bukan `127.0.0.1` di dalam container). Contoh compose lengkap ada di
[docs/instalasi.md](docs/instalasi.md#docker--compose).

### Dari source

Butuh Go 1.26 atau lebih baru.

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
`DB_*` menunjuk database test.

Migration jalan otomatis saat aplikasi start (folder `migrations/`,
tercatat di tabel `schema_migrations`). Bootstrap manual:
`./jugoblog -seed` dengan env `ADMIN_PASSWORD` + `API_TOKEN`.
Importer WordPress: `cmd/import-wordpress` (read-only ke WordPress).
Cek paritas: `cmd/parity-check`.

Dependency standar dan terawat, versi dipin kompatibel Go 1.26:
`github.com/go-sql-driver/mysql` (driver MySQL), `golang.org/x/crypto`
(bcrypt), `github.com/deepteams/webp` (encoder/decoder WebP lossy
VP8 murni Go) dan `github.com/HugoSmits86/nativewebp` (lossless VP8L),
tanpa cgo/binary eksternal, `golang.org/x/image`, dan `golang.org/x/net` (sanitasi HTML)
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
deploy/                         contoh compose + Nginx (Dockerfile di root)
scripts/                        backup & restore
docs/                           dokumentasi pengguna
```

Alur satu request: routes menerima URL → controller ambil data dari
models → controller kirim data ke views → template tampil di browser.

Menambah halaman baru: buat model (kalau perlu data), buat template di
`internal/views/templates/`, daftarkan namanya di `views.New()`, buat
method controller, lalu daftarkan URL-nya di `internal/routes/`.

## Versi

Versi saat ini **1.1.0** (file `VERSION`; build release menanam versi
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
[Migrasi WordPress](docs/migrasi-wordpress.md),
[Monitoring & Alert](docs/monitoring.md), dan
[Arsitektur](docs/arsitektur.md). Versi Inggris ada di
[docs/en/README.md](docs/en/README.md).

Dokumentasi juga bisa dibaca **offline di browser** tanpa server:
buka file `docs/html/index.html` langsung dari folder repo (tautan
relatif, tanpa CDN/font eksternal). HTML itu hasil generate dari
Markdown ID+EN; perbarui dengan `python3 scripts/build-docs-html.py`
setelah mengubah docs.

## Kontribusi

Branch `main` hanya untuk rilis stabil, `dev` untuk pengembangan dan
deploy staging; semua fitur/fix commit + push ke `dev` saja, `main` hanya
disentuh saat rilis (merge `dev` ke `main`, naikkan `VERSION`, lalu tag)
atau hotfix darurat. Detail alur branch dan hotfix ada di
[CONTRIBUTING.md](CONTRIBUTING.md).

## Lisensi

JuGoBlog dilisensikan di bawah **MIT License** — lihat [LICENSE](LICENSE)
(Copyright (c) 2026 Junandia).

Komponen pihak ketiga tetap memakai lisensi masing-masing dan tidak ikut
menjadi MIT: dependensi Go (`github.com/go-sql-driver/mysql` MPL-2.0,
`github.com/deepteams/webp`, `github.com/HugoSmits86/nativewebp`, dan `github.com/skip2/go-qrcode` MIT,
`golang.org/x/crypto`, `golang.org/x/image`, `golang.org/x/net`, dan
`filippo.io/edwards25519` BSD-3-Clause) serta aset admin yang di-vendor
(AdminLTE, Bootstrap, Popper.js, dan jQuery MIT; Font Awesome Free dengan
ikon CC BY 4.0, font SIL OFL 1.1, dan kode MIT). Atribusi, versi, copyright,
dan kewajiban tiap komponen tercatat di
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md); file lisensi aset vendored
juga ada di `web/static/adminlte/`.
