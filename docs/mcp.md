# MCP (Model Context Protocol) untuk Agent AI

JuGoBlog menyediakan server **MCP** resmi agar agent AI bisa mengelola
blog: membuat/mengedit/menerbitkan/menjadwalkan artikel, mengelola
komentar, media, kategori/tag, redirect, membaca analytics, dan
ringkasan newsletter. Protokol JSON-RPC 2.0 versi `2025-06-18`
(negosiasi juga menerima `2024-11-05`, `2025-03-26`, `2025-11-25`).

## Token + scope + RBAC

Buat token di admin **API / MCP / Webhook**:

1. Pilih **pemilik token** (user JuGoBlog). Agent mengikuti RBAC user
   itu: author hanya artikel/media sendiri dan hanya draft/pending
   (menunggu review), editor
   mengelola konten semua user + komentar/analytics, admin penuh
   (termasuk redirect/newsletter).
2. Pilih **scope** seminimal mungkin. Token tampil sekali; server hanya
   menyimpan hash SHA-256 dan token bisa dicabut seketika.

| Scope | Tool |
|---|---|
| `site:read` | `site_info`, resource `jugoblog://site` |
| `posts:read` | `posts_list`, `posts_search`, `posts_get`, `categories_list`, `tags_list`, `series_list` |
| `posts:write` | `posts_create`, `posts_update`, `posts_publish`, `posts_schedule`, `posts_unpublish` |
| `posts:delete` | `posts_delete` (destruktif) |
| `taxonomy:write` | `categories_create`, `tags_create`, `series_create` |
| `media:read/write/delete` | `media_list`, `media_upload`, `media_update_alt`, `media_delete` |
| `comments:read/write/delete` | `comments_list`, `comments_moderate`, `comments_reply`, `comments_delete` |
| `analytics:read` | `analytics_summary` |
| `redirects:read/write/delete` | `redirects_list`, `redirects_create`, `redirects_delete` |
| `newsletter:read` | `newsletter_summary` (email tersamar) |

Preset: read-only = `site:read, posts:read, media:read`; penulis agent
tambah `posts:write, media:write`; moderator tambah
`comments:read, comments:write`. Token read-only tidak bisa menulis,
apa pun role pemiliknya. Isi HTML artikel disanitasi allowlist yang
sama dengan editor (script/iframe/event handler dibuang). Semua
`tools/call` tercatat di audit log (`mcp.<tool>`) tanpa isi argumen
atau token. Rate limit 120 request/menit dan 60 aksi tulis/menit
per token.

## Transport 1: Streamable HTTP (`POST /mcp`)

Endpoint stateless di situs JuGoBlog; autentikasi Bearer token.
`GET`/`DELETE` dijawab 405 (tidak ada stream server→client).

```bash
curl -X POST https://blog.example.com/mcp \
  -H "Authorization: Bearer $JUGOBLOG_TOKEN" \
  -H "Content-Type: application/json" \
  -H "MCP-Protocol-Version: 2025-06-18" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"agent-saya","version":"1.0"}}}'
```

Contoh config generik untuk klien MCP yang mendukung HTTP:

```json
{
  "mcpServers": {
    "jugoblog": {
      "url": "https://blog.example.com/mcp",
      "headers": { "Authorization": "Bearer ${JUGOBLOG_TOKEN}" }
    }
  }
}
```

## Transport 2: stdio (`jugoblog mcp`)

Untuk klien MCP lokal (desktop/IDE/agent CLI) yang menjalankan server
sebagai subprocess. Mode proxy — binary lokal meneruskan ke situs,
tanpa akses database:

```json
{
  "mcpServers": {
    "jugoblog": {
      "command": "jugoblog",
      "args": ["mcp"],
      "env": {
        "JUGOBLOG_URL": "https://blog.example.com",
        "JUGOBLOG_TOKEN": "jgb_..."
      }
    }
  }
}
```

Ganti `jgb_...` dengan token dari admin; jangan commit token ke repo.
Tanpa `JUGOBLOG_URL`, `jugoblog mcp` berjalan mode langsung ke
database dari config/env instalasi (untuk server yang sama), tetap
wajib `JUGOBLOG_TOKEN` (atau `API_TOKEN`). Stdout khusus protokol;
log ke stderr.

## Tools, resources, prompts

Tools (29): `site_info`; artikel `posts_list/search/get/create/
update/publish/schedule/unpublish/delete` (termasuk `series_slug` +
`series_order` untuk seri artikel); taksonomi
`categories_list/create`, `tags_list/create`, `series_list/create`; media
`media_list/upload` (base64 jpg/png/webp/gif maks 5 MB, WebP +
thumbnail otomatis), `media_update_alt/delete`; komentar
`comments_list/moderate/reply/delete`; `analytics_summary`;
`redirects_list/create/delete`; `newsletter_summary`. Tool hapus
ditandai `annotations.destructiveHint=true`; tool baca
`readOnlyHint=true`. Hasil tool berisi `content` teks JSON +
`structuredContent`.

Resources: `jugoblog://site`, `jugoblog://posts/latest`,
`jugoblog://posts/{id}`, `jugoblog://comments/{status}`,
`jugoblog://guide/writing` (panduan menulis untuk agent).
Prompts: `tulis_artikel` (topik, kategori, bahasa),
`moderasi_komentar`, `ringkasan_blog` (hari).

Alur menulis yang disarankan: `site_info` → `categories_list` →
`posts_create` status `draft` → `posts_get` periksa →
`posts_publish`/`posts_schedule`. Status workflow: `draft`, `pending`
(menunggu review), `approved` (disetujui), `scheduled`, `published`;
token author hanya boleh `draft`/`pending` (permintaan
approved/scheduled/published dipaksa draft). Transisi ke
approved/scheduled/published untuk artikel belum terbit wajib lolos
checklist pra-terbit SEO (tanpa cek berstatus gagal; halaman
dikecualikan) — tool mengembalikan error menyebut item yang gagal. Artikel dwibahasa: `language=en`
untuk versi Inggris (`/en/`), tautkan pasangan dengan
`translation_of_id`.
