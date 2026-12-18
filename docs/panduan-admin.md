# Panduan Admin JuGoBlog

Panel admin memakai AdminLTE dan berada di `/admin/`. Semua halaman admin
butuh login; sesi memakai cookie HttpOnly + SameSite dan form dilindungi
CSRF.

## Login

Buka `/admin/login`, masukkan username dan password admin/author. Percobaan
login gagal dibatasi (rate-limit per IP+username); setelah beberapa kali
gagal, tunggu 15 menit. Logout dari menu user di topbar.

## Dashboard

Dashboard menampilkan statistik artikel (total, terbit, draft, terjadwal),
jumlah kategori/tag/user, dan artikel terbaru. Dari sidebar: Dashboard,
Artikel, Kategori & Tag, dan tautan lihat situs.

## Mengelola artikel

- **Artikel → Tulis Artikel**: judul, slug (otomatis dari judul, bisa
  diubah, harus unik), isi HTML dengan toolbar editor dan hitung kata,
  ringkasan, kategori, tag (pisahkan koma), author, dan status.
- **Status**: `draft` (tidak tampil), `published` (tampil), `scheduled`
  (tampil sendiri saat waktu terbit tercapai, zona Asia/Jakarta).
- **Hapus** selalu meminta konfirmasi.
- Artikel terjadwal yang belum waktunya dan draft membalas 404 di publik,
  sama seperti slug yang tidak dikenal.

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
menghapus file original + WebP + thumbnail lokalnya dan melepas referensi
featured/OG image artikel yang memakainya. Media hasil impor yang file-nya
eksternal hanya baris datanya yang dihapus.

Setiap upload jpg/png otomatis dibuatkan turunan **WebP** (maks lebar
1600px, tanpa upscale) dan **thumbnail** WebP (maks lebar 400px) di folder
yang sama. Frontend menampilkan featured image lewat `<picture>`:
browser yang mendukung WebP memakai turunan WebP, sisanya memakai file
original. Keterbatasan jujur: encoder WebP yang dipakai murni Go dan
hanya lossless (VP8L), jadi untuk foto hasil WebP bisa lebih besar dari
JPEG aslinya — resize 1600px membantu, tetapi periksa ukuran file untuk
foto besar. GIF animasi disimpan apa adanya tanpa turunan agar animasinya
utuh; upload WebP lossy dari luar juga bisa tanpa thumbnail bila tidak
terdecode, originalnya tetap tersimpan dan tampil normal.

## Revisi artikel

Setiap update artikel lewat editor admin menyimpan snapshot keadaan
**sebelum** perubahan sebagai revisi (maks 20 terakhir per artikel,
lebih tua otomatis terhapus). Daftar revisi tampil di bawah form edit
(waktu, penulis, judul saat itu, status) dengan tombol **Lihat** dan
**Restore**. Restore menerapkan isi revisi pilihan dan menyimpan keadaan
saat ini sebagai revisi baru, jadi restore sendiri bisa dibatalkan.
Slug, tipe, author, tanggal terbit, dan tag tidak ikut berubah saat
restore. Artikel baru dan pembuatan lewat API tidak membuat revisi.

## SEO per artikel

Form artikel menyediakan meta title, meta description, frasa kunci fokus,
OG image, dan canonical URL. Semuanya ter-render di `<head>` halaman
artikel. Sitemap (`/sitemap.xml`), robots, ads.txt, dan RSS (`/feed/`)
dibangkitkan otomatis dari artikel terbit.

## Kategori, tag, author

Menu **Kategori & Tag**: tambah/hapus kategori dan tag. Author dipilih per
artikel di form; akun author dibuat operator (seed CLI) — panel admin saat
ini belum menyediakan CRUD user. Slug author menentukan URL arsip
`/author/{slug}/`, kategori `/kategori/{slug}/`, tag `/tag/{slug}/`.

## Token API

Token API awal ditampilkan sekali di halaman sukses installer. Token dipakai
pipeline publikasi otomatis lewat `POST /api/posts` (lihat [API](api.md)).
Yang tersimpan di database hanya hash SHA-256 token. Token baru dibuat
operator server dengan `API_TOKEN=... ./jugoblog -seed`; token lama dengan
nama yang sama tergantikan.

## Sistem: versi, update, refresh, reinstall

Menu **Sistem / Update** (hanya admin) berisi:

- **Versi & Update** — versi terpasang dan tombol Cek Update ke
  GitHub Releases. Bila ada versi baru, catatan rilis dan tautannya
  tampil di sini; pemasangan update tetap manual oleh operator server.
  Repo public, token tidak wajib; `GITHUB_TOKEN` opsional untuk rate limit.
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

## Kebiasaan aman

- Password admin unik dan kuat; jangan pakai ulang password layanan lain.
- Jangan bagikan token API di chat/dokumen; simpan di password manager.
- Staging selalu noindex; jangan jadikan staging tempat menulis konten live.
