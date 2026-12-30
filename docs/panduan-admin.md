# Panduan Admin JuGoBlog

Panel admin memakai AdminLTE dan berada di `/admin/`. Semua halaman admin
butuh login; sesi memakai cookie HttpOnly + SameSite dan form dilindungi
CSRF.

## Login

Buka `/admin/login`, masukkan username dan password admin/author. Percobaan
login gagal dibatasi (rate-limit per IP+username); setelah beberapa kali
gagal, tunggu 15 menit. Logout dari menu user di topbar.

Bila akun mengaktifkan 2FA (lihat Profil & Keamanan), setelah password
benar login lanjut ke halaman kode: masukkan kode 6 digit dari aplikasi
authenticator atau satu kode pemulihan. Sesi admin baru dibuat setelah
kode benar; kode salah maksimal 5 kali lalu harus login ulang dari awal.

## Dashboard

Dashboard menampilkan statistik artikel (total, terbit, draft, terjadwal,
menunggu review, disetujui),
jumlah kategori/tag/user, dan artikel terbaru. Dari sidebar: Dashboard,
Artikel, Media Library, Kategori & Tag, Pengguna & Role, Redirect Manager,
Monitoring / Alert, Audit Log, Sistem / Update, Profil & Keamanan, dan
tautan lihat situs (sebagian menu khusus admin/editor; lihat matriks role
di bagian Pengguna & Role).

## Mengelola artikel

- **Artikel → Tulis Artikel**: judul, slug (otomatis dari judul, bisa
  diubah, unik per bahasa), isi HTML dengan toolbar editor dan hitung kata,
  ringkasan, kategori, tag (pisahkan koma), author, dan status.
- **Bahasa & pasangan terjemahan**: tiap artikel berbahasa Indonesia
  (path biasa) atau English (prefix `/en/`). Di form artikel pilih
  **Bahasa** dan **Pasangan Terjemahan** (artikel bahasa lain yang
  merupakan terjemahannya). Pasangan yang sama-sama terbit tampil
  sebagai pengalih ID|EN di header dan `hreflang` id/en/x-default;
  artikel tanpa pasangan tidak mengklaim hreflang. Slug boleh sama
  antar bahasa. Daftar artikel bisa difilter Semua/ID/EN. Arsip,
  pencarian, artikel terkait, dan saran internal link hanya memuat
  artikel bahasa yang sama. Contoh pasangan bawaan fresh install:
  "Halo dari JuGoBlog" ⇄ "Hello from JuGoBlog".
- **Terjemahkan otomatis (auto-translate)**: tombol ikon bahasa di
  daftar artikel, atau tombol "Terjemahkan otomatis ke EN/ID" di
  editor, membuat **draft** pasangan bahasa lain dari artikel itu.
  Hasilnya tidak pernah langsung publish — kamu diarahkan ke editor
  draft untuk review/perbaiki dulu, baru publish manual. Judul,
  excerpt, meta title/description, focus keyword, dan isi HTML
  diterjemahkan (hanya text node; tag, link, gambar, dan atribut
  dipertahankan; blok `code`/`pre`/`script` tidak diterjemahkan).
  Slug draft dibuat dari judul terjemahan (unik per bahasa); kategori,
  author, featured image, dan tag disalin. Bila pasangan bahasa tujuan
  sudah ada, aksi ditolak dengan pesan jelas (tidak menimpa). Bila
  provider gagal/kuota habis, tidak ada draft setengah jadi. Batas
  10 kali per jam per user; setiap aksi tercatat di audit log.
  Provider diatur di **Sistem → Pengaturan Terjemahan**:
  - **MyMemory (default)**: gratis tanpa API key, kuota harian
    terbatas — anonim lebih kecil, mengisi email menaikkan kuota.
    Artikel panjang bisa menghabiskan kuota harian; tunggu besok
    atau ganti provider.
  - **LibreTranslate**: server self-host milikmu; isi endpoint-nya
    (mis. `http://localhost:5000`).
  - **DeepL / Google Cloud Translation**: API resmi, isi API key-nya.
    Key tersimpan tidak pernah ditampilkan ulang; field kosong saat
    menyimpan = tidak diubah; ada tombol hapus key.
  Env override (menang atas settings): `TRANSLATE_PROVIDER`
  (`mymemory`/`libretranslate`/`deepl`/`google`), `LIBRETRANSLATE_URL`,
  `DEEPL_API_KEY`, `GOOGLE_TRANSLATE_API_KEY`, `MYMEMORY_EMAIL`.
- **Status**: `draft` (Draft), `pending` (Menunggu Review), `approved`
  (Disetujui), `scheduled` (Terjadwal, tampil sendiri saat waktu terbit
  tercapai, zona Asia/Jakarta), `published` (Terbit). Lihat bagian
  **Workflow editorial** di bawah.
- **Hapus** selalu meminta konfirmasi.
- Artikel draft/menunggu review/disetujui dan terjadwal yang belum
  waktunya membalas 404 di publik, sama seperti slug yang tidak dikenal;
  ketiganya juga tidak masuk sitemap, RSS, pencarian, maupun cache halaman.

## Workflow editorial & kalender konten

Alur multi-author: author menulis **Draft** lalu **Kirim untuk Review**
(status **Menunggu Review**); editor/admin **Setujui** (status
**Disetujui**) atau **Minta Revisi** (kembali Draft); dari Disetujui
editor/admin menjadwalkan (**Terjadwal**) atau menerbitkan (**Terbit**)
lewat pilihan status Publikasi. Author hanya bisa Draft/Menunggu Review
di semua jalur (form admin, API, MCP) — permintaan
Disetujui/Terjadwal/Terbit dari author dipaksa Draft, jadi author tidak
bisa melewati review. Editor/admin boleh semua status, termasuk
menerbitkan langsung artikelnya sendiri. Tombol aksi ada di panel
**Workflow Editorial** di bawah editor artikel dan bekerja atas artikel
yang sudah tersimpan (simpan dulu perubahanmu).

Panel yang sama memuat **penugasan reviewer** (editor/admin menugaskan
user aktif editor/admin sebagai reviewer) dan **komentar internal** per
artikel untuk diskusi author pemilik artikel dengan editor/admin.
Komentar internal tidak pernah tampil di situs/API publik. Semua transisi
(kirim review, setujui, minta revisi, jadwalkan, terbitkan), penugasan
reviewer, dan komentar internal tercatat di Audit Log.

