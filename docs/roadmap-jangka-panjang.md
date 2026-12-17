# Roadmap Jangka Panjang JuGoBlog

Dokumen ini adalah rencana resmi pengembangan JuGoBlog setelah MVP.
JuGoBlog adalah CMS blog Golang pengganti WordPress jangka panjang untuk
junandia.my.id: blog tutorial teknologi berbahasa Indonesia dengan banyak
author, artikel terjadwal setiap hari, monetisasi AdSense, dan produk
digital. Semua fitur di dokumen ini adalah **rencana** — belum ada yang
diklaim selesai sebelum dibuktikan di staging dan di-review.

## Visi

Satu binary Go yang ringan dan cepat menggantikan WordPress tanpa
mengorbankan URL, SEO, dan alur publikasi yang sudah berjalan, lalu
tumbuh menjadi platform penerbitan yang aman, mudah dioperasikan satu
orang, dan siap mendukung pertumbuhan trafik, AdSense, serta penjualan
produk digital Junandia.

## Prinsip

1. **Ringan, satu binary.** Server-side rendering, JavaScript seperlunya,
   dependency sedikit dan terawat. Tidak meniru WordPress.
2. **URL dan SEO tidak berubah.** Kontrak URL bentuk WordPress adalah
   hukum: `/{slug}/`, `/kategori/{slug}/`, `/tag/{slug}/`,
   `/author/{slug}/`, sitemap, robots, ads.txt, feed. URL yang berubah
   wajib redirect 301.
3. **Aman secara default.** bcrypt, session aman, CSRF, rate limit,
   token API ter-hash, kredensial hanya di environment server.
4. **Tanpa plugin sembarangan.** Ekstensi hanya lewat webhook/API yang
   terbatas dan ter-audit, bukan kode pihak ketiga yang jalan di proses
   utama. Tema adalah set template, bukan kode bebas.
5. **Dibuktikan di staging dulu.** Setiap fase masuk Review dengan bukti
   test; keputusan live selalu di tangan Nenden.
6. **Realistis untuk satu operator.** Fitur dinilai dari manfaat nyata
   untuk blog tutorial + AdSense + produk digital, bukan kelengkapan
   ala CMS generik.

## Keputusan desain terkunci

Ditetapkan Nenden, berlaku sebelum migrasi live:

- **Admin memakai AdminLTE.** Panel admin dibangun di atas AdminLTE
  (lisensi MIT, dicatat di repo) agar dashboard, tabel artikel, form
  editor, dan halaman pengaturan rapi dan familiar. Aset AdminLTE
  di-vendor dan di-embed ke binary — **tanpa CDN**, supaya admin tetap
  cepat dan bisa jalan offline/lokal. Hanya aset yang benar-benar
  dipakai yang dibawa, agar binary tidak membengkak.
- **Frontend dibangun sendiri seperti situs berita.** Tema publik custom
  (bukan template pasaran): header logo + menu kategori, area
  breaking/headline, grid kartu artikel ber-thumbnail, sidebar
  terpopuler/terbaru, halaman artikel dengan breadcrumb, tombol share,
  dan artikel terkait, arsip kategori/tag/author, footer lengkap,
  responsif mobile, dan slot iklan AdSense disiapkan di posisi yang
  aman (tidak mengganggu Core Web Vitals, tidak memicu klik tidak
  sengaja). Server-side rendering penuh demi SEO dan kecepatan.

Keduanya prioritas tinggi (P1) dan menjadi syarat tampilan sebelum
migrasi live, sejajar dengan paritas URL/konten/SEO.

## Prioritas dan prasyarat umum

- **P1** — dikerjakan lebih dulu; berdampak langsung ke keamanan,
  SEO, atau operasional harian.
- **P2** — penting untuk pertumbuhan; setelah fondasi stabil.
- **P3** — nilai jangka panjang; dikerjakan bila kebutuhan terbukti.
- Fase A–B prasyaratnya migrasi live stabil (atau staging paritas
  penuh). Fase D yang menyentuh iklan menunggu AdSense approved.
  Fase C–E mengikuti data trafik dan kebutuhan nyata, bukan jadwal
  kalender.

---

## Fase A — Penguat Inti

Prasyarat: MVP terbukti di staging; sebagian bisa paralel sebelum live,
sisanya setelah migrasi live stabil.

