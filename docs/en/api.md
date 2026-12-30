[Bahasa Indonesia](../api.md) | **English**

# JuGoBlog Publishing API

Two token-authenticated API surfaces: the legacy publishing endpoint
`POST /api/posts` for automated pipelines, and REST API v1
(`/api/v1/posts`, `/api/v1/categories`, `/api/v1/tags`) for scoped
read/write access, plus HMAC-signed outgoing webhooks. Tokens and
webhooks are managed under admin > API / Webhook.

## Endpoint

```
POST /api/posts
Authorization: Bearer <API token>
Content-Type: application/json
```

You get the token from the installer's success page (shown once), or
the operator creates one with `API_TOKEN=... ./jugoblog -seed`. The
database only stores the token's SHA-256 hash.

## Request

| Field | Required | Description |
|---|---|---|
| `title` | yes | Article title |
| `content` | yes | Clean HTML article body |
| `slug` | no | Empty = generated from the title |
| `excerpt` | no | Summary |
| `type` | no | `post` (default) or `page` |
| `status` | no | `draft` (default), `scheduled`, `published` |
| `published_at` | for scheduled | RFC3339, or `YYYY-MM-DD HH:MM` in WIB (Asia/Jakarta) |
| `author_slug` | no | Author slug (admin/editor tokens only); empty = the token owner |
| `category_slug` | no | Slug of an existing category |
| `tags` | no | Array of tag names; created if they do not exist yet |
| `meta_title`, `meta_description`, `focus_keyword`, `canonical_url` | no | SEO fields |
| `language` | no | `id` (Indonesian, the default) or `en` (English) |
| `translation_of_id` | no | ID of the article this one is the translation of — pairs the two language versions |
| `series_slug` | no | Slug of an existing article series in the same language; `""` on update removes the article from its series, absent leaves it unchanged |
| `series_order` | no | Part number within the series; `0`/absent appends as the next part |

### Bilingual publishing

Indonesian and English articles are separate posts paired together.
The Indonesian version keeps the root URL (`/{slug}/`); the English
version is served under the `/en/` prefix (`/en/{slug}/`). Paired
pages emit `hreflang` alternates, and the ID | EN switcher on the
frontend links readers to the paired version.

To publish a pair through the API, create the Indonesian article
first, note the `id` in the response, then create the English article
with `"language": "en"` and `"translation_of_id"` set to that ID.
For example, after creating "Halo dari JuGoBlog" (say it got ID 123),
its English counterpart "Hello from JuGoBlog" is created like this:

```bash
curl -X POST https://blog.example.com/api/posts \
  -H "Authorization: Bearer $JUGOBLOG_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Hello from JuGoBlog",
    "content": "<p>Hello, and welcome.</p>",
    "slug": "hello-from-jugoblog",
    "status": "published",
    "language": "en",
    "translation_of_id": 123,
    "meta_description": "A short hello from JuGoBlog."
  }'
```

The response URL for an English article carries the `/en/` prefix
(`https://blog.example.com/en/hello-from-jugoblog/`). An article
created without `language` is Indonesian, and one created without
`translation_of_id` simply has no paired version yet — it can be
paired later by creating its translation.

## Example

```bash
curl -X POST https://blog.example.com/api/posts \
  -H "Authorization: Bearer $JUGOBLOG_API_TOKEN" \
  -H "Content-Type: application/json" \
  -d '{
    "title": "Article Title",
    "content": "<p>The article body.</p>",
    "status": "scheduled",
    "published_at": "2026-12-19 06:00",
    "category_slug": "umum",
    "author_slug": "admin",
    "tags": ["example"],
    "meta_description": "A summary for search engines."
  }'
```

## Response

Success is `201 Created`:

```json
{"id": 123, "slug": "article-title", "status": "scheduled",
 "url": "https://blog.example.com/article-title/"}
```

Errors are always JSON `{"error": "..."}`:

| Status | Meaning |
|---|---|
| 401 | Token missing or wrong |
| 400 | Body is not valid JSON |
| 422 | A required field is empty, `published_at` is invalid, the author/category is unknown, the slug clashes, `language` is not `id`/`en`, or `translation_of_id` does not point at an existing article |

The body size limit is 2 MB. A `scheduled` article is not publicly
visible before its `published_at` arrives; a `draft` stays hidden
until it is published from the admin or the API. That applies to each
language version independently — an English translation can stay in
draft while its Indonesian original is already live.

## REST API v1 and webhooks

Create tokens in the admin **API / Webhook** page with `posts:read`, `posts:write`, `posts:delete` scopes (shown once, revocable instantly). Endpoints: `GET /api/v1/posts`, `GET /api/v1/posts/{slug}`, `POST /api/v1/posts`, `PUT /api/v1/posts/{id}`, `DELETE /api/v1/posts/{id}`, `GET /api/v1/categories`, `GET /api/v1/tags`, `GET /api/v1/series` (optional `?lang=id|en`) with `Authorization: Bearer TOKEN`. `post.published`/`post.updated`/`post.deleted` webhooks are JSON with an `X-JuGoBlog-Signature: sha256=HMAC` header and up to 5 retries; disabling a webhook stops it instantly, including its queue. External plugins only use this scoped API/webhook surface.

Token RBAC matches the web UI/MCP: a token is bound to its owner. An author token can only create/update/delete its own posts and its posts are always stored as `draft` (`published`/`scheduled`/`page`/`author_slug` in the request are ignored); updating or deleting another user's post is rejected with `403`. Editor/admin tokens manage all users' content and may publish and set `author_slug`. `canonical_url` must be `http`/`https` or a relative path.

## MCP for AI agents

Besides REST, JuGoBlog provides an MCP server (post, comment, media tools, and more) over `POST /mcp` and stdio `jugoblog mcp` using the same scoped tokens. Full guide: [MCP](mcp.md).