**Checklist pra-terbit wajib**: transisi ke Disetujui/Terjadwal/Terbit
untuk artikel yang belum terbit menjalankan SEO Checker; satu saja cek
berstatus **gagal** (merah, mis. frasa kunci kosong, meta di luar
120-160, di bawah 300 kata, tanpa H2, tanpa featured image, tanpa
internal link, alt gambar isi kosong) menolak transisi dengan pesan
menyebut item yang gagal dan status artikel tidak berubah. Cek **saran**
(kuning: FAQ, tautan keluar, 300-799 kata, dll.) tidak memblokir.
Artikel yang sudah Terbit dan tetap Terbit tidak diblokir retroaktif;
halaman statis (type page) dikecualikan dari standar SEO artikel.
Gerbang yang sama berlaku di form admin, API, MCP, dan restore revisi;
impor portabel/WordPress oleh admin (migrasi konten lama) tidak
melewatinya.

**Kalender Editorial** (`/admin/calendar`, menu sidebar): tampilan
bulanan artikel Menunggu Review/Disetujui/Terjadwal/Terbit yang punya
tanggal (tanggal Menunggu Review/Disetujui adalah tanggal rencana
terbit dari field tanggal di editor), dikelompokkan per tanggal dengan
badge status/kategori/author, bisa difilter kategori dan author
(`?month=YYYY-MM&category=&author=`). Author hanya melihat artikelnya
sendiri; editor/admin melihat semua.

## Blok tutorial di editor

Di bawah toolbar HTML ada baris **Blok Tutorial**: tombol **Kode**,
**Info**, **Peringatan**, **Bahaya**, **Tips**, **Langkah**, **Tabel**,
**Checklist**, **CTA**, dan **YouTube**. Klik tombol untuk menyisipkan
template siap edit di posisi kursor (teks yang sedang diblok dipakai
sebagai isi awal bila cocok), lalu edit teksnya langsung di editor.
Tombol **Pratinjau Blok** menampilkan hasil render isi artikel, dan
pemilih tema di sebelahnya mengganti pratinjau antara tema
Berita/Minimal/Gelap/Majalah. Semua blok konsisten di keempat tema
dan responsif di mobile; artikel lama tanpa blok tidak berubah.

- **Kode**: label bahasa + tombol **Salin** + syntax highlight
  self-host (tanpa CDN). Isi kode selalu teks biasa — `<script>` di
  dalam blok kode tampil sebagai teks, tidak pernah berjalan.
- **Callout** Info/Peringatan/Bahaya/Tips dan **Langkah** bernomor
  untuk urutan pengerjaan.
- **Tabel** responsif (geser horizontal di layar sempit) dan
  **Checklist** yang bisa dicentang pembaca (centang awal dari
  penulis lewat atribut `checked`; tidak tersimpan ke server).
- **CTA**: tombol ajakan; URL hanya boleh `http`/`https` atau path
  internal — skema lain (`javascript:`, `data:`, `//host-lain`)
  dibuang sanitizer.
- **YouTube lite**: tempel URL/ID video (ID harus 11 karakter).
  Pengunjung melihat thumbnail dulu; iframe `youtube-nocookie` baru
  dibuat setelah thumbnail diklik, tanpa autoplay. Embed YouTube
  lama berbentuk iframe otomatis menjadi bentuk lite ini; embed
  selain YouTube/Vimeo ditolak.

Markup blok memakai class `jb-*` yang lolos sanitizer allowlist;
class lain, atribut `data-*` bebas, script, dan event handler tetap
dibuang saat simpan maupun render.

## Featured image & upload

Di form artikel, upload gambar featured (tipe dan ukuran divalidasi server)
dan isi **alt text**-nya — alt penting untuk SEO dan aksesibilitas. Gambar
tersimpan di folder uploads dan tersaji di `/uploads/...`. Selain upload
baru, featured image bisa dipilih dari **Media Library** lewat picker
thumbnail di form artikel (pilihan "Tanpa featured" melepas gambar);
upload baru menang atas pilihan picker.

## Media Library

Menu **Media Library** (`/admin/media`) menampilkan semua gambar
(thumbnail, nama, ukuran KB, dimensi, alt, tanggal), upload gambar baru,
edit alt text inline, dan hapus dengan konfirmasi. Menghapus media ikut
menghapus file original + WebP + thumbnail + semua varian lokalnya dan melepas referensi
featured/OG image artikel yang memakainya. Media hasil impor yang file-nya
eksternal hanya baris datanya yang dihapus.

Setiap upload jpg/png/webp otomatis dibuatkan turunan di folder yang
sama: **WebP utama** (maks lebar 1600px, tanpa upscale), **varian
responsif 320/640/960/1280px** (hanya yang lebih kecil dari lebar
asli), dan **thumbnail**. Kompresi cerdas per gambar: encoder WebP
lossy q80 (VP8) selalu jadi kandidat, lossless (VP8L) ikut jadi
kandidat untuk PNG/GIF/WebP/alpha, lalu yang terkecil dipakai dan
formatnya dicatat (`webp-lossy`/`webp-lossless`). Pada foto nyata
1920×1280, varian 1280 lossy q80 berukuran 220 KB (PSNR 36,2 dB)
vs JPEG q82 251 KB dan lossless 1.426 KB — jadi foto tidak lagi
membengkak seperti era lossless-saja. Setiap hasil encode
diverifikasi decode-ulang sebelum diterima.

Frontend memakai varian itu lewat `srcset`/`sizes` yang benar per
konteks (kartu, hero, featured, dan gambar isi artikel yang berasal
dari media library ikut diperkaya otomatis), lengkap dengan
`width`/`height` anti-CLS. Gambar LCP (hero beranda dan featured
artikel) di-preload dengan `fetchpriority="high"`; sisanya
`loading="lazy"`. Media lama tanpa varian tetap tampil lewat
WebP/original seperti sebelumnya.

Media lama bisa dibuatkan variannya lewat tombol **Regenerasi
Varian Media Lama** di halaman ini (atau tombol per item): satu
klik memproses maks 200 media yang boleh Anda akses (author hanya
miliknya, admin/editor semua), file original tidak diubah, proses
aman diulang, dan sesudahnya tampil **laporan penghematan**
(original vs WebP utama vs varian kartu 640px, per media dan
total). Media eksternal hasil impor dilewati dengan keterangan.
GIF animasi disimpan apa adanya tanpa turunan agar animasinya utuh.

## Revisi artikel

