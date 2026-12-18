# JuGoBlog v1.0.0

Rilis pertama **JuGoBlog** — CMS bikinan Junandia dari Golang. Satu binary,
database MariaDB/MySQL, tanpa PHP. Frontend dibangun sendiri seperti situs
berita, admin memakai AdminLTE.

## Fitur utama

- **Installer wizard** di `/install/`: isi koneksi database dan akun admin,
  selesai; installer terkunci otomatis setelah terpasang.
- **Frontend berita**: homepage, artikel, kategori, tag, halaman, pencarian,
  RSS, sitemap, robots.txt, slot iklan AdSense siap pakai.
- **Admin AdminLTE**: dashboard, CRUD artikel/halaman/kategori/tag/media,
  menu, pengaturan situs, pengguna.
- **Media library + WebP otomatis** saat upload gambar, plus **revisi
  artikel** yang bisa dilihat dan dipulihkan.
- **Keamanan admin**: login dengan **2FA TOTP** (opsional per akun) dan
  **audit log** aktivitas penting.
- **SEO**: structured data JSON-LD dan **sitemap gambar**.
- **Pencarian full-text**, **artikel terkait**, dan **daftar isi (TOC)
  otomatis** dari heading artikel.
- **Cek update + upgrade satu klik** dari menu Sistem: unduh asset resmi
  release ini, verifikasi sha256, backup binary lama, restart, dan rollback
  otomatis bila binary baru gagal sehat.
- **Importer WordPress** untuk memindahkan konten dari situs WordPress lama.
- **API token** untuk akses programatik ke konten.

## Cara install singkat

1. Siapkan database MariaDB/MySQL kosong dan user-nya.
2. Unduh binary sesuai sistem operasi dari asset release ini
   (`jugoblog-linux-amd64` atau `jugoblog-windows-amd64.exe`), lalu
   verifikasi dengan `checksums.txt` (`sha256sum -c checksums.txt`).
3. Jalankan binary-nya, misalnya `./jugoblog-linux-amd64`.
4. Buka `http://localhost:8080/install/` di browser, ikuti wizard:
   koneksi database → akun admin → selesai.

Panduan lengkap ada di `docs/instalasi.md` di repo ini.

## Asset dan checksum

| Asset | Ukuran | SHA256 |
| --- | --- | --- |
| `jugoblog-linux-amd64` | 11.907.224 byte | `4846243083763aef4a5395ccb2b2b0fea5f6d5e57b576e72809c15b95c6b8dfb` |
| `jugoblog-windows-amd64.exe` | 12.363.776 byte | `0aad2cadf488f6689c95ebd099886df8fc8a99ced307b5f2d8e928712ef55c74` |
| `checksums.txt` | 180 byte | — (berisi checksum kedua binary di atas) |

Binary dibangun dengan Go 1.23, `CGO_ENABLED=0`, `-trimpath`, dan versi
1.0.0 ditanam lewat ldflags (`./jugoblog-linux-amd64 -version` → `1.0.0`).

## Upgrade dari 0.1.0

Instalasi 0.1.0 bisa naik ke 1.0.0 langsung dari admin: menu **Sistem** →
**Cek Update** → **Upgrade ke v1.0.0**, masukkan ulang password admin.
Binary lama dibackup dan rollback otomatis berjalan bila versi baru gagal
sehat. Data dan konfigurasi tidak diubah; migration database baru (media/
revisi, 2FA/audit, full-text) berjalan otomatis saat start. Tetap disarankan
backup database dulu sebelum upgrade. Upgrade manual juga bisa: ganti file
binary dengan asset release ini lalu restart.

## Lisensi

JuGoBlog dilisensikan di bawah **MIT License** (Copyright © 2026 Junandia,
lihat `LICENSE`). Komponen pihak ketiga (AdminLTE, Bootstrap, jQuery, Font
Awesome, dependensi Go, dan lain-lain) tetap memakai lisensi masing-masing;
atribusi lengkapnya ada di `THIRD-PARTY-NOTICES.md`.

---

Catatan: situs staging pengembang (noindex) bukan bagian dari rilis ini.
