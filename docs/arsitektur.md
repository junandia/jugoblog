# Arsitektur JuGoBlog

Satu binary Go (standard library `net/http` + `html/template`), MariaDB,
server-side rendering, di belakang Nginx. Dependency eksternal: driver
MySQL, bcrypt, encoder WebP murni Go, dan `x/image/draw` untuk resize
(JuGoBlog MIT, lihat `LICENSE`; lisensi pihak ketiga di
`THIRD-PARTY-NOTICES.md`).

## MVC

```
cmd/jugoblog/          entry point: config, database, installer gate, server
cmd/import-wordpress/  importer read-only dari WordPress
cmd/parity-check/      cek paritas URL/konten
internal/config/       config env + file installer, prioritas env menang
internal/models/       Model: struct + repository database
internal/imaging/      turunan gambar upload: WebP lossy/lossless cerdas +
                       varian responsif 320/640/960/1280 + thumbnail, tanpa cgo
internal/views/        View: template HTML ter-embed (frontend, admin, login, installer)
internal/controllers/  Controller: publik, admin, API, auth, installer, sistem
internal/version/      versi aplikasi (ldflags saat release, default file VERSION)
internal/updatecheck/  cek release GitHub + perbandingan semver
internal/upgrade/      upgrade satu klik: unduh+verifikasi asset, ganti binary atomik, penanda rollback
internal/routes/       daftar URL + middleware (security header, gate installer)
internal/database/     koneksi MySQL + migration runner
migrations/            migration SQL berversi, ter-embed
web/static/            CSS/JS/AdminLTE ter-embed, tanpa CDN
deploy/                contoh compose + Nginx (Dockerfile di root)
scripts/               backup, restore, entrypoint Docker (binary persisten + supervisor rollback)
docs/                  dokumentasi ini
```

Alur request: routes → controller → models (database) → views (template).
Frontend berita dibangun sendiri; admin memakai AdminLTE 3.2.0 yang
di-vendor ke `web/static/adminlte/` dan ter-embed ke binary.

## URL

Bentuk URL mengikuti WordPress persis: `/`, `/{slug}/`, `/kategori/{slug}/`,
`/tag/{slug}/`, `/author/{slug}/`, `/sitemap.xml`, `/sitemap-images.xml`,
`/sitemap-news.xml`, `/kategori/{slug}/feed/`, `/tag/{slug}/feed/`,
`/author/{slug}/feed/`, `/robots.txt`,
`/ads.txt`, `/feed/`, plus `/cari/`, `/admin/` (termasuk `/admin/profile`, `/admin/audit`,
`/admin/login/2fa`, `/admin/media`, `/admin/redirects`,
`/admin/monitoring`, `/admin/system`, `/admin/users`, `/admin/comments`,
`/admin/newsletter`, `/admin/membership`, `/admin/api`,
`/admin/portable`, `/admin/products`, `/admin/customize`,
`/admin/sites`), `/api/posts`, REST API v1 `/api/v1/...`, MCP `/mcp`,
membership `/membership`, katalog `/produk`, donasi `/donasi`,
versi Inggris berprefix `/en/`, PWA `/manifest.webmanifest` +
`/sw.js` + `/offline`, `/install/` (hanya sebelum terinstall),
`/healthz`.

## Structured data & sitemap gambar

JSON-LD schema.org dibangkitkan otomatis di `<head>` dari struct Go
(`internal/controllers/structured_data.go`, marshal `encoding/json`
dengan HTML escaping aktif sehingga judul berisi `</script>` aman):
beranda `WebSite` + `SearchAction` (`/cari/?q={search_term_string}`),
artikel `BlogPosting` + `BreadcrumbList`, halaman `WebPage` +
breadcrumb, arsip kategori/tag/author `CollectionPage` + breadcrumb.
Publisher `Organization` memakai judul situs (settings `site_title`/
config). `FAQPage` hanya terbit bila konten benar-benar berpola
tanya-jawab jelas: minimal 2 heading h2/h3 berakhiran "?" diikuti
paragraf jawaban, atau section "FAQ"/"Tanya Jawab" berisi pasangan
heading tanya + paragraf — deteksi konservatif, tidak mengarang.