Setiap update artikel lewat editor admin menyimpan snapshot keadaan
**sebelum** perubahan sebagai revisi (maks 20 terakhir per artikel,
lebih tua otomatis terhapus). Daftar revisi tampil di bawah form edit
(waktu, penulis, judul saat itu, status) dengan tombol **Lihat** dan
**Restore**. Restore menerapkan isi revisi pilihan dan menyimpan keadaan
saat ini sebagai revisi baru, jadi restore sendiri bisa dibatalkan.
Slug, tipe, author, tanggal terbit, dan tag tidak ikut berubah saat
restore. Artikel baru dan pembuatan lewat API tidak membuat revisi.

## Daftar isi, pencarian, artikel terkait (otomatis)

Tidak ada pengaturan manual: artikel dengan minimal 3 heading
**H2/H3** otomatis menampilkan kotak **Daftar Isi** di atas isi
artikel (klik melompat halus ke heading; H3 menjorok). Pakai
heading yang jelas supaya daftar isinya enak dibaca. Pencarian
pengunjung (`/cari/`) mencari judul, ringkasan, dan isi artikel
terbit urut relevansi — kata sangat pendek (1–2 huruf) tetap bisa
dicari. Blok **Artikel Terkait** di bawah artikel dipilih otomatis
dari kategori/tag yang sama dan kemiripan judul (maks 4), jadi
mengisi kategori + tag yang tepat membuat rekomendasi lebih nyambung.

## SEO per artikel

Form artikel menyediakan meta title, meta description, frasa kunci fokus,
OG image, dan canonical URL. Semuanya ter-render di `<head>` halaman
artikel. Sitemap (`/sitemap.xml`), sitemap Google News
(`/sitemap-news.xml`, artikel 2 hari terakhir), robots, ads.txt, RSS
utama (`/feed/`), dan RSS per kategori/tag/author
(`/kategori/{slug}/feed/` dst.) dibangkitkan otomatis dari artikel
terbit — tidak ada isian tambahan.

Panel **SEO Checker** di sisi editor memberi skor 0-100 yang berubah
live saat mengetik, mengikuti standar artikel Junandia: frasa kunci di
judul/slug/meta/awal konten, panjang judul SEO (30-60 karakter), meta
description 120-160 karakter, jumlah kata 800-1000, heading H2/H3 rapi,
bagian FAQ bila cocok, alt text gambar, featured image, minimal 2
internal link, tautan keluar, slug pendek, dan keterbacaan sederhana
(rata-rata panjang kalimat/paragraf). Tiap cek berstatus lolos, saran
perbaikan, atau perlu diperbaiki. Skor tidak memblokir simpan
Draft/Menunggu Review, tetapi cek berstatus gagal memblokir transisi ke
Disetujui/Terjadwal/Terbit (checklist pra-terbit, lihat bagian Workflow
editorial). Di bawahnya ada **Saran Internal Link**:
artikel terbit lain yang relevan (kategori/tag sama, judul/frasa kunci
mirip) lengkap dengan alasan relevansinya; klik **Sisipkan** untuk
menautkannya di posisi kursor konten (teks terblok dipakai sebagai
anchor), atau **Salin URL** untuk menempel manual. Artikel sendiri dan
draft tidak pernah disarankan.

Structured data JSON-LD juga otomatis, tanpa isian tambahan: artikel
mendapat `BlogPosting` + breadcrumb (judul, deskripsi, featured image,
tanggal terbit/ubah, author, kategori, tag), beranda `WebSite` +
pencarian, halaman dan arsip sesuai jenisnya. `FAQPage` hanya muncul
bila isi artikel memang berpola tanya-jawab jelas — minimal dua
heading (H2/H3) berakhiran tanda tanya yang masing-masing diikuti
paragraf jawaban, atau section berjudul FAQ/Tanya Jawab dengan
pasangan serupa. Sitemap gambar di `/sitemap-images.xml` memuat
featured image dan gambar di dalam konten artikel terbit; isi alt
text gambar supaya ikut terbawa sebagai title/caption.

## Kategori, tag, author

Menu **Kategori & Tag** (admin/editor): tambah/hapus kategori dan tag.
Author dipilih per artikel di form; akun pengguna dikelola di menu
**Pengguna & Role** (khusus admin, lihat bagian berikutnya). Slug author
menentukan URL arsip `/author/{slug}/`, kategori `/kategori/{slug}/`, tag
`/tag/{slug}/`.

## Seri artikel / jalur belajar

Menu **Seri Artikel** (admin/editor): buat seri tutorial berurutan
(judul, slug, bahasa, deskripsi). Tetapkan artikel ke seri dari form
artikel (kolom **Seri Artikel** + **Nomor Bagian**; kosong/0 = bagian
berikutnya di akhir seri). Satu artikel maksimal satu seri dan boleh
tanpa seri; bahasa seri harus sama dengan bahasa artikel. Author boleh
menetapkan seri yang sudah ada ke artikelnya sendiri, tetapi membuat
seri baru khusus admin/editor.

Pembaca melihat kotak seri di artikel (daftar bagian, posisi
"Bagian X dari Y", tautan bagian sebelumnya/berikutnya) dan arsip seri
`/seri/{slug}/` (Inggris: `/en/series/{slug}/`) yang urut nomor bagian.
Bagian draft/belum terbit tidak tampil di kotak maupun arsip sampai
terbit. Urutan bagian bisa diatur massal di halaman edit seri. Arsip
kategori menampilkan tautan seri yang punya artikel terbit di kategori
itu, dan arsip seri masuk sitemap. Menghapus seri tidak menghapus
artikelnya; artikel menjadi tanpa seri.

## Kotak author & profil author (E-E-A-T)

Setiap artikel menampilkan **kotak author** di bawah isi: foto/avatar
(dari Media Library; tanpa foto tampil lingkaran inisial nama), bio,
keahlian/topik, tautan website/sosial, artikel lain dari author yang
sama, dan tautan ke halaman author. Halaman author
`/author/{slug}/` (Inggris: `/en/author/{slug}/`) menampilkan profil
yang sama secara kaya plus daftar artikelnya, dengan schema
`ProfilePage` + `Person` (`sameAs` hanya berisi tautan https yang
benar-benar diisi, `knowsAbout` dari keahlian). **Email author tidak
pernah ditampilkan publik** maupun masuk schema.

Profil author diisi di dua tempat:

- **Pengguna & Role** (admin): form tambah/edit pengguna, bagian
  **Profil Author Publik** — avatar (pilih dari Media Library), bio
  Indonesia + Inggris (Inggris kosong memakai bio Indonesia),
  keahlian pisah koma per bahasa, dan tautan Website/LinkedIn/
  GitHub/Instagram/X/YouTube.
