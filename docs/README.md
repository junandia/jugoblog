# Dokumentasi JuGoBlog

**Bahasa Indonesia** | [English](en/README.md)

JuGoBlog adalah CMS bikinan Junandia dari Golang. Dokumentasi ini
bahasa Indonesia dan hanya menjelaskan perilaku yang benar-benar ada
di kode (versi saat ini v1.1.0).

| Dokumen | Isi |
|---|---|
| [Instalasi](instalasi.md) | Syarat, wizard `/install/`, install manual env/CLI, Docker, Nginx+HTTPS, update, reset, troubleshooting |
| [Panduan Admin](panduan-admin.md) | Login + 2FA, dashboard, artikel/editor/SEO checker, media library, redirect, monitoring, audit log, sistem/upgrade |
| [MCP](mcp.md) | Server MCP untuk agent AI: tools artikel/komentar/media, token ber-scope + RBAC, HTTP `/mcp` + stdio `jugoblog mcp` |
| [API](api.md) | Endpoint publikasi + REST API v1 ber-token, webhook, contoh curl, format request/response, error |
| [Migrasi WordPress](migrasi-wordpress.md) | Importer read-only dan cek paritas URL/konten |
| [Monitoring & Alert](monitoring.md) | Monitoring internal, alert webhook, health check, mode noindex |
| [Catatan Rilis v1.1.0](catatan-rilis-v1.1.0.md) | Yang baru di v1.1.0 dan cara install singkat |
| [Arsitektur](arsitektur.md) | MVC, struktur folder, database/migration, config, keamanan, backup/restore |

Mulai dari nol: baca [Instalasi](instalasi.md). Mengelola situs yang sudah
jalan: [Panduan Admin](panduan-admin.md).

## Baca offline (HTML)

Versi HTML statis dokumentasi ID+EN ada di folder `docs/html/`:
buka `docs/html/index.html` langsung di browser dari file lokal
(`file://`), tanpa server, CDN, atau font eksternal. Setelah
mengubah Markdown, generate ulang dengan:

```bash
python3 scripts/build-docs-html.py
```