`/sitemap-images.xml` memuat artikel/halaman tampil publik yang punya
gambar: featured image (title/caption dari alt text) plus `<img>` di
konten, URL absolut, dedupe, maks 100 gambar per artikel. Mode normal
robots.txt mengumumkan ketiga sitemap; mode noindex (environment uji)
tetap `Disallow: /` tanpa menyebut sitemap. `/sitemap-news.xml` format
Google News berisi artikel terbit 2 hari terakhir kedua bahasa
(`news:language` per artikel, maks 1000 entri). RSS per arsip tersedia
di `/kategori/{slug}/feed/`, `/tag/{slug}/feed/`, dan
`/author/{slug}/feed/` (Inggris: `/en/category/{slug}/feed/` dst.),
20 artikel terbaru bahasa arsip itu; halaman arsip menautkannya lewat
`<link rel="alternate" type="application/rss+xml">`.

## Pencarian, artikel terkait, daftar isi

Pencarian `/cari/?q=&page=` (10 hasil/halaman, total + prev/next,
`q` dipertahankan) memakai indeks FULLTEXT `ft_posts_search`
(migration 0006) pada `posts(title, excerpt, content)`:
`MATCH ... AGAINST (? IN NATURAL LANGUAGE MODE)`, urut relevansi
lalu terbaru. Token < 3 huruf tidak masuk indeks MariaDB
(`innodb_ft_min_token_size` default 3) dan stopword bawaan juga
tidak, jadi token pendek dicari `LIKE` substring (syarat tambahan
bila dicampur token panjang) dan frasa utuh selalu ikut sebagai
jalur `LIKE` cadangan — kata stopword/substring tetap ketemu.
Mode natural language membuat operator boolean di query tidak
berarti khusus. Tiap hasil menampilkan snippet di sekitar kata
cocok dengan `<mark>`; teks di-escape per segmen sebelum mark
disisipkan, jadi konten/query tidak bisa menyisipkan markup.
Migration 0006 memakai `ADD FULLTEXT INDEX IF NOT EXISTS`: aman di
database fresh maupun existing, termasuk bila indeks bernama sama
sudah dibuat manual (statement dilewati, runner tetap mencatat
0006 di `schema_migrations`); indeks manual bernama lain tetap
berdampingan dan query memakai `ft_posts_search`.

Artikel terkait di bawah artikel: maks 4, satu query berskor —
kategori sama 3, tag sama 2 per tag, kemiripan full-text judul
artikel ini dijepit maks 3 — hanya post tampil publik, bukan diri
sendiri/draft/page, urut skor lalu terbaru. Bila yang berkait
(skor > 0) kurang dari 4, sisanya diisi artikel terbaru lain agar
layout tetap hidup; yang benar-benar berkait selalu di depan.
Sidebar tetap berlabel jujur "Terbaru" (belum ada view count).

Daftar Isi otomatis: heading `h2`/`h3` konten diberi anchor `id`
unik dari slug teksnya (duplikat `-2`, `-3`; `id` existing
dihormati), kotak "Daftar Isi" tampil bila heading >= 3 dengan
indentasi `h3`. Murni server + CSS (`scroll-behavior: smooth`,
`scroll-margin-top` pada heading), tanpa JavaScript. Artikel tanpa
heading tidak menampilkan TOC.

## Redirect manager & cache halaman