- **Profil & Keamanan** (semua role): bagian **Profil Author
  Publik** untuk profil sendiri, termasuk nama tampil. Author hanya
  bisa mengubah profilnya sendiri dan avatar dari media miliknya;
  role, email, dan status aktif hanya bisa diubah admin.

Semua field opsional: kosong berarti tidak ditampilkan, dan profil
yang benar-benar kosong tetap rapi (inisial + nama + daftar artikel,
tanpa `sameAs` karangan). Tautan wajib `https://`; tautan `http://`
atau bentuk lain ditolak saat simpan. Perubahan profil langsung
menginvalidasi cache halaman publik. Halaman author masuk sitemap
hanya untuk bahasa yang authornya punya artikel terbit.

## Pengguna & Role

Menu **Pengguna & Role** (`/admin/users`, hanya admin) berisi daftar semua
pengguna — username, nama tampil, email, role, status aktif/nonaktif,
status 2FA, jumlah artikel, dan terakhir login — plus form **Tambah
Pengguna** (username, nama, email, role, password minimal 10 karakter).
Klik **Edit** untuk mengubah nama/email/profil author publik/role/status aktif, **reset
password** (semua sesi user itu langsung dihapus), atau **hapus pengguna**.
Username dan slug tidak bisa diubah agar URL author tetap stabil. Password
disimpan sebagai hash bcrypt dan tidak pernah ditampilkan lagi.

Pengaman yang ditegakkan server:

- Akun sendiri tidak bisa dihapus, diturunkan role-nya, atau dinonaktifkan.
- Admin aktif terakhir tidak bisa dihapus, diturunkan role-nya, atau
  dinonaktifkan — angkat admin lain dulu.
- Menghapus user yang masih punya artikel wajib memilih pengguna penerima
  pengalihan artikel; artikel tidak ikut terhapus. Revisi, media, dan
  audit log user yang dihapus menjadi anonim.
- User **nonaktif** tidak bisa login dan sesi lamanya langsung tidak
  berlaku (sesi dihapus saat dinonaktifkan).
- Semua aksi tambah/edit/reset password/hapus pengguna masuk Audit Log.

Matriks izin per role (ditegakkan server-side, bukan hanya menu
disembunyikan):

| Kemampuan | Admin | Editor | Author |
|---|---|---|---|
| Dashboard & daftar artikel | semua artikel | semua artikel | hanya artikel sendiri |
| Buat/edit/hapus artikel | semua, boleh approve/publish & jadwal | semua, boleh approve/publish & jadwal | hanya milik sendiri, Draft/Menunggu Review saja |
| Auto-translate & revisi | semua artikel | semua artikel | hanya artikel sendiri |
| Media Library | semua media | semua media | hanya upload sendiri |
| Kategori & tag | ya | ya | tidak (tag yang sudah ada boleh dipilih) |
| Redirect Manager | ya | tidak | tidak |
| Monitoring / Alert | ya | tidak | tidak |
| Sistem / Update / Terjemahan | ya | tidak | tidak |
| Pengguna & Role | ya | tidak | tidak |
| Audit Log | ya | tidak | tidak |
| Profil & 2FA sendiri | ya | ya | ya |
| Profil author publik | semua user | sendiri | sendiri (avatar media sendiri) |

Author yang mencoba membuka menu atau artikel/media di luar haknya
mendapat **403**, dan status disetujui/publish/jadwal yang dipaksakan
lewat form/API/MCP tetap disimpan sebagai draft atas nama dirinya
sendiri; author boleh mengirim artikelnya ke Menunggu Review.

## Redirect Manager

Menu **Redirect Manager** (`/admin/redirects`): daftar, tambah, edit, dan
hapus redirect URL lama. Path sumber wajib diawali `/` (contoh
`/slug-lama/`), tujuan boleh path internal atau URL `https://` penuh, status
**301** (permanen, untuk slug yang pindah) atau **302** (sementara).
Sistem menolak otomatis: loop (A → B → A), sumber yang konflik dengan slug
artikel/halaman/kategori/tag/author yang sudah ada, sumber duplikat, dan
path sistem (`/admin`, `/install`, `/api`, dll). Kolom **Hit** dan
**Terakhir diakses** menunjukkan redirect mana yang masih dipakai pengunjung
atau mesin pencari — yang hit-nya terus naik jangan dihapus. Redirect aktif
langsung bekerja tanpa restart, dan halaman publik ter-cache dibuang
otomatis setiap redirect berubah.

Cache halaman publik berjalan otomatis (homepage/artikel/arsip untuk
pengunjung anonim, ETag + header siap CDN) dan di-invalidasi sendiri setiap
artikel/kategori/tag/media/settings berubah; tidak ada tombol yang perlu
ditekan admin.

## Token API

Token API awal ditampilkan sekali di halaman sukses installer. Token dipakai
pipeline publikasi otomatis lewat `POST /api/posts` (lihat [API](api.md)).
Yang tersimpan di database hanya hash SHA-256 token. Token baru dibuat
operator server dengan `API_TOKEN=... ./jugoblog -seed`; token lama dengan
nama yang sama tergantikan. Token ber-scope untuk REST API v1, MCP, dan
webhook keluar dikelola di menu **API / Webhook** (buat, cabut, atur
scope + pemilik); lihat [API](api.md) bagian REST API v1.

## Sistem: versi, update, refresh, reinstall

Menu **Sistem / Update** (hanya admin) berisi:

- **Versi & Update** — versi terpasang dan tombol Cek Update ke
  GitHub Releases. Bila ada versi baru, catatan rilis, tautannya, dan
  form **Upgrade ke vX** tampil di sini: centang konfirmasi + password
  admin ulang, lalu JuGoBlog mengunduh asset resmi, memverifikasi
  sha256, backup database + binary lama, memasang binary baru, dan
  restart sendiri; gagal sehat = rollback otomatis ke versi lama.
  Platform selain linux/amd64 dan windows/amd64 tidak didukung upgrade
  satu klik (update manual oleh operator). Repo public, token tidak
  wajib; `GITHUB_TOKEN` opsional untuk rate limit. Detail dan
  keterbatasan Windows/service manager ada di dokumentasi instalasi
  bagian Update versi.
- **Perbaiki / Refresh Instalasi** — menjalankan ulang migration dan
  memastikan kategori/settings dasar lengkap. Artikel dan user tidak
  dihapus; aman diulang, misalnya setelah update versi.
