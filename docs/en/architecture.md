[Bahasa Indonesia](../arsitektur.md) | **English**

# JuGoBlog Architecture

One Go binary (standard library `net/http` + `html/template`), MariaDB,
server-side rendering, behind Nginx. External dependencies: the MySQL
driver, bcrypt, a pure-Go WebP encoder, and `x/image/draw` for
resizing (JuGoBlog is MIT, see `LICENSE`; third-party licenses are in
`THIRD-PARTY-NOTICES.md`).

## MVC

```
cmd/jugoblog/          entry point: config, database, installer gate, server
cmd/import-wordpress/  read-only importer from WordPress
cmd/parity-check/      URL/content parity check
internal/config/       env config + installer file, env wins
internal/models/       Model: structs + database repositories
internal/imaging/      upload image derivatives: smart lossy/lossless WebP +
                       responsive 320/640/960/1280 variants + thumbnail, no cgo
internal/views/        View: embedded HTML templates (frontend, admin, login, installer)
internal/controllers/  Controller: public, admin, API, auth, installer, system
internal/version/      application version (ldflags at release, VERSION file by default)
internal/updatecheck/  GitHub release check + semver comparison
internal/upgrade/      one-click upgrade: download+verify asset, atomic binary swap, rollback marker
internal/routes/       URL list + middleware (security headers, installer gate)
internal/database/     MySQL connection + migration runner
migrations/            versioned SQL migrations, embedded
web/static/            embedded CSS/JS/AdminLTE, no CDN
deploy/                example compose + Nginx (Dockerfile at root)
scripts/               backup, restore, Docker entrypoint (persistent binary + rollback supervisor)
docs/                  this documentation
```

Request flow: routes → controller → models (database) → views
(template). The news frontend is built in-house; the admin uses
AdminLTE 3.2.0, vendored into `web/static/adminlte/` and embedded in
the binary.

## URLs

URL shapes follow WordPress exactly: `/`, `/{slug}/`,
`/kategori/{slug}/`, `/tag/{slug}/`, `/author/{slug}/`,
`/sitemap.xml`, `/sitemap-images.xml`, `/sitemap-news.xml`,
`/kategori/{slug}/feed/`, `/tag/{slug}/feed/`, `/author/{slug}/feed/`,
`/robots.txt`, `/ads.txt`,
`/feed/`, plus `/cari/`, `/admin/` (including `/admin/profile`,
`/admin/audit`, `/admin/login/2fa`, `/admin/media`,
`/admin/redirects`, `/admin/monitoring`, `/admin/system`,
`/admin/users`, `/admin/comments`, `/admin/newsletter`,
`/admin/membership`, `/admin/api`, `/admin/portable`,
`/admin/products`, `/admin/customize`, `/admin/sites`), `/api/posts`,
REST API v1 `/api/v1/...`, MCP `/mcp`, membership `/membership`,
catalog `/produk`, donations `/donasi`, PWA `/manifest.webmanifest` +
`/sw.js` + `/offline`, `/install/` (only before installation), and
`/healthz`.

English articles live under the `/en/` prefix (`/en/{slug}/`) while
Indonesian articles keep the root shapes above, so existing indexed
URLs never move. See Bilingual content below.

## Bilingual content (Indonesian/English)

Articles are bilingual by pairing, not by duplicating the site. Each
post carries a `language` (`id` or `en`), and an English post points
is paired with its counterpart through a shared `translation_group_id` — both columns
arrive with **migration 0009**, which is additive like every other
migration: existing posts become Indonesian (`id`) by default, so a
site that only ever publishes in Indonesian behaves exactly as before.

- **URLs** — Indonesian: `/{slug}/` (unchanged). English:
  `/en/{slug}/`. Each version has its own slug, title, excerpt, SEO
  fields, and status, so a translation can be drafted or scheduled
  independently of its original.
- **hreflang** — paired pages render `hreflang` alternate links in the
  `<head>` (`id`, `en`), so search engines treat the two URLs as
  language versions of one article rather than duplicates. An article
  without a pair simply has no alternate to announce.
