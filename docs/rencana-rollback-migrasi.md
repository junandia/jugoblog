# Rencana Rollback Migrasi WordPress → JuGoBlog

Dokumen keputusan untuk kartu 29 (keputusan live). Dokumen ini **bukan** izin
cutover: pindah live hanya setelah semua prasyarat di bawah terpenuhi dan
Nenden menyetujui checklist keputusan di bagian akhir.

## Kondisi saat ini (acuan)

| Komponen | Kondisi |
|---|---|
| Blog live | WordPress, container `junandia-blog-wordpress` di UKKAZU-PROD, bind `127.0.0.1:18080`, di belakang Nginx + Cloudflare |
| Database JuGoBlog staging | MariaDB, container `jugoblog-db-staging`, bind `127.0.0.1:3307` (localhost saja) |
| App JuGoBlog staging | Direncanakan container `jugoblog-app-staging`, bind `127.0.0.1:18081` (lihat `deploy/docker-compose.staging.yml`) |
| DNS / Cloudflare | `junandia.my.id` menunjuk ke origin UKKAZU-PROD yang sama |

Prinsip utama: **WordPress tidak diubah dan tidak dihapus selama masa
percobaan live.** Rollback adalah mengembalikan arah Nginx ke WordPress,
bukan memulihkan WordPress dari backup. Selama WordPress utuh dan tetap
jalan, rollback hanya butuh hitungan menit.

## Prasyarat sebelum cutover (semua wajib)

- [ ] **AdSense selesai.** Peninjauan AdSense junandia.my.id sudah ada
      keputusan final dan, bila disetujui, iklan terbukti tampil normal di
      WordPress. Jangan cutover di tengah peninjauan: perubahan platform
      saat review berisiko mengacaukan penilaian Google. Kode AdSense dan
      `ads.txt` yang sama persis (publisher ID yang sama) harus terbukti
      tampil di JuGoBlog staging sebelum cutover.
- [ ] **Paritas konten terbukti.** Semua artikel, halaman (Tentang, Kontak,
      Kebijakan Privasi, dll.), kategori, dan gambar featured dari
      WordPress sudah termigrasi ke JuGoBlog dan diverifikasi satu per
      satu (jumlah artikel cocok, tidak ada gambar rusak).
- [ ] **Paritas URL terbukti.** Setiap URL live WordPress (artikel,
      kategori, halaman, sitemap, feed bila ada) membuka konten yang sama
      di JuGoBlog dengan status 200, atau redirect 301 yang disengaja.
      Tidak ada URL terindeks yang jadi 404. Diuji dari daftar URL sitemap
      WordPress, bukan contoh acak.
- [ ] **SEO tidak bocor.** Di JuGoBlog versi live: tidak ada header/meta
      `noindex` (pengaman staging `NOINDEX=1` dan header Nginx staging
      TIDAK boleh ikut ke vhost live), canonical menunjuk
      `https://junandia.my.id/...`, `sitemap.xml` dan `robots.txt` benar,
      meta description dan Open Graph tampil.
- [ ] **Fungsi admin terbukti di staging.** Login admin, tulis/edit/publish
      artikel, upload gambar, dan thumbnail berjalan di staging.
- [ ] **Backup terverifikasi.** Backup WordPress (database + `wp-content`)
      dan backup JuGoBlog (`scripts/backup.sh`) sudah dibuat **dan sudah
      diuji restore** ke container bersih (`scripts/restore.sh`), bukan
      hanya file-nya ada. Checksum cocok.
- [ ] **Uji beban ringan.** Halaman depan dan artikel JuGoBlog staging
      merespons cepat dan stabil; `/healthz` hijau.
- [ ] **Jendela waktu disepakati.** Cutover dilakukan di jam trafik rendah,
      Nenden siap memantau, dan tidak ada jadwal publish artikel otomatis
      yang jalan di tengah cutover (jadwal berita/CPNS/Edukasi dimatikan
      sementara atau diarahkan ulang secara sadar).

## Langkah cutover

1. **Bekukan konten WordPress.** Umumkan ke diri sendiri: tidak ada artikel
   baru/edit di WordPress mulai titik ini sampai cutover selesai atau
   dibatalkan. Matikan sementara cron publish otomatis.