Middleware publik (`internal/controllers/page_cache.go`) membungkus mux:
pertama aturan `redirects` dicek sebelum routing (peta di-cache di memori,
TTL 1 menit + invalidasi saat CRUD di `/admin/redirects`; hit dicatat ke
`hit_count`/`last_hit_at` migration 0007), lalu cache HTML homepage,
artikel `/{slug}/`, dan arsip kategori/tag/author untuk pengunjung anonim
tanpa query string. Entri cache in-memory TTL 5 menit (maks 256 halaman,
2 MB/halaman) membawa ETag kuat SHA-256 isi dan
`Cache-Control: public, max-age=60, s-maxage=300,
stale-while-revalidate=60` supaya CDN (mis. Cloudflare) bisa ikut
menyimpan; `If-None-Match` cocok dibalas 304, header `X-Cache: HIT/MISS`
dan `Age` membantu verifikasi. Invalidasi total terjadi saat artikel
dibuat/diubah/dihapus/restore revisi (termasuk via API), kategori/tag
berubah, media berubah, settings/refresh instalasi, dan redirect berubah —
halaman basi tidak menunggu TTL. Yang tidak pernah di-cache: admin,
installer, API, login, pencarian, feed/sitemap/robots/ads, request dengan
cookie sesi atau `Authorization`, request ber-query, dan respons non-200
(404/500 publik diberi `Cache-Control: no-store`). Cookie CSRF anonim
dibuang dari respons publik ter-cache (token CSRF tidak tampil di template
publik; form login/admin membuatnya lagi). Redirect 301 membawa
`Cache-Control` CDN 1 hari, 302 `no-store`. Keterbatasan jujur: cache
per-proses (restart = kosong, multi-instance tidak berbagi), artikel
terjadwal yang jamnya tiba tampil paling lambat setelah TTL/invalidasi
berikutnya, dan perubahan langsung di database di luar aplikasi baru
terlihat setelah TTL.

## Database & migration

Tabel inti: `users` (termasuk kolom 2FA `totp_secret`, `totp_enabled_at`,
secret pending + kedaluwarsa, `totp_last_counter` anti-replay),
`categories`, `tags`, `media` (termasuk `webp_path`/`thumb_path` turunan
upload) + `media_variants` (varian responsif 320/640/960/1280,
migration 0019), `posts`, `post_tags`, `post_revisions` (snapshot sebelum tiap
update admin, maks 20 per artikel), `redirects`, `settings`, `sessions`,
`api_tokens`, `totp_recovery_codes` (hash SHA-256 kode pemulihan sekali
pakai), `login_challenges` (hash token penantian kode 2FA, 5 menit, maks
5 percobaan), `audit_logs` (kejadian admin + snapshot username),
`monitor_hourly` (agregat monitoring per jam, migration 0008),
`posts.language` + `posts.translation_group_id` (multi-bahasa,
migration 0009; slug unik per bahasa, pasangan terjemahan berbagi
group yang sama, artikel lama default `id`), lalu migration
0010–0018: role pengguna, komentar, analytics/A-B, newsletter/share,
tema/multi-site, membership, API/webhook, produk/donasi, dan pemilik
token MCP. Daftar lengkap dan selalu mutakhir ada di folder
`migrations/`; `schema_migrations` mencatat yang sudah jalan.
Migration file berversi di `migrations/` jalan otomatis saat start, urut,
sekali saja per versi. Perubahan skema berikutnya wajib file migration
baru, bukan mengedit file lama. Waktu artikel memakai zona Asia/Jakarta;
artikel `scheduled` tampil sendiri saat `published_at` tercapai lewat
filter query, tanpa cron.

## Config: env vs file installer

Prioritas: default < file config installer (`data/config.env`, 600) <
**environment variable**. Instalasi yang dikelola env tidak berubah
perilaku oleh file config. Status terinstall ditentukan keberadaan user
admin di database, bukan sekadar file: instalasi env lama otomatis
terinstall dan wizard terkunci; database kosong tanpa admin masuk wizard.

## Keamanan

- Password admin/author: bcrypt. Session cookie HttpOnly + SameSite,
  tersimpan server-side di tabel `sessions`.
- CSRF double-submit cookie di semua form admin dan installer.
- Rate-limit login gagal dan percobaan installer (tes koneksi/install).
- 2FA TOTP RFC 6238 murni standard library Go (`internal/totp`):
  HMAC-SHA1, 30 detik, 6 digit, jendela ±1, perbandingan constant-time,
  secret 160-bit dari `crypto/rand`, anti-replay lewat
  `totp_last_counter`. QR otpauth dibuat server-side tanpa CDN memakai
  `github.com/skip2/go-qrcode` (lisensi MIT). Secret pending terpisah dan
  kedaluwarsa 10 menit; 2FA aktif hanya setelah kode pertama benar.
  Login user ber-2FA: password benar membuat `login_challenges` (cookie
  HttpOnly terpisah, hash di database, 5 menit, maks 5 kode salah +
  rate-limit login yang sama) dan sesi penuh baru dibuat setelah kode
  TOTP/pemulihan lolos. Kode pemulihan 10 per aktivasi, ditampilkan
  sekali, tersimpan sebagai hash SHA-256, sekali pakai. Mematikan 2FA
  dan regenerasi kode pemulihan wajib password + kode.
