# Arsitektur JuGoBlog

Satu binary Go (standard library `net/http` + `html/template`), MariaDB,
server-side rendering, di belakang Nginx. Dependency eksternal: driver
MySQL, bcrypt, encoder WebP murni Go, dan `x/image/draw` untuk resize
(lihat lisensi pihak ketiga di README).

## MVC

```
cmd/jugoblog/          entry point: config, database, installer gate, server
cmd/import-wordpress/  importer read-only dari WordPress
cmd/parity-check/      cek paritas URL/konten
internal/config/       config env + file installer, prioritas env menang
internal/models/       Model: struct + repository database
internal/imaging/      turunan gambar upload: WebP + thumbnail, tanpa cgo
internal/views/        View: template HTML ter-embed (frontend, admin, login, installer)
internal/controllers/  Controller: publik, admin, API, auth, installer, sistem
internal/version/      versi aplikasi (ldflags saat release, default file VERSION)
internal/updatecheck/  cek release GitHub + perbandingan semver
internal/routes/       daftar URL + middleware (security header, gate installer)
internal/database/     koneksi MySQL + migration runner
migrations/            migration SQL berversi, ter-embed
web/static/            CSS/JS/AdminLTE ter-embed, tanpa CDN
deploy/                Dockerfile, compose staging, Nginx staging
scripts/               backup & restore
docs/                  dokumentasi ini
```

Alur request: routes → controller → models (database) → views (template).
Frontend berita dibangun sendiri; admin memakai AdminLTE 3.2.0 yang
di-vendor ke `web/static/adminlte/` dan ter-embed ke binary.

## URL

Bentuk URL mengikuti WordPress persis: `/`, `/{slug}/`, `/kategori/{slug}/`,
`/tag/{slug}/`, `/author/{slug}/`, `/sitemap.xml`, `/robots.txt`,
`/ads.txt`, `/feed/`, plus `/cari/`, `/admin/`, `/api/posts`, `/install/`
(hanya sebelum terinstall), `/healthz`.

## Database & migration

Tabel inti: `users`, `categories`, `tags`, `media` (termasuk `webp_path`/
`thumb_path` turunan upload), `posts`, `post_tags`, `post_revisions`
(snapshot sebelum tiap update admin, maks 20 per artikel), `redirects`,
`settings`, `sessions`, `api_tokens`, `schema_migrations`.
Migration file berversi di `migrations/` jalan otomatis saat start, urut,
sekali saja per versi. Perubahan skema berikutnya wajib file migration
baru, bukan mengedit file lama. Waktu artikel memakai zona Asia/Jakarta;
artikel `scheduled` tampil sendiri saat `published_at` tercapai lewat
filter query, tanpa cron.

## Config: env vs file installer

Prioritas: default < file config installer (`data/config.env`, 600) <
**environment variable**. Staging/production dikelola env dan tidak berubah
perilaku oleh file config. Status terinstall ditentukan keberadaan user
admin di database, bukan sekadar file: instalasi env lama otomatis
terinstall dan wizard terkunci; database kosong tanpa admin masuk wizard.

## Keamanan

- Password admin/author: bcrypt. Session cookie HttpOnly + SameSite,
  tersimpan server-side di tabel `sessions`.
- CSRF double-submit cookie di semua form admin dan installer.
- Rate-limit login gagal dan percobaan installer (tes koneksi/install).
- Token API tersimpan sebagai hash SHA-256; token mentah tampil sekali.
- Installer ter-embed di binary (tidak ada folder install fisik);
  terkunci total setelah terinstall — semua method/subpath ditolak
  403 dan dicatat di log, penanda ganda settings `installed_at` +
  file `data/installed.lock`. Reinstall hanya lewat admin Sistem
  (backup otomatis + konfirmasi + password) dan menolak database yang
  sudah berisi instalasi; nama database/user/host divalidasi whitelist
  sebelum dipakai; password tidak pernah di-log atau ditampilkan ulang.
- Security header: CSP, X-Content-Type-Options, X-Frame-Options,
  Referrer-Policy, HSTS di HTTPS. Staging menambah `X-Robots-Tag: noindex`
  dan robots disallow.
- Port database tidak dibuka ke internet; akses operator lewat SSH tunnel
  atau network Docker internal. Upload gambar divalidasi tipe/ukuran.

## Backup & restore

`scripts/backup.sh` membuat satu arsip `.tar.gz` (dump database + uploads)
plus `.sha256`, izin 600. `scripts/restore.sh` memulihkan ke container
database bersih dengan pengaman `CONFIRM=ya` dan penolakan container
WordPress live. Backup dianggap ada hanya setelah restore-nya teruji ke
environment bersih dan aplikasi jalan dari hasil restore.