- **Language switcher** — the frontend's ID | EN switcher links to the
  paired version of the current article when one exists.
- **Seed** — a fresh install seeds a bilingual pair of welcome
  articles, "Halo dari JuGoBlog" and "Hello from JuGoBlog", already
  paired, so the `/en/` prefix, the switcher, and the `hreflang`
  output can be verified immediately after installing.
- **API** — pairs can be created through `POST /api/posts` with the
  `language` and `translation_of_id` fields (see the [API](api.md)).

## Structured data & image sitemap

Schema.org JSON-LD is generated automatically in the `<head>` from Go
structs (`internal/controllers/structured_data.go`, marshalled with
`encoding/json` with HTML escaping on, so a title containing
`</script>` is safe): homepage `WebSite` + `SearchAction`
(`/cari/?q={search_term_string}`), article `BlogPosting` +
`BreadcrumbList`, page `WebPage` + breadcrumbs, category/tag/author
archive `CollectionPage` + breadcrumbs. The publisher `Organization`
uses the site title (the `site_title` setting/config). `FAQPage` is
only emitted when the content really follows a clear
question-and-answer pattern: at least 2 h2/h3 headings ending in "?"
followed by answer paragraphs, or an "FAQ"/"Tanya Jawab" section
containing question-heading + paragraph pairs — detection is
conservative and never invents.

`/sitemap-images.xml` contains publicly visible articles/pages that
have images: the featured image (title/caption from the alt text) plus
`<img>` tags in the content, absolute URLs, deduplicated, max 100
images per article. In normal mode robots.txt announces both
sitemaps; in noindex mode (test environment) it stays `Disallow: /`
with no sitemap mentioned. `/sitemap-news.xml` uses the Google News
format with articles published in the last 2 days in both languages
(`news:language` per article, max 1000 entries). Per-archive RSS lives
at `/kategori/{slug}/feed/`, `/tag/{slug}/feed/`, and
`/author/{slug}/feed/` (English: `/en/category/{slug}/feed/` etc.),
the 20 latest articles in that archive's language; archive pages link
it via `<link rel="alternate" type="application/rss+xml">`.

## Search, related articles, table of contents

Search at `/cari/?q=&page=` (10 results per page, total + prev/next,
`q` preserved) uses the FULLTEXT index `ft_posts_search` (migration
0006) on `posts(title, excerpt, content)`: `MATCH ... AGAINST (? IN
NATURAL LANGUAGE MODE)`, ordered by relevance then newest. Tokens
shorter than 3 letters do not enter the MariaDB index
(`innodb_ft_min_token_size` defaults to 3), and neither do built-in
stopwords, so short tokens are searched with a `LIKE` substring match
(an additional condition when mixed with long tokens) and the whole
phrase always joins as a `LIKE` fallback path — stopword/substring
words are still found. Natural-language mode means boolean operators
in the query have no special meaning. Each result shows a snippet
around the matched word with `<mark>`; the text is escaped per segment
before the mark is inserted, so neither content nor query can inject
markup. Migration 0006 uses `ADD FULLTEXT INDEX IF NOT EXISTS`: safe
on fresh and existing databases alike, including when an index with
the same name was already created by hand (the statement is skipped
and the runner still records 0006 in `schema_migrations`); a manually
created index with a different name coexists, and queries use
`ft_posts_search`.

Related articles under an article: max 4, one scored query — same
category 3, same tag 2 per tag, full-text title similarity of this
article clamped to max 3 — only publicly visible posts, never itself,
a draft, or a page, ordered by score then newest. If fewer than 4 are
actually related (score > 0), the rest is filled with other recent
articles so the layout stays alive; the genuinely related ones always
come first. The sidebar keeps its honest "Terbaru" (Latest) label —
there is no view counter yet.

