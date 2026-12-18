# Migrasi WordPress → JuGoBlog

Tujuan migrasi: semua URL, konten, dan sinyal SEO junandia.my.id tetap sama
persis setelah pindah platform. Blog live WordPress tidak diubah selama
proses ini; importer hanya membaca.

## Importer

`cmd/import-wordpress` membaca database WordPress secara **read-only** dan
menulis ke database JuGoBlog staging:

- artikel dan halaman terbit, kategori, tag (slug dipertahankan persis),
  author (slug dari nicename WordPress);
- featured image URL + alt text dari metadata attachment;
- field SEO Yoast: meta description, frasa kunci, SEO title.

Konfigurasi lewat environment: `WP_DB_HOST`, `WP_DB_PORT`, `WP_DB_NAME`,
`WP_DB_USER`, `WP_DB_PASSWORD` untuk sumber WordPress, dan `DB_*` untuk
tujuan JuGoBlog. Importer idempotent: dijalankan dua kali tidak menggandakan
data. File gambar fisik saat ini masih dilayani dari URL uploads WordPress;
metadata-nya yang pindah.

## Cek paritas

`cmd/parity-check` membandingkan WordPress vs JuGoBlog: jumlah artikel,
halaman, kategori, tag, dan sampel URL lama (status 200, judul, meta,
gambar). URL yang berubah ditangani redirect 301 lewat tabel `redirects`.
Paritas dinyatakan lolos hanya bila angka cocok dan sampel URL membuka
konten yang sama — bukan sekadar importer selesai tanpa error.

Hasil staging 17 Desember 2026: 83 artikel + 7 halaman, 10 kategori,
191 tag, paritas persis, sampel 10/10 URL lama 200.

## Rollback

Rencana lengkap ada di [Rencana Rollback Migrasi](rencana-rollback-migrasi.md).
Prinsipnya: WordPress tetap utuh dan jalan selama percobaan, rollback adalah
mengembalikan arah Nginx ke WordPress dalam hitungan menit.

## Checklist sebelum live

- [ ] AdSense selesai dan keputusan final; kode iklan + `ads.txt` sama
      persis terbukti tampil di staging.
- [ ] Paritas konten dan URL terbukti dari sitemap WordPress, bukan sampel acak.
- [ ] Tidak ada `noindex` yang ikut ke vhost live; canonical menunjuk domain live.
- [ ] Admin, editor, upload, dan jadwal terbukti di staging.
- [ ] Backup WordPress dan JuGoBlog dibuat **dan** restore-nya teruji.
- [ ] Uji beban ringan lolos, `/healthz` hijau.
- [ ] Jendela cutover disepakati di jam trafik rendah; cron publish otomatis
      dimatikan sementara.
- [ ] Keputusan eksplisit pemilik situs. Tanpa itu, tidak ada cutover.
