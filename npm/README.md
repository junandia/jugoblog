# jugoblog

**JuGoBlog** — CMS bikinan Junandia dari Golang. Satu binary, database
MariaDB/MySQL, frontend seperti situs berita, admin AdminLTE, installer
wizard di `/install/`.

Paket npm ini adalah launcher kecil: saat pertama jalan ia mengunduh binary
resmi JuGoBlog dari [GitHub Release](https://github.com/junandia/jugoblog/releases)
sesuai versi paket, memverifikasi checksum sha256 dari `checksums.txt`,
menyimpannya di cache pengguna (`~/.cache/jugoblog/` di Linux,
`%LOCALAPPDATA%\jugoblog\cache\` di Windows), lalu menjalankannya.

## Pakai langsung (tanpa install)

```bash
npx jugoblog
```

Lalu buka http://localhost:8080 — tanpa konfigurasi database, aplikasi
masuk wizard installer di `/install/`. Siapkan database MariaDB/MySQL
kosong dan user-nya untuk diisi di wizard.

## Install global

```bash
npm install -g jugoblog
jugoblog -version
jugoblog
```

Semua argumen dan environment variable diteruskan ke binary JuGoBlog
(misalnya `APP_PORT=8081 jugoblog`).

## Platform

Binary resmi tersedia untuk **Linux x64** dan **Windows x64**. macOS dan
arsitektur lain belum ada asset release; build dari source di
[github.com/junandia/jugoblog](https://github.com/junandia/jugoblog).

Butuh Node.js 18 atau lebih baru, hanya untuk launcher ini.

## Lisensi

MIT — Copyright (c) 2026 Junandia. Atribusi komponen pihak ketiga ada di
`THIRD-PARTY-NOTICES.md` pada repo utama.
