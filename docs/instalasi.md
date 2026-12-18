# Instalasi JuGoBlog

Ada dua jalan resmi:

1. **Wizard web `/install/`** (seperti wp-install WordPress) — untuk install
   baru dari nol, tanpa menyentuh file config manual.
2. **Manual via environment/CLI** — untuk staging/production yang dikelola
   operator (cara yang dipakai staging sekarang).

Keduanya menghasilkan instalasi yang sama: migration jalan, kategori generik **Umum** dan
settings ter-seed, akun admin ada, token API awal dibuat.

## Syarat

- Binary JuGoBlog (build dengan Go 1.23+) atau Docker.
- MariaDB 11 / MySQL 8 yang bisa dijangkau aplikasi, plus satu user
  database. Untuk wizard, user itu perlu hak `CREATE` bila database belum
  dibuat, dan hak penuh di database JuGoBlog (migration membuat tabel).
- Folder data dan uploads bisa ditulis user aplikasi. Di Docker image
  resmi user-nya non-root uid 10001, folder data `/data`.
- Port aplikasi (default 8080) di belakang Nginx/HTTPS untuk pemakaian
  publik. Jangan expose port database ke internet.

## Install dari nol via wizard

1. Jalankan binary tanpa konfigurasi database apa pun:

   ```bash
   ./jugoblog            # atau: go run ./cmd/jugoblog
   ```

   Di Docker:

   ```bash
   docker run -d --name jugoblog -p 127.0.0.1:8080:8080 \
     -v jugoblog-data:/data jugoblog:staging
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
   pertama "Halo dari JuGoBlog".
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

Untuk server yang dikelola operator (staging sekarang memakai cara ini):

```bash
export APP_ENV=staging APP_PORT=8080 NOINDEX=1
export SITE_URL=https://stgjugoblog.junandia.my.id
export DB_HOST=127.0.0.1 DB_PORT=3306 DB_NAME=jugoblog_staging
export DB_USER=jugoblog_staging DB_PASSWORD='...'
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
  config installer, jadi staging yang sudah jalan tidak terpengaruh file
  config apa pun.

## Docker / Compose

Staging memakai `deploy/docker-compose.staging.yml`: app bind
`127.0.0.1:18081`, database di network Docker internal, uploads dan data
bind mount dari host, `env_file` dari file server di luar repo. Jalankan
dari server:

```bash
docker compose -f deploy/docker-compose.staging.yml up -d --build
```

Untuk install baru murni Docker, jalankan image tanpa env database dan
dengan volume `/data`, lalu selesaikan wizard seperti di atas. Volume
`/data` wajib persisten: di sanalah `config.env` dan uploads tinggal.

## Nginx + HTTPS

Pola staging: Nginx reverse-proxy ke `127.0.0.1:18081`, sertifikat
Let's Encrypt, header `X-Robots-Tag: noindex` khusus staging. Contoh
config ada di `deploy/nginx-staging.conf`. Catatan dari staging nyata:
firewall server hanya menerima 80/443 dari range IP Cloudflare, jadi
subdomain staging harus **Proxied** di Cloudflare agar bisa diakses dan
sertifikat bisa diterbitkan lewat challenge HTTP yang diteruskan proxy.
Untuk live nanti, vhost live tidak boleh membawa header noindex staging.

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

Versi terpasang tampil di footer admin dan halaman **Sistem**.
Di halaman yang sama ada tombol **Cek Update** yang memeriksa release
terbaru di GitHub (`junandia/jugoblog`): hasil di-cache 6 jam, tombol
selalu memaksa cek baru. Repo bersifat public, jadi cek update tidak
butuh token; `GITHUB_TOKEN` opsional boleh diisi di config server untuk
menghindari rate limit GitHub API dan tidak pernah ditampilkan di admin.
Bila belum ada release yang diterbitkan, halaman menampilkan pesan jujur
bahwa versi terbaru belum bisa dipastikan.
JuGoBlog **tidak** mengunduh/mengganti binary sendiri — update tetap
manual oleh operator:


1. Backup dulu (`scripts/backup.sh`, lihat [Arsitektur](arsitektur.md)).
2. Pull kode baru, build binary/image baru.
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

Jangan lakukan ini di staging/production yang datanya dipakai.

## Troubleshooting

| Gejala | Penyebab & perbaikan |
|---|---|
| Selalu redirect ke `/install/` | Belum ada admin di database, atau config database belum terbaca. Selesaikan wizard, atau periksa env/file config. |
| Tes koneksi: "user atau password salah" | Kredensial DB keliru atau user tidak punya hak ke database itu. |
| Tes koneksi: "tidak bisa menjangkau server" | Host/port salah, MariaDB mati, atau firewall. Di Docker, host adalah nama container database, bukan 127.0.0.1. |
| Tes koneksi: "database belum ada" | Centang "Buat database bila belum ada" (butuh hak CREATE) atau buat manual. |
| Langkah 1 ada yang "Gagal" | Folder data/uploads tidak bisa ditulis user aplikasi. Perbaiki kepemilikan folder (Docker: uid 10001). |
| `/install/` redirect ke beranda | Sudah terinstall. Itu perilaku benar; installer terkunci. |
| Aplikasi berhenti: "database: ..." saat start | Env staging/production menunjuk database yang tidak terjangkau. Ini disengaja: perbaiki env/database, installer tidak dibuka untuk env production. |
| Lupa password admin | Belum ada fitur reset via email. Atur ulang hash lewat akses database oleh operator, atau seed ulang admin di dev. |
| Lupa token API | Token hanya tampil sekali. Buat token baru dengan seed CLI (`API_TOKEN=... ./jugoblog -seed`) oleh operator server. |
