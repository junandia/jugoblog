# Monitoring, Alert, dan Staging Satu Perintah

Kartu #39: monitoring internal, alert webhook, update aman, dan
staging satu klik/perintah.

## Monitoring internal

- Setiap request dicatat ringan di memori (bucket per menit, 24 jam
  terakhir): total request, error 5xx, latensi rata-rata, dan
  histogram latensi untuk perkiraan p95 (batas bin, bukan eksak).
- Agregat per jam di-flush tiap menit ke tabel `monitor_hourly`
  (migration `0008`), jadi angka 24 jam bertahan melewati restart.
  Agregat lebih tua dari 90 hari dibersihkan otomatis.
- Halaman admin **Monitoring / Alert** (`/admin/monitoring`, admin
  saja): status database, versi, environment, uptime proses, error
  rate 1 jam/24 jam, rata-rata+p95, dan daftar request 5xx terakhir
  (path tanpa query string, supaya token di query tidak tercatat).
- `GET /healthz` tetap ringan (`OK`) untuk load balancer/monitor
  eksternal. `GET /healthz/detail` mengembalikan JSON detail dan
  hanya bisa dibuka admin login atau monitor eksternal dengan env
  `HEALTH_TOKEN` (header `Authorization: Bearer <token>` atau
  `X-Health-Token`). Tanpa keduanya: `401` tanpa detail.

## Alert webhook

Konfigurasi di halaman Monitoring (admin saja):

- URL webhook generik: alert dikirim `POST` JSON
  (`event`, `site`, `env`, `version`, `time`, `message`, `details`)
  hanya ke URL yang diisi admin. Timeout 5 detik.
- Secret opsional dikirim sebagai header
  `X-JuGoBlog-Alert-Secret`, disimpan di database, dan **tidak pernah
  ditampilkan ulang**; kosongkan kolom secret berarti tidak diubah,
  centang "Hapus secret" untuk mengosongkan.
- Pemicu otomatis: error 5xx mencapai ambang (default **5 error
  dalam 5 menit**) atau health check internal database gagal
  (ping tiap menit; alert pada transisi sehat→gagal dan satu alert
  pemulihan). Cooldown default 30 menit per jenis alert mencegah spam.
- Tombol **Tes Alert** mengirim satu alert tes (jalan walau alert
  otomatis nonaktif) untuk membuktikan webhook sebelum diaktifkan.
- Setiap pengiriman/kegagalan dicatat di Audit Log
  (`monitoring.alert`, `monitoring.alert_test`) — hanya host webhook,
  tidak pernah URL utuh atau secret.

### Keterbatasan jujur: "blog down total"

Alert dari dalam aplikasi hanya bisa terkirim selama proses aplikasi
hidup. Bila server/proses mati total, tidak ada yang bisa mengirim
alert. Untuk deteksi down, pasang **monitor eksternal** (layanan
uptime di luar server) yang memukul `/healthz` secara berkala; pakai
`/healthz/detail` + `HEALTH_TOKEN` bila monitor itu perlu membedakan
"proses hidup tapi database mati" (status `degraded`, HTTP 503).

## Update aman

Sudah terbukti di kartu #52: upgrade satu klik via admin Sistem
dengan backup database+binary, verifikasi sha256, self health check
`/healthz`, dan rollback otomatis ke versi lama bila binary baru
tidak sehat. Kartu ini tidak mengubah jalur itu.

## Staging satu perintah + noindex

Di server, dari root repo:

```bash
./scripts/deploy-staging.sh            # backup -> build -> up -> health -> verifikasi noindex
./scripts/deploy-staging.sh --no-backup
DRY_RUN=1 ./scripts/deploy-staging.sh  # cetak perintah saja
```

Skrip gagal keras bila file env staging tidak ada, `/healthz` tidak
sehat dalam 60 detik, `robots.txt` tidak berisi `Disallow: /`, atau
header `X-Robots-Tag: noindex` tidak ada.

Noindex berlapis:

1. Environment staging (`APP_ENV=staging` / `NOINDEX=1`) **memaksa**
   noindex: `robots.txt` Disallow, header `X-Robots-Tag`, dan meta
   robots. Ini tidak bisa dimatikan dari admin (pengaman staging).
2. Di environment non-staging, admin bisa menyalakan noindex lewat
   toggle **site_noindex** di halaman Monitoring (dengan peringatan:
   menyalakan di situs live membuat situs hilang dari pencarian).
3. Nginx staging menambah header `X-Robots-Tag` sebagai lapisan luar.

Catatan jujur: skrip ini men-deploy kode ke staging yang sudah ada;
ia **tidak menyalin data production** karena JuGoBlog belum live —
belum ada production untuk disalin. Staging saat ini instalasi
tersendiri yang selalu noindex. Salin-production-ke-staging baru
masuk akal setelah cutover live dan akan jadi pekerjaan tersendiri.
