# Instalasi JuGoBlog

Jalan resmi memasang JuGoBlog:

1. **Binary langsung** dari [GitHub Releases](https://github.com/junandia/jugoblog/releases)
   (Linux/Windows x64), tanpa PHP/Node.
2. **npm**: `npx jugoblog` atau `npm install -g jugoblog`
   (paket resmi [`jugoblog`](https://www.npmjs.com/package/jugoblog),
   butuh Node.js 18+ hanya untuk launcher yang mengunduh binary resmi
   dan memverifikasi sha256-nya).
3. **Composer**: `composer global require junandia/jugoblog` lalu
   `jugoblog` (paket resmi
   [`junandia/jugoblog`](https://packagist.org/packages/junandia/jugoblog),
   butuh PHP 8.0+ hanya untuk launcher yang sama).
4. **Docker**: build image lokal dari `Dockerfile` resmi (workflow
   publish ke `ghcr.io/junandia/jugoblog` sudah disiapkan, image-nya
   belum terbit; lihat bagian Docker di bawah).
5. **Dari source** dengan Go 1.23+: `go run ./cmd/jugoblog`.

Setelah binary jalan, ada dua cara konfigurasi:

1. **Wizard web `/install/`** (seperti wp-install WordPress) — untuk install
   baru dari nol, tanpa menyentuh file config manual.
2. **Manual via environment/CLI** — untuk server yang dikelola operator.

Keduanya menghasilkan instalasi yang sama: migration jalan, kategori generik **Umum** dan
settings ter-seed, akun admin ada, token API awal dibuat.

## Syarat

- Binary JuGoBlog (build dengan Go 1.23+) atau Docker.
- MariaDB 11 / MySQL 8 yang bisa dijangkau aplikasi, plus satu user
  database. Untuk wizard, user itu perlu hak `CREATE` bila database belum
  dibuat, dan hak penuh di database JuGoBlog (migration membuat tabel).
- Folder data dan uploads bisa ditulis user aplikasi. Di image hasil
  `Dockerfile` resmi user-nya non-root uid 10001, folder data `/data`.
- Port aplikasi (default 8080) di belakang Nginx/HTTPS untuk pemakaian
  publik. Jangan expose port database ke internet.

## Install dari nol via wizard

1. Jalankan binary tanpa konfigurasi database apa pun:

   ```bash
   ./jugoblog            # atau: go run ./cmd/jugoblog
   ```

   Di Docker:

   ```bash
   docker build -t jugoblog .
   docker run -d --name jugoblog -p 127.0.0.1:8080:8080 \
     -v jugoblog-data:/data jugoblog
   ```

2. Buka `http://localhost:8080/`. Karena belum terinstall, semua halaman
   otomatis diarahkan ke wizard `/install/`:

   ![Wizard installer JuGoBlog](assets/installer.png)

3. **Langkah 1 — Selamat Datang.** Wizard mengecek kebutuhan: versi Go
   binary, driver MySQL, folder config dan uploads bisa ditulis, data zona
   waktu. Semua harus "Lolos" sebelum lanjut.
4. **Langkah 2 — Database.** Isi host, port, nama database, user, dan
   password. Centang "Buat database bila belum ada" bila user punya hak
   `CREATE`. Klik **Tes Koneksi** dulu; pesan error dibuat ramah (user/
   password salah, host tidak terjangkau, database belum ada). Skema
   JuGoBlog memakai nama tabel tetap, jadi tidak ada kolom prefix tabel.
   Database yang sudah berisi instalasi JuGoBlog lain ditolak — installer
   tidak akan menimpa data.
5. **Langkah 3 — Informasi Situs.** Judul, deskripsi, URL situs (untuk
   canonical/sitemap/RSS), zona waktu (default Asia/Jakarta), bahasa.
6. **Langkah 4 — Akun Admin.** Username, nama tampil, email, password
   minimal 10 karakter dengan indikator kekuatan dan tombol **Generate
   Password Kuat**. Hindari username `admin` bila bisa.
7. **Langkah 5 — Ringkasan, lalu Install.** Installer menulis file config
   `data/config.env` (izin 600, folder 700), menjalankan migration, seed
   kategori/settings, membuat admin (bcrypt), token API awal, dan artikel
   pertama dwibahasa berpasangan "Halo dari JuGoBlog" +
   "Hello from JuGoBlog" (versi Inggris di `/en/hello-from-jugoblog/`).
8. Halaman sukses menampilkan **token API sekali saja** — simpan di password
   manager saat itu juga. Klik **Masuk ke Admin** untuk login di
   `/admin/login`.

Setelah terinstall, `/install/` terkunci permanen: membuka halamannya
mengarahkan ke beranda dan POST install ulang ditolak 403. Restart aplikasi
tetap terinstall karena config terbaca dari `data/config.env` dan status
"ada admin" dicek di database.

### Di mana config disimpan

| Hal | Nilai |
|---|---|
| File config | `$JUGOBLOG_CONFIG`, atau `$DATA_DIR/config.env`, default `data/config.env` |
| Izin file/folder | 600 / 700 |
| Isi | DB host/port/nama/user/password, judul/URL situs, `INSTALLED=1` |
| Prioritas | **Environment variable menang atas file config.** Mengubah env selalu mengalahkan isi file. |

File config tidak boleh di-commit (folder `data/` diblokir `.gitignore`)
dan tidak boleh dibagikan: isinya password database.

## Install manual via env/CLI

Untuk server yang dikelola operator:

```bash
export APP_PORT=8080
export SITE_URL=https://blog.example.com
export DB_HOST=127.0.0.1 DB_PORT=3306 DB_NAME=jugoblog
export DB_USER=jugoblog DB_PASSWORD='...'
./jugoblog -migrate   # migration saja, lalu keluar
ADMIN_USERNAME=admin ADMIN_PASSWORD='...' API_TOKEN='...' ./jugoblog -seed
./jugoblog            # jalan sebagai server
```

- `-migrate` menjalankan migration berversi lalu keluar.
- `-seed` membuat admin dari `ADMIN_USERNAME`/`ADMIN_PASSWORD`, token API
  dari `API_TOKEN`, kategori generik **Umum**, dan artikel pertama. Fresh
  install tidak membawa kategori/halaman situs tertentu; kategori dan
  halaman lain dibuat admin atau datang dari importer.
- Begitu ada user admin di database, aplikasi dianggap terinstall dan
  wizard terkunci — instalasi env tidak akan tiba-tiba masuk mode installer.
- Contoh lengkap variabel ada di `.env.example`. Env menang atas file
  config installer, jadi instalasi yang dikelola env tidak terpengaruh
  file config apa pun.
- Untuk environment uji yang tidak boleh terindeks mesin pencari, set
  `APP_ENV=staging` dan/atau `NOINDEX=1`: robots.txt, header
  `X-Robots-Tag`, dan meta robots memaksa noindex.

## Docker / Compose

Workflow publish image resmi ke GitHub Packages (GHCR) sudah
disiapkan (`.github/workflows/docker.yml`): setiap rilis akan
menerbitkan **`ghcr.io/junandia/jugoblog`** dengan tag versi (mis.
`1.0.1`), tag `1.0`, dan `latest` untuk rilis stabil; multi-arch
linux/amd64 dan linux/arm64. Image-nya belum terbit, jadi untuk
sekarang build lokal dari `Dockerfile` resmi seperti contoh di bawah.
Image berjalan non-root (uid 10001), port 8080, volume
`/data`, healthcheck `/healthz`, dan tidak membawa credential apa pun —
konfigurasi datang dari wizard (tersimpan di volume) atau env saat
container dijalankan.

Jalan tercepat, database eksternal yang sudah ada:

```bash
docker build -t jugoblog .
docker run -d --name jugoblog --restart unless-stopped \
  -p 127.0.0.1:8080:8080 \
  -v jugoblog-data:/data \
  jugoblog
```

Lalu buka http://localhost:8080 dan selesaikan wizard `/install/`.
Perhatian host database di langkah 2: dari dalam container,
`127.0.0.1` adalah container itu sendiri — pakai nama container/host
database yang bisa dijangkau jaringan Docker.

Contoh compose lengkap dengan database terpisah dalam satu file
(password contoh wajib diganti, simpan di file `.env` di samping
compose, jangan di-commit):

```yaml
services:
  app:
    build: .
    image: jugoblog:local
    restart: unless-stopped
    ports:
      - "127.0.0.1:8080:8080"
    volumes:
      - jugoblog-data:/data
    depends_on:
      - db
  db:
    image: mariadb:11
    restart: unless-stopped
    environment:
      MARIADB_DATABASE: jugoblog
      MARIADB_USER: jugoblog
      MARIADB_PASSWORD: ${DB_PASSWORD:?isi di file .env}
      MARIADB_RANDOM_ROOT_PASSWORD: "1"
    volumes:
      - jugoblog-db:/var/lib/mysql
volumes:
  jugoblog-data:
  jugoblog-db:
```

Dengan compose di atas, isian wizard langkah 2: host `db`, port
`3306`, database/user `jugoblog`, password sesuai `.env` Anda.
Database tidak di-expose ke internet; aplikasi di-bind localhost dan
ditaruh di belakang Nginx/HTTPS (bagian berikutnya).

Volume `/data` wajib persisten: di sanalah `config.env`, uploads,
backup, dan binary persisten `/data/bin/jugoblog` hasil upgrade satu
klik tinggal (entrypoint image mengelolanya; lihat bagian Update
versi). Update image: build ulang dari source terbaru
(`docker build -t jugoblog .`; setelah image resmi terbit di GHCR,
cukup `docker pull ghcr.io/junandia/jugoblog:latest`) lalu recreate
container; binary image yang lebih baru dipasang
entrypoint, data di volume tidak berubah.

Contoh compose + Nginx lain ada di `deploy/` untuk pola bind mount
dan `env_file` dari file server di luar repo.

## Nginx + HTTPS

Pola umumnya: Nginx reverse-proxy ke port aplikasi di localhost,
sertifikat Let's Encrypt, dan header `X-Robots-Tag: noindex` hanya untuk
environment uji. Contoh config ada di `deploy/nginx-staging.conf`.
Pastikan vhost situs publik tidak membawa header noindex. Bila memakai
Cloudflare, sesuaikan mode proxy dan firewall origin dengan kebutuhan
server Anda.

## Keamanan setelah install: tidak perlu menghapus folder

Berbeda dengan WordPress/PHP, installer JuGoBlog ter-embed di dalam
binary — **tidak ada folder `install/` fisik yang perlu (atau bisa)
dihapus**. Begitu instalasi selesai, route installer dinonaktifkan
total secara otomatis:

- `GET /install/` redirect ke beranda.
- `POST`/`PUT`/`DELETE` dan semua subpath `/install/*` ditolak 403,
  kecuali `GET /install/status` yang hanya menjawab status terinstall.
- Setiap percobaan akses installer setelah terinstall dicatat di log
  server (method, path, IP) untuk audit.
- Penanda terinstall ganda: user admin + `installed_at` di settings
  database, dan file `data/installed.lock` di folder data.
- Satu-satunya jalan membuka wizard lagi adalah **reinstall bersih**
  dari menu admin Sistem oleh admin yang login (backup otomatis +
  konfirmasi ketik `REINSTALL` + password admin), atau reset manual
  operator seperti bagian Reset install untuk dev di bawah.

## Update versi

Versi terpasang tampil di footer admin dan halaman **Sistem**
(`./jugoblog -version` juga mencetaknya). Di halaman yang sama ada
tombol **Cek Update** yang memeriksa release terbaru di GitHub
(`junandia/jugoblog`): hasil di-cache 6 jam, tombol selalu memaksa cek
baru. Repo bersifat public, jadi cek update tidak butuh token;
`GITHUB_TOKEN` opsional boleh diisi di config server untuk menghindari
rate limit GitHub API dan tidak pernah ditampilkan di admin. Bila
belum ada release yang diterbitkan, halaman menampilkan pesan jujur
bahwa versi terbaru belum bisa dipastikan.

### Upgrade satu klik dari admin

Bila cek update menemukan versi lebih baru, halaman **Sistem**
menampilkan form **Upgrade ke vX** (khusus admin): wajib centang
konfirmasi, memasukkan ulang password admin, dan lolos CSRF. Yang
terjadi berurutan:

1. Asset resmi release diunduh dari GitHub: `jugoblog-linux-amd64`
   atau `jugoblog-windows-amd64.exe` sesuai platform, plus
   `checksums.txt` dari release yang sama. URL asset divalidasi ketat
   (https, host `github.com`, path `/junandia/jugoblog/releases/download/`;
   redirect hanya ke `*.githubusercontent.com`). Batas unduhan 100 MB.
   Platform lain (mis. linux/arm64, macOS) tidak didukung upgrade satu
   klik dan halaman Sistem menyatakannya apa adanya — pakai update
   manual di bawah.
2. sha256 binary diverifikasi terhadap `checksums.txt`. Tidak ada
   asset/checksum atau hash tidak cocok = upgrade batal, versi tidak
   berubah, kegagalan tercatat di audit log.
3. Backup wajib: dump database ke `data/backups/` (izin 600) dan salin
   binary lama ke `data/backups/`. Salah satu gagal = batal.
4. Penanda `data/upgrade-pending.json` ditulis, binary diganti atomik
   (temp di folder executable yang sama, chmod +x, fsync, rename;
   Windows: binary berjalan di-rename ke `.old` dulu), lalu aplikasi
   restart sendiri (Unix `exec`, Windows spawn proses baru).
5. Binary baru menjalankan migration lalu self health check
   `/healthz` (batas 60 detik). Sehat = penanda dihapus, audit
   `system.upgrade_success`. Gagal start/migration/health = rollback
   otomatis ke binary lama dari backup, audit
   `system.upgrade_rollback`. Binary baru yang crash berulang juga
   di-rollback (anti loop). Semua tahap tercatat di audit log
   (`system.upgrade_started/success/failed/rollback`) tanpa secret.

Syarat: **folder binary harus bisa ditulis** user aplikasi (di Docker
sudah diatur entrypoint, lihat di bawah). Bila tidak bisa, form upgrade
menolak dengan pesan jujur sebelum mengunduh apa pun.

Di Docker, image membawa binary di `/app/jugoblog`, tetapi entrypoint
(`scripts/docker-entrypoint.sh`) menyalinnya ke binary persisten
`/data/bin/jugoblog` hanya bila belum ada atau versi image lebih baru
(dibandingkan lewat `-version`), lalu menjalankan binary persisten
itu. Upgrade satu klik mengganti `/data/bin/jugoblog`, jadi versi
hasil upgrade bertahan saat container di-recreate dengan image lama;
sebaliknya deploy image yang lebih baru tetap menang. Entrypoint juga
berperan supervisor: bila binary baru keluar/hang melewati batas
watchdog (default 120 detik, `UPGRADE_ENTRYPOINT_TIMEOUT_SECONDS`)
selagi penanda pending masih ada, binary lama dipulihkan dari backup
dan dijalankan lagi — termasuk binary baru yang bahkan tidak bisa
start sama sekali. Volume `/data` karena itu wajib persisten dan
bisa ditulis uid 10001.

Keterbatasan jujur:

- Windows di bawah service manager (NSSM/Task Scheduler): restart
  upgrade men-spawn proses baru sebagai anak proses lama, bukan
  service itu sendiri; service manager bisa menganggap service
  berhenti dan/atau menjalankan binary lagi sehingga dua proses
  berebut port. Untuk Windows production, jadwalkan restart service
  manual setelah upgrade, atau jalankan tanpa service manager.
  File `.old` dibersihkan otomatis pada start sehat berikutnya.
- Di luar Docker, binary baru yang hang tanpa pernah exit dan tanpa
  menjawab health check tidak di-rollback otomatis (tidak ada
  supervisor); yang ter-rollback otomatis adalah gagal
  start/migration/health check dari proses yang benar-benar jalan,
  crash berulang, dan semua kasus di Docker lewat entrypoint.
- Rollback memulihkan binary, bukan database. Migration JuGoBlog
  bersifat aditif; backup database sebelum upgrade tetap tersedia di
  `data/backups/` bila operator perlu restore manual.
- `GITHUB_API_URL`/`GITHUB_REPO` bisa dioverride di config server
  (mirror/test). Bila API dioverride, host asset boleh sama dengan
  host API tersebut — itu memang disengaja untuk server mock lokal
  saat test; jangan override di production kecuali mirror tepercaya.

### Update manual (operator)

1. Backup dulu (`scripts/backup.sh`, lihat [Arsitektur](arsitektur.md)).
2. Pull kode baru, build binary/image baru. Di Docker, image baru yang
   versinya lebih tinggi otomatis menggantikan binary persisten saat
   container start; binary persisten yang lebih baru dari image
   dipertahankan, jadi menurunkan versi lewat image lama saja tidak
   cukup — hapus `/data/bin/jugoblog` di volume bila memang ingin
   kembali ke binary image.
3. Restart aplikasi. Migration baru jalan otomatis saat start dan tercatat
   di tabel `schema_migrations`; migration lama tidak dijalankan ulang.
4. Cek `/healthz`, beranda, dan `/admin/login`.

## Reset install untuk dev

Hanya untuk environment dev/test, dan dilakukan secara sadar:

1. Hentikan aplikasi.
2. Hapus file config dan penanda: `rm data/config.env data/installed.lock`
   (atau path `$JUGOBLOG_CONFIG`).
3. Hapus/kosongkan database JuGoBlog dev tersebut, **atau** hapus semua
   user admin di dalamnya. Selama masih ada admin, installer tetap terkunci
   walaupun config dihapus — itu memang pengamannya.
4. Jalankan lagi aplikasi; wizard `/install/` muncul kembali.

Jangan lakukan ini di server yang datanya dipakai.

## Troubleshooting

| Gejala | Penyebab & perbaikan |
|---|---|
| Selalu redirect ke `/install/` | Belum ada admin di database, atau config database belum terbaca. Selesaikan wizard, atau periksa env/file config. |
| Tes koneksi: "user atau password salah" | Kredensial DB keliru atau user tidak punya hak ke database itu. |
| Tes koneksi: "tidak bisa menjangkau server" | Host/port salah, MariaDB mati, atau firewall. Di Docker, host adalah nama container database, bukan 127.0.0.1. |
| Tes koneksi: "database belum ada" | Centang "Buat database bila belum ada" (butuh hak CREATE) atau buat manual. |
| Langkah 1 ada yang "Gagal" | Folder data/uploads tidak bisa ditulis user aplikasi. Perbaiki kepemilikan folder (Docker: uid 10001). |
| `/install/` redirect ke beranda | Sudah terinstall. Itu perilaku benar; installer terkunci. |
| Aplikasi berhenti: "database: ..." saat start | Env menunjuk database yang tidak terjangkau. Ini disengaja: perbaiki env/database, installer tidak dibuka untuk instalasi yang dikelola env. |
| Lupa password admin | Belum ada fitur reset via email. Atur ulang hash lewat akses database oleh operator, atau seed ulang admin di dev. |
| Lupa token API | Token hanya tampil sekali. Buat token baru dengan seed CLI (`API_TOKEN=... ./jugoblog -seed`) oleh operator server. |
