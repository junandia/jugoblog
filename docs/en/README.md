[Bahasa Indonesia](../README.md) | **English**

# JuGoBlog Documentation

JuGoBlog — a CMS built by Junandia in Go. This documentation is in
English and only describes behaviour that actually exists in the code
(current version v1.1.0). The original Indonesian documentation lives
one level up, in [../README.md](../README.md).

| Document | Contents |
|---|---|
| [Installation](installation.md) | Requirements, the `/install/` wizard, manual env/CLI install, Docker, Nginx+HTTPS, updates, reset, troubleshooting |
| [Admin Guide](admin-guide.md) | Login + 2FA, dashboard, articles/editor/SEO checker, bilingual articles, media library, redirects, monitoring, audit log, system/upgrade |
| [MCP](mcp.md) | MCP server for AI agents: post/comment/media tools, scoped tokens + RBAC, HTTP `/mcp` + stdio `jugoblog mcp` |
| [API](api.md) | Token-authenticated publishing endpoint + REST API v1, webhooks, curl examples, request/response format, errors, bilingual fields |
| [WordPress Migration](wordpress-migration.md) | The read-only importer and the URL/content parity check |
| [Monitoring & Alerts](monitoring.md) | Internal monitoring, webhook alerts, health checks, noindex mode |
| [Architecture](architecture.md) | MVC, folder structure, database/migrations (including the bilingual migration 0009), config, security, backup/restore |

Starting from zero? Read [Installation](installation.md). Running a
site that is already up? See the [Admin Guide](admin-guide.md).

## A note on bilingual content

JuGoBlog publishes in two languages. Indonesian articles keep the root
URLs (`/{slug}/`); their English counterparts live under the `/en/`
prefix (`/en/{slug}/`). The two versions are paired, pages carry
`hreflang` alternates, and readers switch with the ID | EN switcher.
A fresh install seeds a bilingual pair of welcome articles — "Halo
dari JuGoBlog" and "Hello from JuGoBlog" — so you can see the pairing
work before writing anything of your own.

## Reading offline (HTML)

A static HTML version of this documentation is generated in
[`../html/`](../html/index.html) — open `docs/html/index.html` in any
browser and read it offline (no server, no internet, relative links).
After editing the Markdown, regenerate it with
`python3 scripts/build-docs-html.py` from the repository root.