- Audit log (`audit_logs`, halaman `/admin/audit` khusus admin, filter
  aksi + pencarian + paginasi 50): login/logout/2FA, artikel, media,
  kategori/tag, keamanan akun, cek update, refresh instalasi, restore
  revisi, pembuatan artikel via API. Helper audit tidak menggagalkan
  aksi utama bila insert gagal (hanya log server). IP diambil dari
  `CF-Connecting-IP` bila valid (konsisten login limiter, untuk
  deployment di belakang Cloudflare), fallback alamat koneksi — header itu bisa
  dipalsu bila origin bisa diakses langsung tanpa proxy tepercaya, jadi
  di deployment seperti itu IP audit adalah petunjuk, bukan bukti.
  Reinstall bersih ikut menghapus tabel audit; kejadiannya dicatat di
  log server beserta nama backup.
- Token API tersimpan sebagai hash SHA-256; token mentah tampil sekali.
- Installer ter-embed di binary (tidak ada folder install fisik);
  terkunci total setelah terinstall — semua method/subpath ditolak
  403 dan dicatat di log, penanda ganda settings `installed_at` +
  file `data/installed.lock`. Reinstall hanya lewat admin Sistem
  (backup otomatis + konfirmasi + password) dan menolak database yang
  sudah berisi instalasi; nama database/user/host divalidasi whitelist
  sebelum dipakai; password tidak pernah di-log atau ditampilkan ulang.
- Security header: CSP, X-Content-Type-Options, X-Frame-Options,
  Referrer-Policy, HSTS di HTTPS. Mode noindex menambah
  `X-Robots-Tag: noindex` dan robots disallow.
- Port database tidak dibuka ke internet; akses operator lewat SSH tunnel
  atau network Docker internal. Upload gambar divalidasi tipe/ukuran.

## Backup & restore

`scripts/backup.sh` membuat satu arsip `.tar.gz` (dump database + uploads)
plus `.sha256`, izin 600. `scripts/restore.sh` memulihkan ke container
database bersih dengan pengaman `CONFIRM=ya`. Backup dianggap ada hanya setelah restore-nya teruji ke
environment bersih dan aplikasi jalan dari hasil restore.

Selain script manual, aplikasi punya **backup otomatis ke object
storage** (admin > Sistem): harian pada `BACKUP_SCHEDULE_HOUR` WIB
(default 02.00, `-1` = mati) atau tombol Backup Sekarang. Arsip
`database.sql + uploads/` dienkripsi **AES-256-GCM** dengan
`BACKUP_ENCRYPTION_KEY` (32 byte base64/hex) sebelum diunggah ke
storage kompatibel S3 (`BACKUP_S3_ENDPOINT/BUCKET/REGION/ACCESS_KEY/
SECRET_KEY/PREFIX`, SigV4 murni stdlib, path-style — AWS S3,
Cloudflare R2, MinIO, Backblaze B2). Retensi menyisakan
`BACKUP_RETENTION_COUNT` arsip terbaru (default 14); hanya objek
`jugoblog-backup-*` di prefix yang disentuh. **Restore 1 klik** di
halaman yang sama: ketik `RESTORE` + password admin, backup lokal
keadaan sekarang wajib berhasil dulu, manifest + dekripsi diverifikasi
sebelum data disentuh, SQL diterapkan, uploads dipulihkan (folder lama
dicadangkan, tidak dihapus), lalu jumlah tabel diverifikasi. Tanpa
konfigurasi S3/kunci, admin menampilkan status belum terkonfigurasi —
backup otomatis tidak berjalan pura-pura.