| Fitur | Prioritas | Manfaat | Kriteria kasar |
| --- | --- | --- | --- |
| Revisi/versioning artikel | P1 | Artikel harian banyak author aman dari salah edit; bisa rollback isi | Setiap simpan menyimpan revisi; admin bisa lihat diff ringkas dan restore versi lama |
| Media library + optimasi gambar | P1 | Thumbnail 1280×720 tidak membebani halaman; hemat bandwidth VPS | Upload otomatis resize beberapa ukuran + konversi WebP, alt text wajib, galeri media bisa dicari/dipakai ulang |
| Pencarian full-text | P1 | Pembaca tutorial menemukan artikel lama; mengurangi bounce | Index full-text MariaDB, hasil relevan urut skor, halaman `/cari/` cepat dan ter-paginasi |
| Artikel terkait + TOC otomatis | P1 | Sesi baca lebih panjang, internal link alami | Terkait berdasarkan kategori/tag/frasa kunci; TOC dari heading artikel dengan anchor stabil |
| Redirect manager UI | P1 | Slug yang berubah tidak membunuh SEO | CRUD redirect 301 di admin, deteksi loop dan konflik slug, log hit |
| Structured data schema | P1 | Rich result Google untuk tutorial/FAQ/berita | JSON-LD Article, FAQPage (bila ada FAQ), BreadcrumbList, Organization; valid di Rich Results Test |
| Sitemap image/news + RSS per kategori | P2 | Indexing gambar thumbnail dan kategori berita lebih cepat | `sitemap-image.xml`, sitemap berita untuk kategori Berita Indonesia, `/kategori/{slug}/feed/` |
| Cache halaman + header CDN | P2 | Trafik naik tanpa upgrade VPS | Cache HTML publik dengan invalidasi saat artikel berubah, ETag/Cache-Control benar, siap di belakang CDN |

## Fase B — Keamanan & Operasional

Prasyarat: sebelum/saat live; backup dan monitoring tidak menunggu
trafik besar.

| Fitur | Prioritas | Manfaat | Kriteria kasar |
| --- | --- | --- | --- |
| 2FA admin (TOTP) | P1 | Akun admin adalah kunci seluruh blog | TOTP authenticator + recovery code sekali pakai, wajib untuk role admin |
| Role granular | P1 | Author/editor tidak perlu akses penuh | Role admin/editor/author/contributor dengan izin per aksi, contributor hanya draft |
| Audit log | P1 | Tahu siapa mengubah apa, penting untuk publikasi otomatis | Log login, CRUD artikel/pengaturan, perubahan role; bisa difilter di admin |
| Backup otomatis ke object storage | P1 | VPS rusak bukan akhir blog | Jadwal harian DB+media ke object storage, retensi jelas, enkripsi arsip |
| Restore satu klik | P1 | Pemulihan cepat tanpa hafal perintah | Restore dari backup terpilih ke staging/production dengan konfirmasi dan verifikasi |
| Monitoring uptime/error + alert | P1 | Tahu blog down sebelum pembaca | Health check eksternal, log error terstruktur, alert ke email/Telegram saat down/error melonjak |
| Update binary aman + rollback versi | P2 | Upgrade tanpa drama | Deploy versi baru dengan health check otomatis; gagal = kembali ke binary lama |
| Staging satu klik | P2 | Uji perubahan tanpa menyentuh live | Salin production ke staging (data disamarkan seperlunya), noindex selalu |

## Fase C — Pertumbuhan

Prasyarat: live stabil dan trafik organik berjalan; urutan mengikuti
data, bukan asumsi.

| Fitur | Prioritas | Manfaat | Kriteria kasar |
| --- | --- | --- | --- |
| Komentar + anti-spam + moderasi | P2 | Interaksi pembaca tutorial/berita | Komentar berjenjang, moderasi antrean, anti-spam (rate limit, kata terlarang, honeypot), tanpa membebani halaman |
| Newsletter/email subscribe | P2 | Audiens milik sendiri, tidak tergantung Google | Form subscribe double opt-in, kirim ringkasan artikel terjadwal, unsubscribe sekali klik |
| Share terjadwal ke media sosial | P2 | Artikel harian otomatis terpromosi | Jadwal posting Facebook/Threads dari artikel terbit, template caption per kategori |
| Analytics internal ringan | P2 | Tahu artikel terlaris tanpa cookie berat | Pageview agregat per artikel/kategori/referrer, tanpa fingerprinting, dashboard admin |
| A/B test judul/thumbnail | P3 | CTR naik dari data, bukan tebakan | Dua varian judul/thumbnail, pembagian trafik adil, pemenang otomatis setelah sampel cukup |
| Internal link suggestion | P2 | SEO dan sesi baca naik, author terbantu | Saat menulis, editor menyarankan artikel terkait untuk ditautkan |
| SEO checker di editor | P1 | Standar artikel Junandia terjaga konsisten | Skor frasa kunci, meta, panjang, heading, alt text, keterbacaan Bahasa Indonesia sederhana |
| Multi-bahasa (en subdomain) | P3 | Pasar pembaca lebih luas setelah Indonesia kuat | `en.junandia.my.id`, hreflang benar, terjemahan per artikel terhubung, sitemap terpisah |