Automatic table of contents: `h2`/`h3` headings in the content are
given unique anchor `id`s from their text slug (duplicates get `-2`,
`-3`; an existing `id` is respected), and the "Daftar Isi" box appears
when there are at least 3 headings, with `h3` indented. Purely server
+ CSS (`scroll-behavior: smooth`, `scroll-margin-top` on headings), no
JavaScript. An article without headings shows no TOC.

## Redirect manager & page cache

The public middleware (`internal/controllers/page_cache.go`) wraps the
mux: first the `redirects` rules are checked before routing (the map
is cached in memory, 1-minute TTL + invalidation on CRUD in
`/admin/redirects`; hits are recorded into `hit_count`/`last_hit_at`,
migration 0007), then the HTML cache for the homepage, articles
(`/{slug}/` and their English `/en/{slug}/` counterparts), and
category/tag/author archives for anonymous visitors without a query
string. In-memory cache entries (5-minute TTL, max 256 pages, 2 MB per
page) carry a strong SHA-256 ETag of the body and `Cache-Control:
public, max-age=60, s-maxage=300, stale-while-revalidate=60` so a CDN
(e.g. Cloudflare) can store them too; a matching `If-None-Match` gets
a 304, and `X-Cache: HIT/MISS` and `Age` headers help verification.
Total invalidation happens when an article is created/edited/deleted
or a revision restored (including via the API), when categories/tags
change, when media changes, on settings/installation refresh, and when
a redirect changes — stale pages never wait for the TTL. Never cached:
admin, installer, API, login, search, feed/sitemap/robots/ads,
requests with a session cookie or `Authorization`, requests with a
query string, and non-200 responses (public 404/500 get
`Cache-Control: no-store`). The anonymous CSRF cookie is stripped from
cached public responses (the CSRF token does not appear in public
templates; the login/admin forms recreate it). A 301 redirect carries
a 1-day CDN `Cache-Control`; a 302 carries `no-store`. Honest
limitations: the cache is per-process (a restart empties it, multiple
instances do not share), a scheduled article whose time arrives
appears at the latest after the next TTL/invalidation, and changes
made directly in the database outside the application only become
visible after the TTL.

## Database & migrations

Core tables: `users` (including the 2FA columns `totp_secret`,
`totp_enabled_at`, the pending secret + expiry, and
`totp_last_counter` anti-replay), `categories`, `tags`, `media`
(including the upload-derivative `webp_path`/`thumb_path`) plus
`media_variants` (responsive 320/640/960/1280 variants, migration
0019), `posts`
(including `language` and `translation_group_id` for bilingual pairing,
migration 0009), `post_tags`, `post_revisions` (a snapshot before
every admin update, max 20 per article), `redirects`, `settings`,
`sessions`, `api_tokens`, `totp_recovery_codes` (SHA-256 hashes of
single-use recovery codes), `login_challenges` (hashes of 2FA-code
pending tokens, 5 minutes, max 5 attempts), `audit_logs` (admin events
+ a username snapshot), `monitor_hourly` (hourly monitoring
aggregates, migration 0008), then migrations 0010–0018: user roles,
comments, analytics/A-B, newsletter/sharing, themes/multi-site,
membership, API/webhooks, products/donations, and MCP token owners.
The complete, always-current list lives in `migrations/`;
`schema_migrations` records what has run. Versioned
migration files in `migrations/` run automatically at start, in order,
once per version. The next schema change must be a new migration file,
never an edit to an old one. Article times use the Asia/Jakarta time
zone; a `scheduled` article appears on its own when `published_at`
arrives, through a query filter, with no cron.

## Config: env vs installer file

Priority: default < installer config file (`data/config.env`, 600) <
**environment variables**. An env-managed installation does not change
behaviour because of a config file. Installed status is determined by
the presence of an admin user in the database, not by a file alone: an
old env-based installation is automatically installed and the wizard
locked; an empty database with no admin enters the wizard.

## Security

- Admin/author passwords: bcrypt. Session cookie HttpOnly + SameSite,
  stored server-side in the `sessions` table.
