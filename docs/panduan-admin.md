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
tersimpan di folder uploads dan tersaji di `/uploads/...`.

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

## Kebiasaan aman

- Password admin unik dan kuat; jangan pakai ulang password layanan lain.
- Jangan bagikan token API di chat/dokumen; simpan di password manager.
- Staging selalu noindex; jangan jadikan staging tempat menulis konten live.