## Fase D — Monetisasi & Produk

Prasyarat: AdSense approved untuk fitur iklan; produk digital mengikuti
kesiapan katalog (Kisah Nabi, tools, dan seterusnya).

| Fitur | Prioritas | Manfaat | Kriteria kasar |
| --- | --- | --- | --- |
| Manajer slot iklan AdSense | P1 setelah approved | Penempatan iklan terkendali, tidak merusak UX/CLS | Slot per posisi (header, in-article, sidebar, footer), matikan per kategori/halaman, lazy load |
| Halaman produk + affiliate disclosure | P2 | Rekomendasi produk rapi dan patuh kebijakan | Template halaman produk, label afiliasi otomatis, rel sponsored/nofollow benar |
| Membership/paywall ringan | P3 | Pendapatan selain iklan | Artikel premium sebagian, login pembaca, pembayaran lewat penyedia lokal |
| Kupon + landing page | P3 | Promo produk digital terukur | Landing page cepat tanpa page builder, kode kupon dengan masa berlaku dan kuota |
| Integrasi Lynk.id/produk digital | P2 | Jualan e-book/produk dari blog sendiri | Tombol beli/tautan produk per artikel, halaman katalog, pelacakan klik |
| Donasi | P3 | Dukungan pembaca setia | Halaman donasi dengan QRIS/tautan resmi, tanpa mengganggu artikel |

## Fase E — Platform

Prasyarat: inti stabil bertahun-tahun; hanya bila kebutuhan terbukti,
agar JuGoBlog tidak berubah jadi WordPress kedua.

| Fitur | Prioritas | Manfaat | Kriteria kasar |
| --- | --- | --- | --- |
| REST API lengkap + webhook | P2 | Otomatisasi publikasi dan integrasi masa depan | API berversi ber-token per scope, webhook artikel terbit/berubah dengan tanda tangan |
| Tema sebagai set template | P2 | Ganti tampilan tanpa ubah kode inti | Tema = folder template+CSS tervalidasi, pratinjau di staging, fallback aman |
| Multi-site satu binary | P3 | Satu binary melayani blog lain Junandia | Isolasi data per site, domain per site, admin terpisah |
| Import/export portabel | P2 | Tidak terkunci di CMS sendiri | Export Markdown/JSON + media, import kembali terbukti round-trip |
| PWA + offline baca | P3 | Pembaca mobile kembali lagi | Manifest, service worker cache artikel terakhir, installable |
| Admin PWA/mobile | P3 | Review dan terbitkan dari HP | Admin responsif penuh (AdminLTE) + PWA, notifikasi artikel terjadwal |
| Plugin terbatas berbasis webhook | P3 | Ekstensi tanpa risiko kode sembarangan | Plugin = layanan eksternal via webhook/API, izin terbatas, bisa dimatikan seketika |

## Yang sengaja tidak dikejar

Plugin/tema pihak ketiga, shortcode, pingback/trackback, page builder
bebas, dan marketplace — sama seperti keputusan spec MVP. JuGoBlog
menang karena ringan dan terkendali, bukan karena meniru semua fitur
WordPress.

## Cara roadmap ini dipakai

- Setiap fitur menjadi kartu Backlog di board Kanban JuGoBlog (sprint
  "Jangka Panjang") dengan fase dan prioritas di judul/catatan.
- Kartu hanya naik ke Siap Dikerjakan setelah prasyarat fasenya
  terpenuhi dan Nenden menyetujui urutannya.
- Selesai berarti terbukti di staging, di-review, dan tidak merusak
  kontrak URL/SEO.
