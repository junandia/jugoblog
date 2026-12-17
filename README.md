# JuGoBlog

CMS blog Golang untuk junandia.my.id — proyek belajar pengganti WordPress jangka panjang.

## Menjalankan

Butuh Go 1.23 atau lebih baru.

```bash
go run .
```

Lalu buka http://localhost:8080 — halaman awal JuGoBlog.
Cek server hidup: http://localhost:8080/healthz

Port bisa diganti lewat environment variable `APP_PORT`.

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

- Nenden ngoding aplikasi Go-nya, mengikuti board Kanban JuGoBlog.
- Junandia mengurus database (skema, migration, staging, seed, backup)
  dan review kartu di kolom Review tiap pukul 00.00 WIB.