2. **Backup terakhir kedua sisi.** Backup WordPress penuh + jalankan
   `scripts/backup.sh` untuk JuGoBlog. Simpan salinan di luar server
   (mis. Google Drive) sebelum lanjut.
3. **Sinkronisasi akhir.** Migrasi ulang selisih konten WordPress →
   JuGoBlog (artikel yang terbit setelah migrasi awal), lalu ulangi cek
   jumlah artikel dan contoh URL.
4. **Siapkan app live JuGoBlog** sebagai container terpisah dari staging
   (staging tetap hidup untuk pengujian, tetap `noindex`). Usulan nama
   `jugoblog-app`, bind `127.0.0.1:18082` — nama/port final adalah
   keputusan Nenden (lihat checklist). Di app live: `NOINDEX` mati,
   database live terpisah dari database staging, `ads.txt` dan kode
   AdSense sama seperti WordPress.
5. **Verifikasi app live sebelum trafik masuk.** Lewat `curl` ke
   `127.0.0.1:<port-live>` dengan header `Host: junandia.my.id`: halaman
   depan, satu artikel lama, satu kategori, `/sitemap.xml`, `/robots.txt`,
   `/ads.txt`, `/healthz` semuanya benar dan tanpa `noindex`.
6. **Alihkan Nginx.** Di vhost `junandia.my.id`, ubah `proxy_pass` dari
   `http://127.0.0.1:18080` (WordPress) ke port app live JuGoBlog.
   Simpan salinan file vhost lama sebelum diubah. Lalu:
   `nginx -t && systemctl reload nginx` (atau reload container Nginx,
   sesuai cara Nginx dijalankan di server).
7. **Purge cache Cloudflare** untuk `junandia.my.id` agar pengunjung tidak
   menerima campuran halaman WordPress lama dan JuGoBlog baru.
8. **Verifikasi publik segera** (daftar di bagian verifikasi pasca-cutover
   di bawah). Pantau log error Nginx dan app selama minimal 1 jam pertama,
   lalu berkala selama masa percobaan.
9. **WordPress dibiarkan jalan** di `127.0.0.1:18080`, tidak dihapus,
   tidak diubah, selama masa percobaan (usulan minimal 14 hari, keputusan
   Nenden). Database WordPress tidak disentuh JuGoBlog sama sekali.

### Verifikasi pasca-cutover

- [ ] `https://junandia.my.id/` tampil JuGoBlog, HTTPS valid, tanpa
      peringatan sertifikat.
- [ ] 5–10 URL artikel lama acak dari sitemap membuka artikel yang benar.
- [ ] Gambar featured dan gambar di dalam artikel tampil.
- [ ] `/ads.txt` isinya sama seperti sebelum cutover; iklan AdSense tampil.
- [ ] Tidak ada `X-Robots-Tag: noindex` / meta `noindex` di halaman live.
- [ ] Login admin JuGoBlog bisa; publish artikel uji lalu hapus/tarik.
- [ ] Search Console: tidak ada lonjakan error 404/5xx pada jam-jam awal.
- [ ] Log Nginx/app: tidak ada error berulang (5xx, koneksi database gagal).

## Pemicu rollback

Rollback segera, tanpa menunggu "mungkin membaik", bila salah satu terjadi:

- Halaman depan atau artikel mengembalikan 5xx / kosong / error database
  dan tidak pulih dalam ±15 menit perbaikan.
- `/healthz` app live gagal berulang atau container restart terus.
- Banyak URL lama 404 atau gambar hilang secara massal.
- `noindex` bocor ke live, canonical salah domain, atau `ads.txt` berubah/
  hilang (risiko SEO dan AdSense — ini pemicu tercepat, jangan ditunda).
- Iklan AdSense tidak tampil karena kode hilang/berubah.
- Login/publish admin tidak bisa, sehingga artikel terjadwal tidak terbit.
- Respons sangat lambat dibanding WordPress dan mengganggu pengunjung.
- Ada keraguan keamanan (mis. celah di admin/upload) yang belum dipahami.

Keputusan rollback boleh diambil siapa pun yang memantau saat itu (Nenden
atau Muse) tanpa menunggu persetujuan tambahan — mengembalikan WordPress
selalu aman karena WordPress tidak diubah.