- **Reinstall Bersih (Reset Situs)** — mengembalikan situs ke wizard
  instalasi dari nol. Wajib backup database otomatis dulu (tersimpan
  di `data/backups/` server; bila backup gagal reinstall dibatalkan),
  wajib ketik `REINSTALL` dan memasukkan ulang password admin.
  Setelahnya sesi admin berakhir dan `/install/` terbuka kembali.
  Installer sendiri tidak perlu dihapus manual: ia ter-embed di binary
  dan terkunci otomatis setelah terinstall.

- **Backup object storage** — status konfigurasi backup otomatis
  terenkripsi ke S3/R2, tombol **Backup Sekarang**, dan restore
  1 klik (ketik `RESTORE` + password admin). Env `BACKUP_S3_*` dan
  `BACKUP_ENCRYPTION_KEY` diisi operator di server, bukan dari admin;
  tanpa konfigurasi itu panel menampilkan status belum terkonfigurasi.
  Detail: [Arsitektur](arsitektur.md).

## Profil & Keamanan: 2FA

Menu **Profil & Keamanan** (`/admin/profile`) menampilkan akun saya dan
status **autentikasi dua faktor (2FA)**:

- **Mulai Aktifkan 2FA** menampilkan QR + secret manual untuk aplikasi
  authenticator (Google Authenticator, Authy, dll). 2FA **belum aktif**
  sampai kode 6 digit pertama terverifikasi; secret penyiapan kedaluwarsa
  dalam 10 menit dan bisa dibatalkan.
- Setelah aktif, **10 kode pemulihan** ditampilkan **sekali** — simpan di
  pengelola password/catatan kertas. Tiap kode hanya bisa dipakai sekali
  untuk login bila HP hilang. Yang tersimpan di database hanya hash-nya,
  jadi kode tidak bisa dilihat lagi setelah halaman ditutup.
- **Buat Ulang Kode Pemulihan** dan **Matikan 2FA** sama-sama wajib
  password + kode 2FA/pemulihan saat ini. Kode TOTP yang sudah dipakai
  tidak bisa dipakai ulang (anti-replay); tunggu kode berikutnya.
- 2FA bersifat per akun dan opsional; akun lain tidak terpengaruh.

## Audit Log

Menu **Audit Log** (`/admin/audit`, hanya admin) mencatat siapa melakukan
apa: login sukses/gagal, login 2FA, logout, artikel dibuat/diubah/
diterbitkan/dihapus, restore revisi, media upload/hapus/edit alt,
kategori/tag dibuat/dihapus, redirect dibuat/diubah/dihapus, perubahan keamanan akun (2FA aktif/mati,
regenerasi kode pemulihan), cek update, upgrade satu klik
(mulai/sukses/gagal/rollback), dan refresh instalasi. Tabel bisa
difilter per aksi dan dicari berdasarkan username/objek/detail, 50 baris
per halaman. Password, secret 2FA, dan kode pemulihan tidak pernah masuk
audit log. Catatan jujur: **reinstall bersih** menghapus seluruh database
termasuk audit log, jadi kejadian itu dicatat di log server (beserta nama
file backup), bukan di tabel audit.

## Monitoring & Alert

Menu **Monitoring / Alert** (`/admin/monitoring`, hanya admin) menampilkan
status database, versi, uptime, error rate 1 jam/24 jam, latensi
rata-rata/p95 perkiraan, dan request 5xx terakhir. Di halaman yang sama
admin mengatur **alert webhook** (POST JSON ke URL pilihan sendiri, secret
header opsional yang tidak pernah ditampilkan ulang, ambang default 5 error
5xx dalam 5 menit, cooldown anti-spam, tombol Tes Alert) dan toggle
**noindex** untuk mode staging. Environment staging selalu memaksa noindex
apa pun toggle itu. Bila proses aplikasi mati total, alert internal tidak
bisa terkirim — pasang monitor eksternal yang memukul `/healthz` untuk
deteksi down. Detail lengkap: [Monitoring & Alert](monitoring.md).

## Kebiasaan aman

- Password admin unik dan kuat; jangan pakai ulang password layanan lain.
- Aktifkan 2FA untuk akun admin dan simpan kode pemulihannya di tempat aman.
- Jangan bagikan token API di chat/dokumen; simpan di password manager.
- Environment uji (staging) selalu noindex; jangan jadikan tempat
  menulis konten situs publik.

## Komentar dan anti-spam

Artikel menerima komentar dan balasan satu tingkat. Menu **Komentar** untuk moderasi (setujui/tahan/spam/sampah/hapus), mengaktifkan/mematikan komentar, dan memilih moderasi sebelum terbit. Anti-spam lokal memakai honeypot, batas 5 komentar per 10 menit per alamat IP (IP disimpan sebagai hash), dan skor heuristik tautan/kata spam; skor tinggi masuk Spam. Email komentator tidak ditampilkan publik.

## Analytics internal dan A/B test

Menu **Analytics / A-B** menampilkan pageview dan pengunjung unik agregat 30 hari serta halaman teratas. Tidak ada cookie tracking dan IP mentah tidak disimpan: pengunjung di-hash dengan garam harian, bot dikecualikan. A/B test judul/thumbnail membagi pengunjung 50/50 secara deterministik tanpa cookie, mencatat tampil/klik per varian, dan pemenang yang dipilih admin diterapkan sebagai judul artikel.

## Audit kualitas konten & internal link

Menu **Audit Konten** (`/admin/content-audit`, admin/editor; author ditolak karena laporan memuat artikel semua penulis — author melihat skor artikelnya sendiri lewat SEO checker di editor) memindai **semua artikel terbit** dan memberi skor kualitas 0-100 per artikel. Yang diperiksa: jumlah kata terlalu sedikit (target 800-1000; di bawah 300 tergolong konten tipis), tanpa featured image, tanpa meta description (excerpt kosong juga = perlu diperbaiki; excerpt ada = saran), tanpa bagian FAQ, tanpa/kurang internal link (target minimal 2), alt gambar isi/featured image kosong, judul duplikat persis, meta title/description duplikat, focus keyword kembar antarartikel (per bahasa; keyword kosong tidak dihitung), artikel yatim (tidak ada artikel terbit lain yang menaut ke artikel itu), artikel basi yang tidak diperbarui lebih dari 6 bulan (dari `updated_at` apa adanya), serta judul/isi yang mirip artikel lain (kemiripan token judul >= 70% atau rangkaian 5 kata isi >= 50%; judul persis sama dilaporkan sebagai duplikat, bukan kemiripan).

