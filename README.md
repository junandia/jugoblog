# JuGoBlog

CMS blog Golang untuk junandia.my.id — proyek belajar pengganti WordPress jangka panjang.

## Menjalankan

Butuh Go 1.23 atau lebih baru.

```bash
go run ./cmd/jugoblog
```

Lalu buka http://localhost:8080 — halaman depan berisi daftar artikel dummy.
Artikel dummy bisa dibuka di http://localhost:8080/halo-dari-jugoblog/ —
slug tak dikenal membalas halaman 404.
Cek server hidup: http://localhost:8080/healthz

Test: `go test ./...`

Port bisa diganti lewat environment variable `APP_PORT`.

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
