# Migrasi WordPress → JuGoBlog

Tujuan migrasi: semua URL, konten, dan sinyal SEO situs tetap sama
persis setelah pindah platform. Situs WordPress sumber tidak diubah
selama proses ini; importer hanya membaca.

## Importer

`cmd/import-wordpress` membaca database WordPress secara **read-only** dan
menulis ke database JuGoBlog tujuan:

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

## Checklist sebelum go-live

- [ ] Paritas konten dan URL terbukti dari sitemap WordPress, bukan sampel acak.
- [ ] Tidak ada `noindex` yang ikut ke vhost publik; canonical menunjuk
      domain publik.
- [ ] Kode iklan + `ads.txt` (bila dipakai) sama persis dengan situs lama.
- [ ] Admin, editor, upload, dan jadwal terbukti di environment uji.
- [ ] Backup WordPress dan JuGoBlog dibuat **dan** restore-nya teruji.
- [ ] Uji beban ringan lolos, `/healthz` hijau.
- [ ] Rencana rollback disiapkan: WordPress lama tetap utuh selama
      percobaan, sehingga arah reverse proxy bisa dikembalikan ke
      WordPress bila ada masalah.
- [ ] Jendela cutover dipilih di jam trafik rendah.
