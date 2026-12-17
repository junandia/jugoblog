# JuGoBlog

CMS blog Golang untuk junandia.my.id — proyek belajar pengganti WordPress jangka panjang.

## Menjalankan

Butuh Go 1.23 atau lebih baru.

```bash
go run ./cmd/jugoblog
```

Lalu buka http://localhost:8080. Tanpa konfigurasi database aplikasi
jalan mode dummy read-only; dengan `DB_*` terisi (lihat `.env.example`)
halaman publik tampil dari database, admin di `/admin/`, dan API
publikasi di `POST /api/posts` (Bearer token).
Cek server hidup: http://localhost:8080/healthz

Test: `go test ./...` (test integrasi database: `JUGOBLOG_TEST_DB=1 go test ./...`
dengan env `DB_*` menunjuk database staging).

Migration jalan otomatis saat aplikasi start (folder `migrations/`,
tercatat di tabel `schema_migrations`). Bootstrap sekali di staging:
`./jugoblog -seed` dengan env `ADMIN_PASSWORD` + `API_TOKEN` dari
`.env` server. Importer WordPress: `cmd/import-wordpress` (read-only
ke WordPress), cek paritas: `cmd/parity-check`.

Dependency: `github.com/go-sql-driver/mysql` (driver MySQL) dan
`golang.org/x/crypto` (bcrypt) — standar dan terawat, versi dipin
kompatibel Go 1.23.

## Struktur MVC

```
cmd/jugoblog/main.go            entry point: rakit semua, jalankan server
internal/config/                konfigurasi dari environment variable
internal/models/                Model: struktur data + akses data
internal/views/                 View: template HTML (di-embed ke binary)
internal/views/templates/       layout.html, home.html, ...
internal/controllers/           Controller: logika HTTP per halaman
internal/routes/                daftar URL -> controller
web/static/                     CSS/JS/gambar (di-embed ke binary)
```

Alur satu request: routes menerima URL -> controller ambil data dari
models -> controller kirim data ke views -> template tampil di browser.

Menambah halaman baru: buat model (kalau perlu data), buat template di
`internal/views/templates/`, daftarkan namanya di `views.New()`, buat
method controller, lalu daftarkan URL-nya di `internal/routes/`.

## Database staging

Database staging (MariaDB) jalan di server PROD, tapi hanya bind ke
127.0.0.1:3307 di server — tidak dibuka ke internet. Akses dari mana pun
lewat SSH tunnel:

```bash
ssh -L 3307:127.0.0.1:3307 ubuntu@<IP-server-PROD>
```

Biarkan jendela tunnel terbuka, lalu aplikasi lokal konek ke
`127.0.0.1:3307`, database dan user `jugoblog_staging`.
Password ada di `/opt/jugoblog-staging/.env` di server (ambil lewat SSH,
simpan di `.env` lokal — file itu sudah diblokir `.gitignore`).
Contoh konfigurasi: lihat `.env.example`.

## Cara kerja

- Junandia mengerjakan coding dan database (skema, migration, staging,
  seed, backup), mengikuti board Kanban JuGoBlog, lapor tiap kartu selesai.
- Nenden me-review kartu di kolom Review dan bantu edit/tambah fitur.