- CSRF double-submit cookie on every admin and installer form.
- Rate limiting on failed logins and installer attempts (connection
  test/install).
- TOTP 2FA per RFC 6238 in pure Go standard library (`internal/totp`):
  HMAC-SHA1, 30 seconds, 6 digits, ±1 window, constant-time
  comparison, a 160-bit secret from `crypto/rand`, anti-replay via
  `totp_last_counter`. The otpauth QR is generated server-side with no
  CDN, using `github.com/skip2/go-qrcode` (MIT license). The pending
  secret is separate and expires in 10 minutes; 2FA only activates
  after the first correct code. Logging in a 2FA user: a correct
  password creates a `login_challenges` row (a separate HttpOnly
  cookie, hash in the database, 5 minutes, max 5 wrong codes + the
  same login rate limit), and the full session is only created after a
  TOTP/recovery code passes. Recovery codes: 10 per activation, shown
  once, stored as SHA-256 hashes, single-use. Disabling 2FA and
  regenerating recovery codes require the password + a code.
- Audit log (`audit_logs`, the `/admin/audit` page for admins only,
  action filter + search + 50-per-page pagination): login/logout/2FA,
  articles, media, categories/tags, account security, update checks,
  installation refresh, revision restores, article creation via the
  API. The audit helper does not fail the main action if the insert
  fails (it only logs to the server). The IP is taken from
  `CF-Connecting-IP` when valid (consistent with the login limiter, for
  deployments behind Cloudflare), falling back to the connection
  address — that header can be spoofed if the origin is reachable
  directly without a trusted proxy, so in such a deployment an audit IP
  is a clue, not proof. A clean reinstall deletes the audit table too;
  the event is recorded in the server log with the backup name.
- API tokens are stored as SHA-256 hashes; the raw token is shown
  once.
- The installer is embedded in the binary (no physical install
  folder); it locks completely once installed — every method/subpath
  is rejected with 403 and logged, with doubled markers: the
  `installed_at` setting + the `data/installed.lock` file. Reinstall
  is only via the admin System menu (automatic backup + confirmation +
  password) and refuses a database that already contains an
  installation; database name/user/host are validated against a
  whitelist before use; passwords are never logged or shown again.
- Security headers: CSP, X-Content-Type-Options, X-Frame-Options,
  Referrer-Policy, HSTS on HTTPS. Noindex mode adds
  `X-Robots-Tag: noindex` and a disallowing robots.txt.
- The database port is not opened to the internet; operator access is
  via SSH tunnel or the internal Docker network. Image uploads are
  validated by type and size.

## Backup & restore

`scripts/backup.sh` creates one `.tar.gz` archive (database dump +
uploads) plus a `.sha256`, permissions 600. `scripts/restore.sh`
restores into a clean database container with a `CONFIRM=ya`
safeguard. A backup only counts as existing once its restore has been
tested into a clean environment and the application runs from the
restored result.

The app also has **automatic object-storage backups** (admin >
System): daily at `BACKUP_SCHEDULE_HOUR` WIB (default 02:00, `-1`
disables) or via the Backup Now button. The `database.sql + uploads/`
archive is encrypted with **AES-256-GCM** using
`BACKUP_ENCRYPTION_KEY` (32-byte base64/hex) before upload to
S3-compatible storage (`BACKUP_S3_ENDPOINT/BUCKET/REGION/ACCESS_KEY/
SECRET_KEY/PREFIX`, pure-stdlib SigV4, path-style — AWS S3, Cloudflare
R2, MinIO, Backblaze B2). Retention keeps the newest
`BACKUP_RETENTION_COUNT` archives (default 14); only
`jugoblog-backup-*` objects under the prefix are touched. **One-click
restore** lives on the same page: type `RESTORE` plus the admin
password, a local backup of the current state must succeed first, the
manifest and decryption are verified before any data is touched, the
SQL is applied, uploads are restored (the old folder is kept as a
fallback, not deleted), and the table count is verified. Without S3
configuration/key, the admin shows an honest not-configured status —
no pretend backups.
