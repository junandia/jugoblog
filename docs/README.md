# Dokumentasi JuGoBlog

JuGoBlog adalah CMS blog Golang pengganti WordPress jangka panjang untuk
junandia.my.id. Dokumentasi ini bahasa Indonesia dan hanya menjelaskan
perilaku yang benar-benar ada di kode.

| Dokumen | Isi |
|---|---|
| [Instalasi](instalasi.md) | Syarat, wizard `/install/`, install manual env/CLI, Docker, Nginx+HTTPS, update, reset, troubleshooting |
| [Panduan Admin](panduan-admin.md) | Login, dashboard AdminLTE, artikel/editor/upload/SEO/jadwal, kategori/tag/author, token API |
| [API](api.md) | Endpoint publikasi ber-token, contoh curl, format request/response, error |
| [Migrasi WordPress](migrasi-wordpress.md) | Importer, cek paritas, rollback, checklist sebelum live |
| [Arsitektur](arsitektur.md) | MVC, struktur folder, database/migration, config, keamanan, backup/restore |
| [Roadmap Jangka Panjang](roadmap-jangka-panjang.md) | Fase pengembangan setelah MVP |
| [Rencana Rollback Migrasi](rencana-rollback-migrasi.md) | Dokumen keputusan cutover live |

Mulai dari nol: baca [Instalasi](instalasi.md). Mengelola situs yang sudah
jalan: [Panduan Admin](panduan-admin.md).
