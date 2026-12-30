# MCP (Model Context Protocol) for AI Agents

JuGoBlog ships an official **MCP** server so AI agents can manage the
blog: create/edit/publish/schedule posts, moderate comments, manage
media, categories/tags and redirects, read analytics, and get a
newsletter summary. JSON-RPC 2.0, protocol `2025-06-18` (negotiation
also accepts `2024-11-05`, `2025-03-26`, `2025-11-25`).

## Tokens, scopes, RBAC

Create a token in admin **API / MCP / Webhook**:

1. Pick the **token owner** (a JuGoBlog user). The agent follows that
   user's RBAC: authors only touch their own posts/media and always
   stay in draft, editors manage everyone's content plus
   comments/analytics, admins have full access (including
   redirects/newsletter).
2. Pick the smallest **scopes** needed. The token is shown once; the
   server stores only its SHA-256 hash and it can be revoked instantly.

| Scope | Tools |
|---|---|
| `site:read` | `site_info`, resource `jugoblog://site` |
| `posts:read` | `posts_list`, `posts_search`, `posts_get`, `categories_list`, `tags_list`, `series_list` |
| `posts:write` | `posts_create`, `posts_update`, `posts_publish`, `posts_schedule`, `posts_unpublish` |
| `posts:delete` | `posts_delete` (destructive) |
| `taxonomy:write` | `categories_create`, `tags_create`, `series_create` |
| `media:read/write/delete` | `media_list`, `media_upload`, `media_update_alt`, `media_delete` |
| `comments:read/write/delete` | `comments_list`, `comments_moderate`, `comments_reply`, `comments_delete` |
| `analytics:read` | `analytics_summary` |
| `redirects:read/write/delete` | `redirects_list`, `redirects_create`, `redirects_delete` |
| `newsletter:read` | `newsletter_summary` (masked emails) |

Presets: read-only = `site:read, posts:read, media:read`; writing
agent adds `posts:write, media:write`; moderator adds
`comments:read, comments:write`. A read-only token cannot write
regardless of the owner's role. Post HTML is sanitized with the same
allowlist as the editor (scripts/iframes/event handlers are stripped).
Every `tools/call` is audit-logged (`mcp.<tool>`) without arguments or
the token. Rate limits: 120 requests/minute and 60 writes/minute per
token.

## Transport 1: Streamable HTTP (`POST /mcp`)

Stateless endpoint on the JuGoBlog site; Bearer token auth.
`GET`/`DELETE` return 405 (no server-to-client stream).

```bash
curl -X POST https://blog.example.com/mcp \
  -H "Authorization: Bearer $JUGOBLOG_TOKEN" \
  -H "Content-Type: application/json" \
  -H "MCP-Protocol-Version: 2025-06-18" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"my-agent","version":"1.0"}}}'
```

Generic config for MCP clients with HTTP support:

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

For local MCP clients (desktop/IDE/agent CLI) that launch the server
as a subprocess. Proxy mode — the local binary forwards to the site,
no database access needed:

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

Replace `jgb_...` with the admin-issued token; never commit it.
Without `JUGOBLOG_URL`, `jugoblog mcp` runs directly against the
database from the install config/env (same-server use), still
requiring `JUGOBLOG_TOKEN` (or `API_TOKEN`). Stdout is protocol-only;
logs go to stderr.

## Tools, resources, prompts

Tools (29): `site_info`; posts `posts_list/search/get/create/update/
publish/schedule/unpublish/delete` (including `series_slug` +
`series_order` for article series); taxonomy `categories_list/create`,
`tags_list/create`, `series_list/create`; media `media_list/upload` (base64
jpg/png/webp/gif up to 5 MB, WebP + thumbnail generated),
`media_update_alt/delete`; comments
`comments_list/moderate/reply/delete`; `analytics_summary`;
`redirects_list/create/delete`; `newsletter_summary`. Delete tools
carry `annotations.destructiveHint=true`; read tools
`readOnlyHint=true`. Results include JSON text `content` plus
`structuredContent`.

Resources: `jugoblog://site`, `jugoblog://posts/latest`,
`jugoblog://posts/{id}`, `jugoblog://comments/{status}`,
`jugoblog://guide/writing`. Prompts: `tulis_artikel` (topik, kategori,
bahasa), `moderasi_komentar`, `ringkasan_blog` (hari).

Recommended writing flow: `site_info` → `categories_list` →
`posts_create` with status `draft` → `posts_get` to review →
`posts_publish`/`posts_schedule`. Bilingual posts: `language=en` for
the English version (`/en/`), pair them with `translation_of_id`.