## Langkah rollback (persis)

DNS dan Cloudflare **tidak berubah**: origin tetap UKKAZU-PROD yang sama,
yang berubah hanya arah `proxy_pass` di Nginx. Karena itu rollback tidak
menunggu propagasi DNS.

1. **Catat dulu** jam mulai masalah dan gejala (screenshot/log secukupnya),
   tapi jangan menunda langkah 2 demi dokumentasi.
2. **Kembalikan vhost Nginx** `junandia.my.id`: ubah `proxy_pass` kembali
   ke `http://127.0.0.1:18080` (container `junandia-blog-wordpress`), atau
   pulihkan salinan file vhost lama yang disimpan sebelum cutover.
3. **Uji dan reload Nginx:** `nginx -t` harus sukses, lalu
   `systemctl reload nginx` (atau reload container Nginx sesuai setup).
   Bila `nginx -t` gagal, jangan reload — perbaiki file vhost dulu;
   konfigurasi lama yang sedang jalan tetap melayani trafik.
4. **Purge cache Cloudflare** untuk `junandia.my.id` agar halaman
   JuGoBlog yang ter-cache tidak terus disajikan.
5. **Jangan matikan/hapus JuGoBlog.** Biarkan container app dan database
   JuGoBlog tetap jalan tanpa trafik untuk penyelidikan. Jangan restore
   database apa pun pada tahap ini — database WordPress tidak pernah
   diubah, jadi tidak ada yang perlu dipulihkan.
6. **Tangani selisih konten.** Artikel/komentar yang terbit di JuGoBlog
   setelah cutover tidak otomatis ada di WordPress. Buat daftarnya dari
   JuGoBlog, lalu terbitkan ulang manual di WordPress bila perlu. Inilah
   alasan masa percobaan sebaiknya minim publish baru sampai stabil.
7. **Nyalakan kembali jadwal publish** yang dimatikan saat cutover, setelah
   verifikasi pasca-rollback hijau.

## Verifikasi pasca-rollback

- [ ] `https://junandia.my.id/` kembali menampilkan WordPress.
- [ ] Artikel lama acak, gambar, dan halaman statis normal.
- [ ] `/ads.txt` dan iklan AdSense normal seperti sebelum cutover.
- [ ] Login wp-admin bisa; tidak ada error di log Nginx.
- [ ] Search Console dipantau 1–2 hari: tidak ada lonjakan 404/5xx.
- [ ] Penyebab rollback dicatat di kartu kanban; cutover ulang hanya
      setelah penyebab diperbaiki dan terbukti di staging.

## Checklist keputusan yang harus diambil Nenden

- [ ] Setuju cutover hanya setelah keputusan AdSense final? (Rekomendasi: ya.)
- [ ] Tanggal/jam cutover (jam trafik rendah) dan siapa yang memantau jam pertama.
- [ ] Nama container dan port app live JuGoBlog (usulan: `jugoblog-app`,
      `127.0.0.1:18082`), terpisah dari staging `jugoblog-app-staging:18081`.
- [ ] Database live JuGoBlog terpisah dari `jugoblog_staging`? (Rekomendasi: ya.)
- [ ] Lama masa percobaan sebelum WordPress boleh dimatikan/dihapus
      (usulan: minimal 14 hari stabil; setelah itu pun backup WordPress
      terakhir disimpan permanen di luar server).
- [ ] Selama masa percobaan: publish artikel baru di mana — ditahan,
      di JuGoBlog (risiko backport manual saat rollback), atau tetap
      disiapkan sebagai draf? Jadwal otomatis berita/CPNS/Edukasi
      diarahkan ke mana?
- [ ] Ambang rollback disetujui seperti daftar pemicu di atas, termasuk
      izin rollback tanpa menunggu persetujuan tambahan.
- [ ] Staging `staging.junandia.my.id` tetap hidup setelah live (untuk uji
      fitur) dengan `noindex`, atau dimatikan?
- [ ] Setelah stabil: WordPress diarsipkan bagaimana (backup final +
      hapus container) dan kapan subdomain/redirect lama dibersihkan?