Ringkasan se-situs menampilkan total artikel, skor rata-rata, jumlah bermasalah/sehat, rincian per bahasa, dan jumlah artikel terdampak per jenis masalah. Artikel Indonesia dan Inggris dinilai terpisah: internal link, artikel yatim, duplikat (termasuk focus keyword), dan kemiripan hanya dihitung **dalam bahasa yang sama** — tautan lintas bahasa tidak dihitung. Daftar artikel bisa difilter per bahasa/jenis masalah/kategori/author/pencarian judul-slug (kombinasi sekaligus) dan disortir (skor terburuk dulu adalah bawaan; ada juga sortir paling lama diperbarui), tiap baris berisi daftar masalah, penanda **Terakhir diperbarui** dari `updated_at` (artikel basi ditandai merah), focus keyword, serta tautan **Edit**/**Lihat**, dan ringkasan bisa diekspor **CSV/JSON** mengikuti filter aktif (CSV ikut memuat focus keyword dan tanggal terakhir diperbarui).

Untuk artikel yatim atau yang tautan keluarnya kurang dari 2, baris audit menampilkan **saran tautan relevan** (kategori sama, tag bersama, kemiripan judul; hanya artikel terbit berbahasa sama yang belum tertaut) dengan tombol **Sisip** 1 klik. Tautan ditambahkan sebagai paragraf **Baca juga:** di akhir artikel (sisip berikutnya masuk paragraf yang sama, tidak menggandakan paragraf/tautan yang sudah ada), konten lain tidak diubah, isi tetap melewati sanitizer, dan revisi keadaan sebelum perubahan tersimpan dulu sehingga bisa dipulihkan dari editor. Untuk artikel yatim tombolnya menyisipkan tautan masuk dari artikel sumber relevan yang dipilih. Sisip hanya bisa dilakukan admin/editor (author ditolak) dan selalu meminta konfirmasi lewat klik tombol itu sendiri — tidak ada tautan yang ditambahkan otomatis. Skor hanya saran perbaikan dan tidak pernah memblokir simpan/terbit; draft dan halaman (type page) tidak diaudit.

## Monitor broken link & log 404

Menu **Monitor Link & 404** (`/admin/link-monitor`, admin/editor; author ditolak) menampilkan dua daftar: broken link di artikel terbit dan log 404 publik teratas. Log 404 teragregasi per host+path (jumlah hit, referrer terakhir tanpa query, pertama/terakhir terlihat) dan **tidak menyimpan IP mentah**; probe bot seperti `/.env` dan `/wp-login.php` tidak dicatat. Dari baris log 404, admin membuat **redirect 301 satu klik** ke tujuan yang disarankan dari kemiripan slug (bisa diubah sebelum disimpan), lalu log ditandai selesai; editor dapat mengabaikan/menandai selesai tetapi tidak membuat redirect (sama seperti Redirect Manager yang khusus admin).

Pemindaian broken link berjalan **otomatis mingguan** dan bisa dimulai manual dengan tombol **Pindai Broken Link Sekarang**. Semua tautan `<a href>` artikel terbit diperiksa: tautan internal dicocokkan dengan path yang benar-benar dikenal aplikasi (artikel/halaman terbit, arsip, form, produk, media, redirect yang sudah ada), tautan eksternal diperiksa HEAD/GET dengan penjaga SSRF (hanya IP publik, port 80/443, maks 300 URL eksternal unik per pindai). Hanya HTTP 404/410 yang disebut **rusak**; timeout, 401/403/429, 5xx, dan kegagalan DNS/TLS dicatat **tidak dapat dipastikan** supaya false-positive tidak dilaporkan sebagai rusak. Tautan yang kembali sehat otomatis ditandai selesai pada pindai berikutnya.

Tiap broken link bisa **diperbaiki satu klik**: href di artikel diganti ke tujuan saran (bisa diubah), revisi sebelum perubahan tersimpan, atau — khusus admin dan link internal — dibuatkan redirect 301 dari path yang rusak. Baris juga bisa diabaikan (tidak ditampilkan di daftar terbuka dan tidak ditimpa pindai berikutnya), ditandai selesai, atau dibuka lagi. Log selesai/diabaikan yang lebih tua dari 180 hari dibersihkan otomatis.

## Wawasan pencarian pembaca

Menu **Wawasan Pencarian** (`/admin/search-insights`, admin/editor; author ditolak) mencatat kata kunci yang dicari pembaca di pencarian situs (`/cari/` dan `/en/cari/`), teragregasi per kata kunci ternormalisasi + bahasa + host beserta jumlah hasilnya: berapa kali dicari, berapa kali hasilnya kosong, hasil terakhir, rata-rata hasil, dan pertama/terakhir dicari. **IP mentah dan user agent tidak disimpan.** Pencarian bot/crawler dan pengguna yang sedang login (admin/editor/author) tidak dicatat supaya laporan tidak kotor oleh pencarian uji sendiri; hanya halaman pertama pencarian yang dihitung (paginasi bukan pencarian baru), refresh kata kunci yang sama dari pengunjung yang sama dalam semenit dihitung sekali, dan kata kunci mirip email/URL/token/nomor panjang (HP/OTP/nomor akun) serta query terlalu panjang dibuang sebelum dicatat.

Halaman ini menampilkan ringkasan, daftar **Pencarian Hasil Kosong — Celah Konten** (yang dicari pembaca tapi belum ada artikelnya), dan **Kata Kunci Teratas**, dengan filter bahasa (semua/Indonesia/English) dan periode terakhir dicari (7/30/90 hari/semua). Tombol **Buat Draft dari Kata Kunci** membuat draft artikel satu klik: judul awal dari kata kunci, bahasa mengikuti kata kunci, author adalah pengguna yang sedang login, slug unik anti duplikat, dan langsung membuka editor; klik berikutnya membuka draft yang sama, bukan membuat duplikat.

Pencatatan bisa **dimatikan** kapan pun dari halaman yang sama (data lama tetap tampil). **Retensi** default 90 hari (bisa diatur 7–730 hari): kata kunci yang terakhir dicari lewat retensi dihapus otomatis berkala, atau langsung lewat tombol **Purge Lewat Retensi Sekarang**; tiap baris bisa dihapus sendiri, dan **Hapus Semua Data** mengosongkan seluruh laporan.

## Tautan afiliasi + disclosure otomatis

> **Peringatan mode pemulihan AdSense:** fitur ini **DEFAULT MATI TOTAL** dan harus tetap mati selama situs dalam pemulihan/peninjauan AdSense. Menampilkan tautan afiliasi pada masa itu berisiko memperburuk penilaian konten dan menunda pemulihan. Bila ragu, biarkan mati.

Menu **Tautan Afiliasi** (`/admin/affiliate`) mengelola shortlink `/go/{slug}/` ke URL tujuan afiliasi. Peran: **admin mengelola** (tambah/edit/hapus tautan, aktif/nonaktif per tautan, menyalakan/mematikan fitur, ekspor CSV, cek URL tujuan manual), **editor melihat daftar dan menyisipkan** tautan dari panel Tautan Afiliasi di editor artikel, **author ditolak** (403, picker tidak tampil).

Selama fitur **mati** (keadaan awal, tanpa setting apa pun): `/go/{slug}/` menjawab **404** (tidak redirect, aturan Redirect Manager tidak bisa menghidupkannya), blok disclosure **tidak tampil**, dan anchor `/go/...` di isi artikel **tidak ditampilkan sebagai tautan** (hanya teksnya; isi tersimpan tidak diubah). Daftar tautan boleh disiapkan admin selama mati — tidak ada tautan afiliasi yang tampil publik. Menyalakan fitur hanya bisa admin secara manual dengan **konfirmasi eksplisit**: mencentang pernyataan pemulihan AdSense **dan** mengetik teks konfirmasi persis yang ditampilkan; tanpa keduanya server menolak dan fitur tetap mati. Mematikan kembali berlaku seketika.

Saat fitur **menyala**: shortlink tautan aktif redirect **302** (bukan 301, tujuan bisa diubah/dimatikan kapan pun) ke URL tujuan yang wajib **https** ber-host publik — skema `http`/`javascript:`/`data:`, URL berkredensial, dan host lokal/privat ditolak saat simpan. Klik dicatat **teragregasi per tautan per hari** (Asia/Jakarta) **tanpa IP mentah/user agent**; klik bot dan pengguna login tidak dihitung, refresh berulang dari pengunjung yang sama dalam semenit dihitung sekali. Artikel yang memuat tautan afiliasi aktif otomatis mendapat `rel="sponsored nofollow noopener"` pada anchor-nya dan **blok disclosure dwibahasa** di atas isi artikel (Indonesia/Inggris mengikuti bahasa artikel). Tautan nonaktif atau slug tidak dikenal tetap 404 dan tidak tampil sebagai tautan di artikel.

URL tujuan ikut **dipindai monitor broken link** (mingguan + tombol Cek URL Tujuan Sekarang) dengan pemeriksa anti-SSRF yang sama: hanya 404/410 yang disebut rusak, sisanya tidak dapat dipastikan; status cek terakhir tampil di daftar afiliasi dan ringkasan pindai. Anchor `/go/...` di artikel yang tidak aktif (fitur mati/tautan nonaktif/slug asing) dilaporkan monitor sebagai tautan bermasalah. **Ekspor CSV** (khusus admin) berisi slug, shortlink, label, URL tujuan, status aktif, klik total/hari ini, status cek terakhir, dan catatan.

## IndexNow

Menu **IndexNow** (`/admin/indexnow`, khusus admin) mengirim ping otomatis ke mesin pencari peserta IndexNow — Bing, Yandex, Seznam, Naver, Yep, dan peserta lain lewat endpoint bersama `api.indexnow.org` — setiap kali artikel/halaman **terbit, berubah, diturunkan dari terbit, atau dihapus**, supaya perubahan lebih cepat diketahui mesin pencari tersebut. **Google tidak mendukung IndexNow**: ping ini tidak mempercepat indeks Google, dan untuk Google tetap gunakan sitemap + Search Console.

Klik **Buat Kunci & Aktifkan** untuk membuat kunci acak sendiri (tidak perlu daftar ke layanan mana pun). Kunci tersimpan di pengaturan situs dan disajikan persis di `/{kunci}.txt` di root situs sebagai bukti kepemilikan host; halaman IndexNow menampilkan kunci dan tautan file kuncinya untuk verifikasi pemilik (karena itu menu ini khusus admin). **Rotasi Kunci** mengganti kunci lama seketika. IndexNow bisa **dinonaktifkan** kapan pun dari halaman yang sama; antrean yang sudah ada tidak dikirim selama nonaktif.

URL yang diping adalah URL kanonis dwibahasa (`/{slug}/` dan `/en/{slug}/` dari `SITE_URL`). Draft, menunggu review, dan disetujui-belum-terbit **tidak pernah diping**; artikel terjadwal diping pada jam terbitnya (bila dibatalkan/dihapus sebelum terbit, antreannya dibatalkan tanpa ping). Mengganti slug/bahasa artikel terbit meming URL lama sebagai terhapus plus URL baru; menurunkan dari terbit atau menghapus artikel terbit meming URL-nya sekali sebagai terhapus. Semua jalur tulis ikut: editor admin, workflow editorial, API, dan MCP.

Pengiriman berjalan lewat antrean database (perubahan beruntun pada URL yang sama ter-deduplikasi) yang dikirim worker tiap menit sebagai batch, atau langsung lewat tombol **Kirim Antrean Sekarang**. Kegagalan jaringan/429/5xx dicoba ulang terbatas (maks 5 percobaan, jeda 1/5/15/60 menit); penolakan permanen 400/403/422 dicatat gagal tanpa retry. Halaman IndexNow menampilkan antrean menunggu (URL, aksi, percobaan, jadwal kirim, error terakhir) dan **log hasil per URL** (waktu, terkirim/gagal, status HTTP, detail ringkas — kunci tidak pernah ikut tertulis; log disimpan 90 hari).

Di mode **staging/noindex IndexNow mati total**: tidak mengantre, tidak mengirim, dan file kunci menjawab 404, apa pun pengaturan adminnya. Hal yang sama berlaku bila kunci belum dibuat, IndexNow dinonaktifkan, atau `SITE_URL` masih host lokal (localhost). Endpoint pengiriman default resmi; env `INDEXNOW_ENDPOINT` hanya untuk test/mock lokal.

## Gambar OG otomatis

Artikel/halaman yang **tidak punya OG image manual dan tidak punya featured image** otomatis mendapat gambar fallback untuk dibagikan ke Facebook/X/WhatsApp: PNG **1280×720** navy-teal berisi badge kategori, judul besar (wrap otomatis, judul sangat panjang dipotong rapi dengan elipsis), dan nama situs, tanpa wajah. Gambar ini dipakai sebagai `og:image`, `twitter:image`, dan gambar JSON-LD BlogPosting, disajikan di `/og/{slug}.png` (artikel Inggris di `/en/og/{slug}.png`) **hanya untuk artikel terbit** — draft/belum terbit menjawab 404 sehingga judul draft tidak bocor.

Prioritasnya tegas: **OG manual > featured manual > gambar otomatis**. Di editor artikel, kartu **Gambar OG Otomatis** menampilkan pratinjau langsung mengikuti judul/kategori/bahasa yang sedang diketik (termasuk draft sebelum terbit; pratinjau wajib login dan tidak di-cache), status mana yang sedang aktif, dan picker **OG manual** dari media library untuk menimpa fallback kapan pun (pilih "Tanpa OG manual" untuk kembali ke featured/otomatis). Generator ini **fallback saja, bukan pengganti gambar utama** (mis. desain Canva) — untuk artikel penting tetap pasang featured/OG manual.

Hasil gambar deterministik (judul/kategori/nama situs sama = byte sama) dengan ETag dan URL berversi hash (`?v=...`): mengubah judul atau kategori otomatis mengganti URL gambar sehingga cache lama terinvalidasi, dan URL berversi yang cocok boleh di-cache immutable. Font yang dipakai Go Bold/Regular ter-embed dari `golang.org/x/image` (BSD-3-Clause, lihat `THIRD-PARTY-NOTICES.md`); emoji/aksara di luar Latin dibuang dari gambar, huruf Indonesia tampil normal.

## Newsletter dan share terjadwal

Form newsletter di footer memakai double opt-in: pelanggan baru berstatus pending sampai mengklik tautan konfirmasi email, dan bisa berhenti lewat tautan unsubscribe. Menu **Newsletter / Share** mengatur SMTP (atau env `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM`), campaign terjadwal termasuk ringkasan 10 artikel terbaru, dan share media sosial terjadwal lewat webhook milikmu (`SOCIAL_WEBHOOK_URL`, `SOCIAL_WEBHOOK_SECRET`). Tanpa SMTP/webhook, pengiriman berstatus failed dengan alasan jelas — tidak diklaim terkirim. JuGoBlog tidak mendaftarkan akun provider atas namamu.

## Tema dan multi-site

Menu **Tema / Multi-site**: pilih tema bawaan (berita, minimal, gelap, majalah) dan warna aksen tanpa mengubah kode inti; perubahan langsung terapan di frontend (cache dibersihkan otomatis), pratinjau tema hanya untuk admin login lewat tautan pratinjau.

Menu **Editor CSS & HTML** (khusus admin, ala WordPress Customizer): **CSS Tambahan** diterapkan setelah CSS tema (maksimal 50 KB; `@import`, `url()` eksternal, `expression()`, dan `javascript:` ditolak demi keamanan), plus **HTML kustom** setelah header, sebelum footer, dan sebelum `</body>` dengan placeholder `{{site_title}}`, `{{site_description}}`, `{{year}}`, `{{lang}}`, `{{home_url}}`. HTML disanitasi allowlist yang sama dengan isi artikel — script dan event handler tidak lolos. Ada pratinjau tanpa simpan, reset ke bawaan, riwayat 5 versi CSS sebelumnya, dan semua perubahan masuk audit log. Multi-site: arahkan host tambahan ke binary yang sama, daftarkan host beserta judul/tema sendiri, lalu tugaskan artikel ke situs itu — situs tambahan hanya menampilkan artikel yang ditugaskan, situs utama menampilkan semua.

## Membership, paywall, kupon

Halaman landing `/membership` untuk daftar/masuk member dan berlangganan paket. Menu **Membership** mengatur paket, kupon diskon, paywall per artikel (paragraf gratis untuk non-member), order, dan member. Pembayaran memakai tautan gateway milikmu (template `{order}`/`{amount}`) dengan callback webhook bertanda tangan HMAC, atau ditandai lunas manual oleh admin; tanpa pengaturan pembayaran order tetap pending dan tidak diklaim lunas.

## Import/export portabel dan PWA

Menu **Import / Export** mengunduh JSON portabel (artikel, halaman, kategori, tag; tanpa password/token/secret) dan mengimpornya kembali dengan upsert slug+bahasa sehingga round-trip tidak menggandakan. Frontend adalah PWA: bisa di-install, artikel yang sudah dibuka bisa dibaca offline, admin/API tidak pernah di-cache service worker.

## Produk digital dan donasi

Menu **Produk / Donasi**: tambah produk dengan tautan beli milikmu sendiri (mis. Lynk.id), katalog tampil di `/produk`, klik tombol beli tercatat sebelum redirect. Halaman `/donasi` memakai tautan donasi resmi dan/atau gambar QRIS yang kamu atur. JuGoBlog tidak membuat akun Lynk/produk/QRIS atas namamu.

## Form kontak dan form builder

Menu **Formulir / Kontak** (khusus admin, karena kiriman berisi data pribadi pengirim). Form kontak bawaan tampil di `/kontak/` (Inggris `/en/contact/`, tautan Kontak/Contact ada di header dan footer) dengan field nama, email, subjek, pesan; judul, deskripsi, field, dan pesan terima kasihnya bisa diubah, formnya bisa dinonaktifkan tetapi tidak bisa dihapus. Form buatan sendiri tampil di `/form/{slug}/`: buat form, lalu atur field-nya di halaman edit (tipe teks, email, telepon, URL, angka, tanggal, textarea, pilihan select/radio dengan opsi satu per baris, dan checkbox persetujuan; wajib/tidak, placeholder, teks bantuan, urutan). Semua nilai divalidasi ulang di server sesuai tipe field.

Setiap kiriman tersimpan sebagai salinan di **Kiriman Formulir** (saring per form/status, tandai dibaca, hapus per kiriman, balas via email) dan diteruskan ke email admin lewat SMTP yang sama dengan newsletter, dengan Reply-To email pengirim. Email tujuan per form bisa diatur sendiri; kosong berarti memakai email tujuan umum di pengaturan formulir, lalu email from SMTP. Bila SMTP belum diatur, kiriman tetap tersimpan dan status emailnya dicatat jujur di inbox — tidak diklaim terkirim. Setelah terkirim pengunjung melihat halaman terima kasih dengan pesan yang kamu atur.

Anti-spam bawaan selalu aktif: honeypot tersembunyi dan batas 5 kiriman per 10 menit per jaringan (IP hanya disimpan sebagai hash). Captcha Cloudflare Turnstile bersifat opsional: hanya aktif bila kamu mengaktifkannya dan mengisi site key + secret key milikmu sendiri di pengaturan formulir; tanpa itu tidak ada layanan eksternal yang dimuat. Retensi kiriman (default 180 hari) menghapus kiriman lama otomatis berkala dan bisa dijalankan manual dari inbox.
