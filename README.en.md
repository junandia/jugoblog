[Bahasa Indonesia](README.md) | **English**

![JuGoBlog — a CMS built by Junandia in Go](docs/assets/jugoblog-banner.jpg)

# JuGoBlog

**JuGoBlog — a CMS built by Junandia in Go, made for [junandia.my.id](https://junandia.my.id).**

![Go 1.26](https://img.shields.io/badge/Go-1.26-00ADD8?logo=go&logoColor=white)
![MariaDB](https://img.shields.io/badge/MariaDB-11-003545?logo=mariadb&logoColor=white)
[![Release](https://img.shields.io/github/v/release/junandia/jugoblog?logo=github&label=release)](https://github.com/junandia/jugoblog/releases)
[![npm](https://img.shields.io/npm/v/jugoblog?logo=npm&label=npm)](https://www.npmjs.com/package/jugoblog)
[![Packagist](https://img.shields.io/packagist/v/junandia/jugoblog?logo=packagist&label=packagist)](https://packagist.org/packages/junandia/jugoblog)
[![License: MIT](https://img.shields.io/badge/license-MIT-green)](LICENSE)

One Go binary, server-side rendering, no PHP runtime and no pile of
plugins. JuGoBlog is a CMS built by Junandia in Go for junandia.my.id,
with one non-negotiable requirement: **article URLs stay exactly the
same** (`/{slug}/`), the category/tag/author structure stays the same,
and the SEO built up over time is not lost along the way. Existing
content can be migrated from WordPress with the built-in importer.

> **Current version: v1.1.0.** Official binaries are available from
> [GitHub Releases](https://github.com/junandia/jugoblog/releases), and
> the official launcher packages are published on
> [npm as `jugoblog`](https://www.npmjs.com/package/jugoblog) and
> [Packagist as `junandia/jugoblog`](https://packagist.org/packages/junandia/jugoblog).

## Why JuGoBlog

- **Lightweight** — a single Go binary behind Nginx, with templates and
  static assets embedded. No PHP-FPM, no plugins fighting each other.
- **The exact same URLs as WordPress** — `/{slug}/`,
  `/kategori/{slug}/`, `/tag/{slug}/`, `/author/{slug}/`,
  `/sitemap.xml`, `/robots.txt`, `/ads.txt`, `/feed/`. Articles that
  are already indexed do not move.
- **Bilingual out of the box** — Indonesian and English articles come
  in pairs. Indonesian keeps the root URLs (`/{slug}/`), English lives
  under the `/en/` prefix (`/en/{slug}/`), pages carry `hreflang`
  alternates, and readers switch languages with the ID | EN switcher.
- **SEO preserved** — meta title/description, focus keyword, OG image,
  and canonical URL per article, aligned with the existing Yoast
  fields.
- **Full control** — only the features this blog actually uses, nothing
  more. No generic CMS features that nobody ever touches.
- **Secure by default** — bcrypt passwords, HttpOnly + SameSite session
  cookies, CSRF protection, login rate limiting, and API tokens stored
  as hashes.

## Features

- **Web installer at `/install/`** — a five-step wizard in the spirit
  of wp-install: requirements check, database connection (test the
  connection, optionally create the database), site information, admin
  account (strength meter + password generator), then a summary before
  installing. It writes `data/config.env` (mode 600), runs migrations
  and the seed, creates the bcrypt admin, shows the API token once, and
  then locks itself permanently. An existing env-based installation
  still counts as installed; environment variables win over the config
  file. Guide: [docs/en/installation.md](docs/en/installation.md).
- **Bilingual articles (Indonesian/English)** — each article has a
  language, and an English article is paired with its Indonesian
  original. Indonesian articles keep their root URLs (`/{slug}/`);
  English versions are served under `/en/` (`/en/{slug}/`). Paired
  pages emit `hreflang` alternate links for search engines, and the
  frontend has an ID | EN language switcher that takes readers to the
  paired version. A fresh install seeds a bilingual pair of welcome
  articles — "Halo dari JuGoBlog" and "Hello from JuGoBlog" — so the
  pairing, the `/en/` prefix, and the switcher can be seen working
  right away.
- **Auto-translate ID ⇄ EN** — a "Terjemahkan otomatis" (auto-translate)
  button in the article list/editor creates a paired **draft** in the
  other language (never auto-published; review it first): title,
  excerpt, SEO meta, focus keyword, and HTML body (tags/links/images
  preserved) are translated; category, author, featured image, and
  tags are copied. The default provider is **MyMemory** — free, no API
  key, with a limited daily quota (an optional email raises it).
  Alternatives under Translation Settings (System page):
  self-hosted LibreTranslate, DeepL, or official Google Cloud
  Translation with an API key. Env overrides: `TRANSLATE_PROVIDER`,
  `LIBRETRANSLATE_URL`, `DEEPL_API_KEY`, `GOOGLE_TRANSLATE_API_KEY`,
  `MYMEMORY_EMAIL`.
- **Custom news-style frontend** — hand-written CSS/JS with no heavy
  framework, in Junandia's navy–teal branding: header with logo, the
  date in Indonesian, and a category menu from the database;
  hero/headline plus highlights; a grid of cards with 16:9 thumbnails;
  per-category sections; a "Terbaru" (Latest) sidebar — there is no
  view counter yet, so nothing is claimed to be "most popular";
  articles with breadcrumbs, author/date/category meta, featured image
  with alt text and caption, share buttons for WhatsApp, Telegram,
  Facebook, X, and copy-link; related articles; inactive placeholder
  ad slots (no live AdSense code); category/tag/author archives;
  search at `/cari/?q=`; a footer with about/contact/privacy/
  disclaimer; and a responsive mobile layout. Staging mode
  (`APP_ENV=staging`) is automatically noindex: robots meta,
  `X-Robots-Tag`, and a disallowing robots.txt.
- **Public pages from the database** — homepage, articles, and
  category, tag, and author archives, all in WordPress URL shapes.
  Drafts and scheduled articles whose time has not come yet are not
  shown (404).
- **AdminLTE admin panel** — the admin uses AdminLTE 3.2.0 (assets
  vendored into `web/static/adminlte/`, embedded in the binary, no
  CDN; see `web/static/adminlte/README.md` for version and license):
  login, a statistics dashboard with the latest articles, an article
  list with status badges, the article form (editor, SEO, featured
  image + alt, category/tag/author, schedule), category/tag CRUD, and
  a responsive sidebar + topbar. Bcrypt login with sessions; article
  CRUD (draft / pending review / approved / scheduled / published,
  unique slugs, delete
  confirmation); an HTML editor with toolbar and word count; featured
  image uploads validated by type and size, with alt text; a choice of
  author per article; a media library (`/admin/media`: upload, edit
  alt, delete, featured-image picker) with image optimization v2:
  smart lossy/lossless WebP (smallest per image), responsive
  320/640/960/1280 variants for card/hero/featured/in-article
  `srcset`/`sizes`, anti-CLS `width`/`height`, preload +
  `fetchpriority` for the LCP image and lazy loading for the rest,
  plus one-click variant regeneration for older media with a
  savings report; article
  revisions (a snapshot before every editor update, max 20, view and
  one-click restore); per-account **TOTP 2FA** (`/admin/profile`:
  server-side otpauth QR, single-use recovery codes shown once,
  anti-replay; 2FA logins go through a separate code page); and an
  **audit log** (`/admin/audit`, admins only: action filter, search,
  pagination) recording logins, articles, media, categories/tags,
  account security, and system events.
- **Tutorial blocks in the editor** — one-click insert buttons for
  code blocks (language label, Copy button, self-hosted syntax
  highlighting with no CDN), info/warning/danger/tips callouts,
  numbered steps, responsive tables, ready-to-use checklists, CTA
  buttons (validated URLs), and lite YouTube embeds (thumbnail
  first, `youtube-nocookie` iframe after click, no autoplay), plus a
  per-theme preview (news/minimal/dark/magazine) in the editor.
  `jb-*` markup passes the allowlist sanitizer; scripts/event
  handlers inside blocks are still stripped, and older articles
  without blocks are unchanged.
- **Contact form + lightweight form builder** — a built-in
  contact form at `/kontak/` (English `/en/contact/`, linked in
  header/footer) and admin-built forms at `/form/{slug}/`
  (**Formulir / Kontak** menu, admin only): text/email/phone/
  URL/number/date/textarea/select/radio/consent-checkbox fields
  with per-type server validation, submissions stored as an
  admin inbox copy (mark read, delete, automatic retention,
  180 days by default) and forwarded to the admin email via the
  existing SMTP with the sender as Reply-To (email status is
  recorded honestly when SMTP is not configured), a thank-you
  page, honeypot + IP-hash rate-limit anti-spam, and optional
  Cloudflare Turnstile captcha that only activates with the
  admin's own keys.
- **Per-article SEO + an editor SEO checker** — meta title, meta
  description, focus keyword, OG image, and canonical URL, rendered in
  the `<head>`. The SEO Checker panel in the editor gives a live
  0–100 score (Junandia's standard: 800–1000 words, 120–160 character
  meta description, tidy headings, FAQ, alt text, featured image,
  internal links, short slug, readability; advice only, it never
  blocks saving), plus relevant internal-link suggestions
  (category/tag/full-text, published articles only) with insert/copy
  buttons. The score is recomputed server-side through the admin
  endpoint `POST /admin/seo-check` (login + CSRF required).
- **Site-wide content quality & internal link audit** — the
  **Content Audit** admin menu (`/admin/content-audit`, admin/editor)
  scans all published articles: thin content, missing featured
  image/meta description/FAQ/internal links, empty image alt,
  duplicate titles/meta/focus keywords, orphan articles, stale
  articles (>6 months), similar titles/content; a 0-100 score
  per article plus a site-wide summary per language and issue
  type (internal links counted per language), language/issue/
  category/author filters, sorting, last-updated markers,
  relevant one-click link-insert suggestions (Related reading
  paragraph, revision saved first), edit links, CSV/JSON export
  following the filter.
- **Broken link monitor + 404 log** — the **Monitor Link & 404**
  admin menu (`/admin/link-monitor`, admin/editor): an aggregated
  public 404 log per host+path (hits, referrer without query, no
  raw IPs; bot probes are not recorded) with slug-similarity
  target suggestions and one-click 301 redirects (admin only),
  plus weekly/manual broken-link scanning of published articles
  (internal links matched against paths the app knows, external
  links checked with HEAD/GET behind an SSRF guard; only 404/410
  counts as broken, timeouts/403/429/5xx are recorded as
  unknown), one-click link fixes with a saved revision, and
  ignore/mark-resolved actions (migration 0022).
- **Reader search insights** — the **Wawasan Pencarian** admin
  menu (`/admin/search-insights`, admin/editor): public search
  keywords from `/cari/` + `/en/cari/` are recorded aggregated
  per normalized keyword+language+host with result counts
  (times searched, times empty, last/average results,
  first/last searched), with no raw IPs or user agents; bots,
  logged-in users, keywords resembling an email/token/long
  number, and overly long queries are never recorded, refreshes
  within a minute are deduplicated, and recording is
  rate-limited. Top-keyword and zero-result (content-gap)
  reports with language/period filters, a create-draft-from-
  keyword button (title from the keyword, author = logged-in
  user, unique anti-duplicate slug, straight to the editor), an
  on/off toggle, and 90-day default retention (7–730) purged
  automatically on a schedule plus per-row/delete-all actions
  (migration 0026).
- **Affiliate link manager + automatic disclosure** — the
  **Tautan Afiliasi** admin menu (`/admin/affiliate`):
  `/go/{slug}/` shortlinks redirecting 302 to validated https
  target URLs (http/javascript/data/credential/local-host URLs
  rejected), clicks aggregated per day with no raw IPs (bots and
  logged-in users not counted, one-minute refresh deduplication),
  automatic `rel="sponsored nofollow noopener"` plus a bilingual
  disclosure block on articles containing an active link, an
  insert picker in the post editor, CSV export, and target URLs
  scanned by the broken link monitor (last check status in the
  list). RBAC: admins manage, editors view/insert, authors are
  refused. **FULLY OFF BY DEFAULT for AdSense recovery**: while
  off, shortlinks 404, no disclosure is shown, and no affiliate
  link is displayed publicly; turning it on is a manual admin
  action requiring the AdSense-recovery checkbox plus the exact
  confirmation text (migration 0027).
- **IndexNow** — the **IndexNow** admin menu (`/admin/indexnow`,
  admin only): generate your own key in the admin, served verbatim
  at `/{key}.txt`, with automatic queued pings plus bounded retry
  (max 5 attempts, backoff) to the official `api.indexnow.org`
  endpoint when a post/page is published, changed, unpublished, or
  deleted (bilingual canonical URLs, queue deduplication; drafts/
  pending/approved are never pinged, scheduled posts ping at their
  publish time), a per-URL result log in the admin without the key,
  and fully off on staging/noindex (no queueing, no sending, key
  file 404). **Google does not support IndexNow** — these pings are
  for Bing, Yandex, Seznam, Naver, Yep, and other participants; for
  Google keep using the sitemap + Search Console (migration 0025).
- **Automatic OG/featured image** — a post with neither a manual
  OG image nor a featured image gets a fallback `og:image` +
  `twitter:image` PNG at 1280×720, navy-teal (category badge,
  large auto-wrapping title, site name, no faces), served from
  `/og/{slug}.png` (English `/en/og/{slug}.png`) for published
  posts only (drafts 404), deterministic with ETag/304 and a
  hash-versioned URL so title/category changes invalidate the
  cache automatically. Go Bold/Regular fonts are embedded from
  `golang.org/x/image` (BSD-3-Clause). The post editor shows a
  live preview (including drafts, login required) and a manual
  OG picker from the media library; a manual featured/OG image
  always wins — this generator is a fallback, not a replacement
  for a main/Canva image.
- **Sitemap, robots, ads, RSS** — `/sitemap.xml` from published
  articles, `/sitemap-news.xml` in Google News format (articles from
  the last 2 days, bilingual), `/robots.txt` announcing all three in
  normal mode, `/ads.txt` (content from the `ADS_TXT` env/setting, empty = 404), the main RSS `/feed/` + `/en/feed/`, and
  per-archive RSS at `/kategori/{slug}/feed/`, `/tag/{slug}/feed/`,
  `/author/{slug}/feed/` (English under `/en/category/...`).
- **Full-text search, related articles, table of contents** — `/cari/`
  uses a MariaDB FULLTEXT index (migration 0006), ordered by relevance
  with a LIKE fallback for short words and stopwords, XSS-safe
  `<mark>`-highlighted snippets, and pagination at 10 per page;
  related articles, up to 4, scored by category + tags + title
  similarity; and an automatic table-of-contents box built from h2/h3
  headings (at least 3 headings, unique anchors, CSS only, no
  JavaScript).
- **Structured data & image sitemap** — automatic schema.org JSON-LD
  (`WebSite` + `SearchAction`, `BlogPosting`, `WebPage`,
  `CollectionPage`, `BreadcrumbList`, and `FAQPage` only for clear
  question-and-answer patterns) and `/sitemap-images.xml` (featured
  images + in-content images).
- **Redirect manager + page/CDN cache** — the `/admin/redirects` admin
  menu: CRUD for 301/302 redirects (internal source path, path or URL
  target), A→B→A loop detection and conflicts with existing
  article/category/tag/author slugs, and hit logging with last-access
  times (migration 0007). Redirect middleware runs before public
  routing. Homepage/article/archive HTML for anonymous visitors is
  cached in memory (5-minute TTL, max 256 pages) with a strong ETag
  and `Cache-Control: public, max-age=60, s-maxage=300,
  stale-while-revalidate=60`, ready for a CDN; a matching
  `If-None-Match` gets a 304. The cache is invalidated automatically
  whenever articles, categories, tags, media, settings, or redirects
  change. Admin, installer, API, login, and search pages — and any
  request with a login session or a query string — are never cached.
- **Scheduling** — articles appear on their own when `published_at` is
  reached (Asia/Jakarta timezone), with no separate cron.
- **Editorial workflow + content calendar** — authors submit posts for
  review, editors/admins approve or request revisions, then schedule or
  publish; internal comments and reviewer assignment per post, a monthly
  editorial calendar by category/author (`/admin/calendar`), and a
  mandatory pre-publish SEO checklist (no failing checks) for
  approved/scheduled/published. Every transition is audit-logged.
- **Token-authenticated publishing API** — `POST /api/posts` creates
  draft, pending, approved, scheduled, or published articles from an
  automated pipeline (authors: draft/pending only),
  including bilingual pairs via the `language` and `translation_of_id`
  fields; a wrong token is rejected. A scoped REST API v1
  (`/api/v1/posts`, categories, tags) plus HMAC-signed webhooks are
  managed under admin > API / Webhook.
- **MCP for AI agents** — an official Model Context Protocol server
  (Streamable HTTP `POST /mcp` + stdio `jugoblog mcp`) with 27 tools:
  posts (create/edit/publish/schedule/delete), categories/tags, media,
  comments, analytics, redirects, newsletter, plus resources + prompts.
  Scoped tokens are bound to an owner user (author/editor/admin RBAC),
  HTML is sanitized, and every action is audit-logged.
  Guide: [docs/en/mcp.md](docs/en/mcp.md).
- **WordPress importer** — `cmd/import-wordpress` reads a WordPress
  database read-only: articles, pages, categories, tags, authors,
  featured images + alt text, and Yoast SEO fields.
- **Parity check** — `cmd/parity-check` compares counts and a sample of
  old URLs against the JuGoBlog installation, including 301 redirects
  for URLs that changed.
- **Backup & restore** — scripts in `scripts/` dump the database and
  uploads, and restore them into a clean environment, plus automatic
  daily AES-256-GCM-encrypted backups to S3-compatible object storage
  (retention + one-click restore under admin > System).
- **Monitoring & alerts** — an admin Monitoring page (database status,
  error rate, latency), webhook alerts, and `/healthz` for external
  monitors.
- **Comments, analytics, newsletter** — comments + replies with
  moderation and anti-spam, aggregate analytics without cookies or
  raw IPs + title/thumbnail A/B tests, and a double opt-in newsletter
  with scheduled campaigns and webhook-based scheduled sharing.
- **Membership, products, donations** — free-paragraph paywall, plans
  + coupons, checkout with an HMAC payment webhook; a product catalog
  at `/produk` and a donation page at `/donasi` (link/QRIS from admin).
- **Themes, multi-site, CSS & HTML editor** — news/minimal/dark/
  magazine themes + accent color, per-host multi-site, and a sanitized
  custom CSS/HTML editor like the WordPress Customizer.
- **Users & Roles (RBAC)** — admin/editor/author enforced server-side;
  authors only touch their own posts/media and only save drafts/pending review.
- **Author box + E-E-A-T author profiles** — every article shows an
  author box (media-library avatar or initial fallback, ID/EN bio,
  expertise, website/social links, more articles by the same author)
  and rich `/author/{slug}/` + `/en/author/{slug}/` pages with
  `ProfilePage`/`Person` schema; `sameAs` only contains https links
  actually entered by an admin/author. Profiles are edited by admins
  in Users & Roles or by users themselves in Profile & Security
  (authors only their own profile, never role/email/status). Author
  email is never shown publicly.
- **Portable import/export + PWA** — secret-free JSON export (all
  posts), slug+language upsert import, manifest + service worker +
  offline page.
- **Docker** — the official `Dockerfile` for building the image
  locally (the workflow to publish `ghcr.io/junandia/jugoblog` to
  GitHub Packages is prepared; the image will appear after the first
  publish)
  (multi-arch amd64/arm64, non-root, `/healthz` healthcheck), a
  `Dockerfile`, and example compose + Nginx files in `deploy/`.

## Install

### Direct binary (no PHP/Node)

Download the binary for your operating system from
[GitHub Releases](https://github.com/junandia/jugoblog/releases)
(`jugoblog-linux-amd64` or `jugoblog-windows-amd64.exe`), verify it
against `checksums.txt`, and run it. Prepare an empty MariaDB/MySQL
database and a user for it, open http://localhost:8080, and follow the
installer wizard at `/install/`. Full guide:
[docs/en/installation.md](docs/en/installation.md).

### Via npm

The official [`jugoblog`](https://www.npmjs.com/package/jugoblog)
package is published on the npm registry. It needs Node.js 18 or newer,
only for the small launcher that downloads the official binary from the
GitHub Release matching the package version, verifies its sha256
against `checksums.txt`, and runs it (Linux/Windows x64; there is no
macOS release asset yet).

```bash
npx jugoblog
# or install globally:
npm install -g jugoblog
jugoblog
```

Then open http://localhost:8080 and follow the installer wizard at
`/install/`.

### Via Composer (Packagist)

The official
[`junandia/jugoblog`](https://packagist.org/packages/junandia/jugoblog)
package is published on Packagist. It needs PHP 8.0 or newer. The
Composer package is a small launcher that downloads the official binary
from the GitHub Release matching the package version, verifies its
sha256 against `checksums.txt`, and runs it (Linux/Windows x64; there
is no macOS release asset yet).

```bash
composer global require junandia/jugoblog
jugoblog
```

Then open http://localhost:8080 and follow the installer wizard at
`/install/`. `composer create-project junandia/jugoblog jugoblog` also
works: it gives you a clone of this source repository, which you can
run with `php bin/jugoblog` from that folder, or build from source as
below.

### Via Docker

The workflow to publish the official image to GitHub Packages
(`ghcr.io/junandia/jugoblog`, multi-arch linux/amd64 + linux/arm64) is
prepared, but the image is not published yet — for now, build it
locally from the official `Dockerfile`. The MariaDB/MySQL database
stays separate; the `/data` volume holds config, uploads, and backups.

```bash
docker build -t jugoblog .
docker run -d --name jugoblog -p 127.0.0.1:8080:8080 \
  -v jugoblog-data:/data jugoblog
```

Then open http://localhost:8080 and follow the installer wizard at
`/install/` (the database host is the name/host of your database
server, not `127.0.0.1` inside the container). A complete compose
example is in
[docs/en/installation.md](docs/en/installation.md#docker--compose).

### From source

You need Go 1.26 or newer.

```bash
go run ./cmd/jugoblog
```

Then open http://localhost:8080. With no database configured, the app
enters the installer wizard at `/install/`, like WordPress's
wp-install. With `DB_*` set (see `.env.example`) and an admin already
present, the public pages are served from the database, the admin is at
`/admin/`, and the publishing API is at `POST /api/posts` (Bearer
token). Environment variables always win over the installer's config
file (`data/config.env`).
Check the server is alive: http://localhost:8080/healthz

```bash
go test ./...   # unit tests
```

Database integration tests: `JUGOBLOG_TEST_DB=1 go test ./...` with the
`DB_*` env vars pointing at a test database.

Migrations run automatically when the app starts (the `migrations/`
folder, recorded in the `schema_migrations` table). Manual bootstrap:
`./jugoblog -seed` with the `ADMIN_PASSWORD` + `API_TOKEN` env vars.
WordPress importer: `cmd/import-wordpress` (read-only against
WordPress). Parity check: `cmd/parity-check`.

Standard, well-maintained dependencies, pinned to versions compatible
with Go 1.26: `github.com/go-sql-driver/mysql` (MySQL driver),
`golang.org/x/crypto` (bcrypt), `github.com/deepteams/webp` (a pure-Go
lossy VP8 WebP encoder/decoder) and `github.com/HugoSmits86/nativewebp`
(lossless VP8L), no cgo or external binary, and
`golang.org/x/image` (image resizing), and `golang.org/x/net` (HTML sanitization). Everything else is the standard
library (`net/http`, `html/template`, `database/sql`).

## MVC structure

```
cmd/jugoblog/main.go            entry point: wire everything up, run the server
cmd/import-wordpress/           read-only importer from WordPress
cmd/parity-check/               URL/content parity check vs WordPress
internal/config/                configuration from environment variables
internal/models/                Model: data structures + data access
internal/views/                 View: HTML templates (embedded in the binary)
internal/views/templates/       layout.html, home.html, ...
internal/controllers/           Controller: HTTP logic per page
internal/routes/                URL list -> controller
web/static/                     CSS/JS/images (embedded in the binary)
migrations/                     versioned SQL migrations
deploy/                         example compose + Nginx (Dockerfile at root)
scripts/                        backup & restore
docs/                           user documentation
```

The flow of one request: routes receive the URL → the controller takes
data from the models → the controller passes the data to the views →
the template renders in the browser.

Adding a new page: create a model (if it needs data), create a template
in `internal/views/templates/`, register its name in `views.New()`,
write the controller method, then register its URL in
`internal/routes/`.

## Version

The current version is **1.1.0** (the `VERSION` file; release builds
embed the version via ldflags). Release binaries are on
[GitHub Releases](https://github.com/junandia/jugoblog/releases), and
the launcher packages are on [npm](https://www.npmjs.com/package/jugoblog)
and [Packagist](https://packagist.org/packages/junandia/jugoblog).
Admins can check for the latest GitHub release from the
**System / Update** menu and install it with a one-click upgrade
(download the official asset + verify sha256 + back up + restart +
automatic rollback if the new binary fails its health check;
linux/amd64 and windows/amd64).

## Documentation

Full documentation is in [docs/en/README.md](docs/en/README.md):
[Installation](docs/en/installation.md) (wizard, manual, Docker, Nginx,
updates, reset), [Admin Guide](docs/en/admin-guide.md),
[API](docs/en/api.md),
[WordPress Migration](docs/en/wordpress-migration.md),
[Monitoring & Alerts](docs/en/monitoring.md), and
[Architecture](docs/en/architecture.md). The original Indonesian
documentation is in [docs/README.md](docs/README.md).

**Reading offline:** a static HTML version of the documentation
(Indonesian + English) is generated in `docs/html/` — open
`docs/html/index.html` in any browser, no server or internet needed.
Regenerate it after editing the Markdown with
`python3 scripts/build-docs-html.py`.

## Contributing

`main` is only for stable releases, `dev` is the development branch and
the source for staging deploys; all features and fixes are committed and
pushed to `dev` only, and `main` is only touched at release time (merge
`dev` into `main`, bump `VERSION`, then tag) or for an emergency hotfix.
See [CONTRIBUTING.md](CONTRIBUTING.md) for the full branch and hotfix flow.

## License

JuGoBlog is licensed under the **MIT License** — see [LICENSE](LICENSE)
(Copyright (c) 2026 Junandia).

Third-party components keep their own licenses and do not become MIT:
the Go dependencies (`github.com/go-sql-driver/mysql` MPL-2.0,
`github.com/deepteams/webp`, `github.com/HugoSmits86/nativewebp`, and `github.com/skip2/go-qrcode`
MIT, `golang.org/x/crypto`, `golang.org/x/image`, `golang.org/x/net`, and
`filippo.io/edwards25519` BSD-3-Clause) and the vendored admin assets
(AdminLTE, Bootstrap, Popper.js, and jQuery MIT; Font Awesome Free with
icons CC BY 4.0, fonts SIL OFL 1.1, and code MIT). Attribution,
versions, copyrights, and each component's obligations are recorded in
[THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md); the vendored assets'
license files are also in `web/static/adminlte/`.
