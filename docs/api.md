# API Publikasi JuGoBlog

Dua permukaan API ber-token: endpoint publikasi lama `POST /api/posts`
untuk pipeline otomatis, dan REST API v1 (`/api/v1/posts`,
`/api/v1/categories`, `/api/v1/tags`) untuk baca/tulis dengan token
ber-scope, plus webhook keluar bertanda tangan HMAC. Token dan webhook
dikelola di admin > API / Webhook.

## Endpoint

```
POST /api/posts
Authorization: Bearer <token API>
Content-Type: application/json
```

Token didapat dari halaman sukses installer (ditampilkan sekali) atau
dibuat operator lewat `API_TOKEN=... ./jugoblog -seed`. Database hanya
menyimpan hash SHA-256 token.

## Request

| Field | Wajib | Keterangan |
|---|---|---|
| `title` | ya | Judul artikel |
| `content` | ya | Isi artikel HTML bersih |
| `slug` | tidak | Kosong = dibuat dari judul |
| `excerpt` | tidak | Ringkasan |
| `type` | tidak | `post` (default) atau `page` |
| `status` | tidak | `draft` (default), `pending`, `approved`, `scheduled`, `published` |
| `published_at` | untuk scheduled | RFC3339 atau `YYYY-MM-DD HH:MM` WIB |
| `featured_image_id` | tidak | ID media featured image (milik sendiri untuk author; wajib ada agar lolos checklist pra-terbit) |
| `author_slug` | tidak | Slug author (hanya token admin/editor); kosong = pemilik token |
| `category_slug` | tidak | Slug kategori yang sudah ada |
| `tags` | tidak | Array nama tag; dibuat bila belum ada |
| `meta_title`, `meta_description`, `focus_keyword`, `canonical_url` | tidak | Field SEO |
| `language` | tidak | `id` (default, path biasa) atau `en` (prefix `/en/`) |
| `translation_of_id` | tidak | ID artikel pasangan bahasa lain yang ditautkan sebagai terjemahan |
| `series_slug` | tidak | Slug seri artikel bahasa yang sama (seri harus sudah ada); `""` pada update = lepas dari seri, field absen = tidak diubah |
| `series_order` | tidak | Nomor bagian dalam seri; `0`/absen = bagian berikutnya di akhir seri |

Contoh:

```bash
curl -X POST https://blog.example.com/api/posts \
  -H "Authorization: Bearer $JUGOBLOG_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Judul Artikel",
    "content": "<p>Isi artikel.</p>",
    "status": "scheduled",
    "published_at": "2026-12-19 06:00",
    "category_slug": "umum",
    "author_slug": "admin",
    "tags": ["contoh"],
    "meta_description": "Ringkasan untuk mesin pencari."
  }'
```

## Response

Sukses `201 Created`:

```json
{"id": 123, "slug": "judul-artikel", "status": "scheduled",
 "language": "id", "url": "https://blog.example.com/judul-artikel/"}
```

Error selalu JSON `{"error": "..."}`:

| Status | Arti |
|---|---|
| 401 | Token kosong/salah |
| 400 | Body bukan JSON valid |
| 422 | Field wajib kosong, `published_at` tidak valid, author/kategori tidak dikenal, slug bentrok, atau checklist pra-terbit SEO belum lolos |

Batas ukuran body 2 MB. Artikel `scheduled` belum tampil publik sebelum
`published_at` tercapai; `draft`/`pending`/`approved` tidak tampil publik
sampai dijadwalkan/diterbitkan editor/admin.

## REST API v1 dan webhook

Token dibuat di admin **API / Webhook** dengan scope `posts:read`, `posts:write`, `posts:delete` (token tampil sekali, bisa dicabut seketika). Endpoint: `GET /api/v1/posts`, `GET /api/v1/posts/{slug}`, `POST /api/v1/posts`, `PUT /api/v1/posts/{id}`, `DELETE /api/v1/posts/{id}`, `GET /api/v1/categories`, `GET /api/v1/tags`, `GET /api/v1/series` (opsional `?lang=id|en`) dengan `Authorization: Bearer TOKEN`. Webhook `post.published`/`post.updated`/`post.deleted` dikirim JSON dengan header `X-JuGoBlog-Signature: sha256=HMAC` dan retry maks 5x; webhook yang dimatikan berhenti seketika termasuk antreannya. Plugin eksternal hanya lewat API/webhook berizin terbatas ini.

RBAC token sama dengan web UI/MCP: token terikat user pemiliknya. Token author hanya bisa membuat/mengubah/menghapus artikel miliknya sendiri dan artikelnya hanya boleh `draft`/`pending` (menunggu review; permintaan `approved`/`published`/`scheduled`/`page`/`author_slug` dipaksa draft/post/dirinya); mengubah atau menghapus artikel user lain ditolak `403`. Token editor/admin mengelola konten semua user dan boleh approve/publish serta menentukan `author_slug`. Transisi ke `approved`/`scheduled`/`published` untuk artikel yang belum terbit wajib lolos checklist pra-terbit SEO (tanpa cek berstatus gagal di SEO checker; halaman dikecualikan, artikel yang sudah terbit tidak diblokir retroaktif) — gagal dibalas `422` menyebut item yang harus diperbaiki. `canonical_url` hanya boleh `http`/`https` atau path relatif.

## MCP untuk agent AI

Selain REST, JuGoBlog menyediakan server MCP (tools artikel, komentar, media, dll) lewat `POST /mcp` dan stdio `jugoblog mcp` dengan token ber-scope yang sama. Panduan lengkap: [MCP](mcp.md).
