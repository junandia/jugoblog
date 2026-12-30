[Bahasa Indonesia](../panduan-admin.md) | **English**

# JuGoBlog Admin Guide

The admin panel uses AdminLTE and lives at `/admin/`. Every admin page
requires login; sessions use HttpOnly + SameSite cookies and forms are
protected by CSRF tokens.

## Login

Open `/admin/login` and enter the admin/author username and password.
Failed login attempts are rate-limited (per IP + username); after
several failures, wait 15 minutes. Log out from the user menu in the
topbar.

If the account has 2FA enabled (see Profile & Security), a correct
password continues to a code page: enter the 6-digit code from the
authenticator app, or one recovery code. The admin session is only
created after a correct code; at most 5 wrong codes are allowed before
you must log in again from the start.

## Dashboard

The dashboard shows article statistics (total, published, draft,
scheduled), category/tag/user counts, and the latest articles. From
the sidebar: Dashboard, Articles, Media Library, Categories & Tags,
Users & Roles, Redirect Manager, Monitoring / Alert, Audit Log,
System / Update, Profile & Security, and a view-site link (some menus
are admin/editor-only; see the role matrix under Users & Roles).

## Managing articles

- **Articles → Write Article**: title, slug (generated from the title,
  editable, must be unique), HTML body with the editor toolbar and
  word count, excerpt, category, tags (comma-separated), author, and
  status.
- **Status**: `draft` (not shown), `published` (shown), `scheduled`
  (appears on its own when the publish time arrives, Asia/Jakarta
  timezone).
- **Delete** always asks for confirmation.
- Scheduled articles whose time has not come yet, and drafts, answer
  404 in public, exactly like an unknown slug.

## Bilingual articles (Indonesian/English)

Every article has a language. Indonesian articles keep the root URLs
(`/{slug}/`); English articles are served under the `/en/` prefix
(`/en/{slug}/`). An English article is paired with its Indonesian
original, so the two are one article in two languages rather than two
unrelated posts:

- Paired pages emit `hreflang` alternate links, telling search engines
  which URL is the Indonesian version and which is the English one.
- The frontend's ID | EN switcher takes a reader straight to the
  paired version of the article they are reading.
- Each version keeps its own title, slug, excerpt, SEO fields, and
  status — an English translation can stay in draft, or be scheduled,
  while the Indonesian original is already published, and vice versa.

A fresh install seeds an example pair — "Halo dari JuGoBlog" and its
English counterpart "Hello from JuGoBlog" — which is the quickest way
to see the pairing, the `/en/` URL, and the switcher in action.
Publishing a pair through the automated pipeline instead is covered in
the [API](api.md) (`language` + `translation_of_id`).

### Auto-translate

The language icon in the article list, or the "Terjemahkan otomatis"
button in the editor, creates a paired **draft** in the other language.
It is never auto-published — you land in the draft editor to review and
fix it first, then publish manually. Title, excerpt, meta
title/description, focus keyword, and the HTML body are translated
(text nodes only; tags, links, images, and attributes are preserved;
`code`/`pre`/`script` blocks are left alone). The draft slug comes from
the translated title (unique per language); category, author, featured
image, and tags are copied. If a counterpart already exists the action
is refused with a clear message (nothing is overwritten). If the
provider fails or its quota runs out, no half-finished draft is
created. Limit: 10 auto-translations per hour per user; every action is
audit-logged. Configure the provider under **System → Translation
Settings** (Pengaturan Terjemahan):

- **MyMemory (default)**: free, no API key, limited daily quota —
  anonymous use gets less; adding an email raises the quota. A long
  article can exhaust the daily quota; wait until tomorrow or switch
  providers.
- **LibreTranslate**: your own self-hosted server; enter its endpoint
  (e.g. `http://localhost:5000`).
- **DeepL / Google Cloud Translation**: official APIs; enter an API
  key. Stored keys are never shown again; leaving the field empty when
  saving keeps the current key; there is a delete-key button.

Env overrides (win over settings): `TRANSLATE_PROVIDER`
(`mymemory`/`libretranslate`/`deepl`/`google`), `LIBRETRANSLATE_URL`,
`DEEPL_API_KEY`, `GOOGLE_TRANSLATE_API_KEY`, `MYMEMORY_EMAIL`.

## Tutorial blocks in the editor

Below the HTML toolbar is a **Tutorial Blocks** row: **Code**,
**Info**, **Warning**, **Danger**, **Tips**, **Steps**, **Table**,
**Checklist**, **CTA**, and **YouTube** buttons. Click one to insert
an editable template at the cursor (selected text becomes the initial
body where it fits), then edit the text right in the editor. The
**Block Preview** button renders the article body, and the theme
picker next to it switches the preview between the
News/Minimal/Dark/Magazine themes. Every block is consistent across
all four themes and responsive on mobile; older articles without
blocks are unchanged.

- **Code**: language label + **Copy** button + self-hosted syntax
  highlighting (no CDN). Code content is always plain text — a
  `<script>` inside a code block shows as text, never runs.
- **Callouts** (Info/Warning/Danger/Tips) and numbered **Steps**.
- Responsive **Table** (horizontal scroll on narrow screens) and a
  **Checklist** readers can tick (the author's initial ticks come
  from the `checked` attribute; ticks are not saved to the server).
- **CTA**: call-to-action button; the URL must be `http`/`https` or
  an internal path — other schemes (`javascript:`, `data:`,
  `//other-host`) are stripped by the sanitizer.
- **YouTube lite**: paste a video URL/ID (the ID must be 11
  characters). Visitors see a thumbnail first; the
  `youtube-nocookie` iframe is only created after the thumbnail is
  clicked, with no autoplay. Old YouTube iframe embeds automatically
  become this lite form; embeds other than YouTube/Vimeo are refused.

Block markup uses `jb-*` classes that pass the allowlist sanitizer;
other classes, arbitrary `data-*` attributes, scripts, and event
handlers are still stripped on save and on render.

## Featured image & uploads

In the article form, upload a featured image (type and size are
validated on the server) and fill in its **alt text** — alt text
matters for SEO and accessibility. Images are stored in the uploads
folder and served at `/uploads/...`. Besides uploading a new one, the
featured image can be picked from the **Media Library** through the
thumbnail picker in the article form (the "No featured image" option
detaches it); a new upload wins over the picker selection.

## Media Library

The **Media Library** menu (`/admin/media`) shows every image
(thumbnail, name, size in KB, dimensions, alt text, date), uploads new
images, edits alt text inline, and deletes with confirmation. Deleting
media also deletes its local original + WebP + thumbnail + all variant files and
detaches the featured/OG image references of articles using it. For
imported media whose file is external, only the data row is deleted.

Every jpg/png/webp upload automatically gets derivatives in the same
folder: a **main WebP** (max 1600px wide, never upscaled),
**responsive variants at 320/640/960/1280px** (only those narrower
than the original), and a **thumbnail**. Compression is chosen per
image: the lossy q80 WebP encoder (VP8) is always a candidate,
lossless (VP8L) also competes for PNG/GIF/WebP/alpha images, the
smallest result wins, and the chosen format is recorded
(`webp-lossy`/`webp-lossless`). On a real 1920×1280 photo, the 1280
lossy q80 variant is 220 KB (PSNR 36.2 dB) vs 251 KB for JPEG q82
and 1,426 KB lossless — photos no longer balloon like they did in
the lossless-only era. Every encode is verified by decoding it back
before it is accepted.

The frontend uses those variants through context-correct
`srcset`/`sizes` (cards, hero, featured image, and in-article images
that come from the media library are enriched automatically), with
`width`/`height` against CLS. The LCP image (home hero and article
featured image) is preloaded with `fetchpriority="high"`; everything
else uses `loading="lazy"`. Older media without variants keep
displaying through the main WebP/original as before.

Older media can get variants via the **Regenerate Older Media
Variants** button on this page (or the per-item button): one click
processes up to 200 media you may access (authors only their own,
admins/editors all), originals are never modified, the process is
safe to re-run, and a **savings report** is shown afterwards
(original vs main WebP vs the 640px card variant, per media and in
total). Imported external media are skipped with a note. Animated
GIFs are stored as-is with no derivatives, so the animation stays
intact.

## Article revisions

Every article update through the admin editor saves a snapshot of the
state **before** the change as a revision (the last 20 per article;
older ones are deleted automatically). The revision list appears under
the edit form (time, author, title at the time, status) with **View**
and **Restore** buttons. Restoring applies the chosen revision's
content and saves the current state as a new revision, so a restore
can itself be undone. Slug, type, author, publish date, and tags do
not change on restore. New articles and articles created through the
API do not create revisions.

## Table of contents, search, related articles (automatic)

There is nothing to configure by hand: an article with at least 3
**H2/H3** headings automatically shows a **Table of Contents** box
above the article body (clicking scrolls smoothly to the heading; H3
entries are indented). Use clear headings so the table of contents
reads well. Visitor search (`/cari/`) searches the title, excerpt, and
body of published articles, ordered by relevance — very short words
(1–2 letters) can still be searched. The **Related Articles** block
under an article is chosen automatically from the same category/tags
and title similarity (max 4), so filling in the right category + tags
makes the recommendations more relevant.

## Per-article SEO

The article form provides meta title, meta description, focus keyword,
OG image, and canonical URL. All of them render in the article page's
`<head>`. The sitemap (`/sitemap.xml`), the Google News sitemap
(`/sitemap-news.xml`, last 2 days of articles), robots, ads.txt, the
main RSS (`/feed/`), and per-category/tag/author RSS
(`/kategori/{slug}/feed/` etc.) are generated automatically from
published articles — nothing extra to fill in. For a
paired bilingual article, the `hreflang` alternates are emitted
automatically as well — there is nothing extra to fill in.

The **SEO Checker** panel beside the editor gives a 0–100 score that
updates live as you type, following Junandia's article standard: the
focus keyword in the title/slug/meta/opening content, SEO title length
(30–60 characters), meta description 120–160 characters, 800–1000
words, tidy H2/H3 headings, an FAQ section where it fits, image alt
text, a featured image, at least 2 internal links, outbound links, a
short slug, and simple readability (average sentence/paragraph
length). Each check is pass, suggestion, or needs work — the score is
advice only and never blocks saving or publishing. Below it are the
**Internal Link Suggestions**: other relevant published articles (same
category/tags, similar title/focus keyword) with the reason they are
relevant; click **Insert** to link one at the cursor position in the
content (selected text becomes the anchor), or **Copy URL** to paste
it manually. The article itself and drafts are never suggested.

Structured data JSON-LD is automatic too, with nothing extra to fill
in: articles get `BlogPosting` + breadcrumbs (title, description,
featured image, publish/update dates, author, category, tags), the
homepage gets `WebSite` + search, and pages and archives get their
respective types. `FAQPage` only appears when the article body really
follows a clear question-and-answer pattern — at least two headings
(H2/H3) ending in a question mark, each followed by an answer
paragraph, or a section titled FAQ/Q&A with similar pairs. The image
sitemap at `/sitemap-images.xml` contains the featured images and
in-content images of published articles; fill in image alt text so it
is carried over as the title/caption.

## Categories, tags, authors

The **Categories & Tags** menu (admin/editor): add/delete categories
and tags. The author is chosen per article in the form; user accounts
are managed in the **Users & Roles** menu (admin-only, next section).
The author slug determines the archive URL `/author/{slug}/`,
categories `/kategori/{slug}/`, tags `/tag/{slug}/`.

## Article series / learning paths

The **Seri Artikel** (article series) menu (admin/editor) creates an
ordered tutorial series (title, slug, language, description). Assign
an article to a series from the article form (**Seri Artikel** +
**Nomor Bagian** / part number; empty/0 appends it as the next part).
An article belongs to at most one series and may have none; the series
language must match the article language. Authors may assign an
existing series to their own articles, but only admin/editor can create
a series.

Readers see a series box on the article (part list, "Part X of Y"
position, previous/next part links) and the series archive
`/seri/{slug}/` (English: `/en/series/{slug}/`) ordered by part number.
Draft/unpublished parts stay hidden from the box and archive until they
publish. Part order can be adjusted in bulk on the series edit page.
Category archives link to series with published articles in that
category, and series archives are included in the sitemap. Deleting a
series keeps its articles; they simply become series-less.

## Author box & author profiles (E-E-A-T)

Every article shows an **author box** below the content: photo/avatar
(from the Media Library; without a photo an initial circle is shown),
bio, expertise/topics, website/social links, more articles by the
same author, and a link to the author page. The author page
`/author/{slug}/` (English: `/en/author/{slug}/`) shows the same
profile in rich form plus the article list, with `ProfilePage` +
`Person` schema (`sameAs` only contains https links actually
entered, `knowsAbout` comes from the expertise list). **Author email
is never shown publicly** or included in schema.

Author profiles are edited in two places:

- **Users & Roles** (admin): the add/edit user form, **Profil Author
  Publik** (public author profile) section — avatar (pick from the
  Media Library), Indonesian + English bio (empty English falls back
  to the Indonesian bio), comma-separated expertise per language, and
  Website/LinkedIn/GitHub/Instagram/X/YouTube links.
- **Profile & Security** (every role): the **Profil Author Publik**
  section for your own profile, including display name. Authors can
  only change their own profile and pick an avatar from their own
  media; role, email, and active status remain admin-only.

Every field is optional: empty means not shown, and a completely
empty profile still renders cleanly (initial + name + article list,
no invented `sameAs`). Links must be `https://`; `http://` or other
forms are rejected on save. Profile changes invalidate the public
page cache immediately. Author pages enter the sitemap only for
languages where the author has published articles.

## Users & Roles

The **Users & Roles** menu (`/admin/users`, admin-only) lists every
user — username, display name, email, role, active/inactive status,
2FA status, article count, and last login — plus an **Add User** form
(username, name, email, role, password of at least 10 characters).
Click **Edit** to change name/email/public author profile/role/active status, **reset
the password** (all of that user's sessions are deleted at once), or
**delete the user**. Username and slug cannot be changed, so author
URLs stay stable. Passwords are stored as bcrypt hashes and are never
shown again.

Server-enforced safeguards:

- You cannot delete, demote, or deactivate your own account.
- The last active admin cannot be deleted, demoted, or deactivated —
  promote another admin first.
- Deleting a user who still has articles requires choosing who the
  articles are reassigned to; the articles themselves are kept.
  Revisions, media, and audit entries of the deleted user become
  anonymous.
- An **inactive** user cannot log in, and existing sessions stop
  working immediately (sessions are deleted on deactivation).
- Every add/edit/password-reset/delete action is written to the
  Audit Log.

Permission matrix per role (enforced server-side, not just by hiding
menus):

| Capability | Admin | Editor | Author |
|---|---|---|---|
| Dashboard & article list | all articles | all articles | own articles only |
| Create/edit/delete articles | all, may publish & schedule | all, may publish & schedule | own only, always draft |
| Auto-translate & revisions | all articles | all articles | own articles only |
| Media Library | all media | all media | own uploads only |
| Categories & tags | yes | yes | no (existing tags may be picked) |
| Redirect Manager | yes | no | no |
| Monitoring / Alert | yes | no | no |
| System / Update / Translation | yes | no | no |
| Users & Roles | yes | no | no |
| Audit Log | yes | no | no |
| Own profile & 2FA | yes | yes | yes |

An author who tries to open a menu, article, or media item outside
their rights gets a **403**, and a publish/schedule status forced
through the form is still saved as a draft under their own name.

## Redirect Manager

The **Redirect Manager** menu (`/admin/redirects`): list, add, edit,
and delete old-URL redirects. The source path must start with `/`
(e.g. `/old-slug/`), the target may be an internal path or a full
`https://` URL, and the status is **301** (permanent, for a slug that
moved) or **302** (temporary). The system automatically rejects: loops
(A → B → A), sources that conflict with an existing
article/page/category/tag/author slug, duplicate sources, and system
paths (`/admin`, `/install`, `/api`, etc.). The **Hits** and **Last
accessed** columns show which redirects visitors or search engines
still use — do not delete one whose hits keep rising. Active redirects
work immediately with no restart, and cached public pages are dropped
automatically whenever a redirect changes.

The public page cache runs automatically (homepage/articles/archives
for anonymous visitors, ETag + CDN-ready headers) and invalidates
itself whenever articles/categories/tags/media/settings change; there
is no button for the admin to press.

## API token

The initial API token is shown once on the installer's success page.
The token is used by the automated publishing pipeline through
`POST /api/posts` (see the [API](api.md)). Only the token's SHA-256
hash is stored in the database. A new token is created by the server
operator with `API_TOKEN=... ./jugoblog -seed`; an old token with the
same name is replaced. Scoped tokens for REST API v1, MCP, and outgoing
webhooks are managed under **API / Webhook** (create, revoke, scopes +
owner); see the [API](api.md) REST API v1 section.

## System: version, updates, refresh, reinstall

The **System / Update** menu (admins only) contains:

- **Version & Updates** — the installed version and a Check for
  Updates button against GitHub Releases. When a new version exists,
  its release notes, link, and an **Upgrade to vX** form appear here:
  tick the confirmation + re-enter the admin password, and JuGoBlog
  downloads the official asset, verifies its sha256, backs up the
  database + old binary, installs the new binary, and restarts itself;
  a failed health check means automatic rollback to the old version.
  Platforms other than linux/amd64 and windows/amd64 are not supported
  by the one-click upgrade (manual update by the operator). The repo
  is public, so no token is required; `GITHUB_TOKEN` is optional, for
  rate limits. Details and the Windows/service-manager limitations are
  in the [Installation](installation.md#updating) documentation, under
  Updating.
- **Repair / Refresh Installation** — re-runs the migrations and makes
  sure the base category/settings are complete. Articles and users are
  not deleted; it is safe to repeat, for example after a version
  update.
- **Clean Reinstall (Reset Site)** — returns the site to the
  installation wizard from zero. An automatic database backup is
  mandatory first (stored in `data/backups/` on the server; if the
  backup fails, the reinstall is cancelled), and typing `REINSTALL`
  plus re-entering the admin password are required. Afterwards the
  admin session ends and `/install/` opens again. The installer itself
  never needs deleting by hand: it is embedded in the binary and locks
  automatically once installed.

- **Object-storage backup** — configuration status for automatic
  encrypted backups to S3/R2, a **Back Up Now** button, and one-click
  restore (type `RESTORE` + admin password). The `BACKUP_S3_*` and
  `BACKUP_ENCRYPTION_KEY` env values are set by the operator on the
  server, not from admin; without them the panel honestly shows
  "not configured". Details: [Architecture](architecture.md).

## Profile & Security: 2FA

The **Profile & Security** menu (`/admin/profile`) shows my account
and the **two-factor authentication (2FA)** status:

- **Start Enabling 2FA** shows a QR code + a manual secret for an
  authenticator app (Google Authenticator, Authy, etc.). 2FA is **not
  active yet** until the first 6-digit code is verified; the setup
  secret expires in 10 minutes and can be cancelled.
- Once active, **10 recovery codes** are shown **once** — save them in
  a password manager or on paper. Each code can be used only once to
  log in if the phone is lost. Only their hashes are stored in the
  database, so the codes cannot be seen again after the page closes.
- **Regenerate Recovery Codes** and **Disable 2FA** both require the
  password + a current 2FA/recovery code. A TOTP code that has already
  been used cannot be reused (anti-replay); wait for the next code.
- 2FA is per-account and optional; other accounts are unaffected.

## Audit Log

The **Audit Log** menu (`/admin/audit`, admins only) records who did
what: successful/failed logins, 2FA logins, logouts, articles
created/edited/published/deleted, revision restores, media
uploads/deletes/alt edits, categories/tags created/deleted, redirects
created/edited/deleted, account-security changes (2FA on/off, recovery
code regeneration), update checks, one-click upgrades
(started/succeeded/failed/rolled back), and installation refreshes.
The table can be filtered by action and searched by
username/object/detail, 50 rows per page. Passwords, 2FA secrets, and
recovery codes never enter the audit log. An honest note: a **clean
reinstall** deletes the whole database including the audit log, so
that event is recorded in the server log (with the backup file name),
not in the audit table.

## Monitoring & Alerts

The **Monitoring / Alert** menu (`/admin/monitoring`, admins only)
shows database status, version, uptime, 1-hour/24-hour error rates,
average/approximate-p95 latency, and the most recent 5xx requests. On
the same page the admin configures the **webhook alert** (a JSON POST
to a URL of their choice, an optional secret header that is never shown
again, a default threshold of 5 5xx errors within 5 minutes, anti-spam
cooldown, a Test Alert button) and the **noindex** toggle for staging
mode. A staging environment always forces noindex whatever that toggle
says. If the application process dies entirely, internal alerts cannot
be sent — set up an external monitor that hits `/healthz` for down
detection. Full details: [Monitoring & Alerts](monitoring.md).

## Safe habits

- A unique, strong admin password; do not reuse another service's
  password.
- Enable 2FA for admin accounts and keep the recovery codes somewhere
  safe.
- Do not share the API token in chat/documents; keep it in a password
  manager.
- A test (staging) environment is always noindex; do not use it to
  write the public site's content.

## Comments and anti-spam

Posts accept comments and one level of replies. Use **Comments** in the admin to moderate (approve/hold/spam/trash/delete), enable or disable comments, and choose pre-moderation. Local anti-spam uses a honeypot, a limit of 5 comments per 10 minutes per IP address (IPs are stored hashed), and a link/spam-word heuristic score; high scores go to Spam. Commenter email addresses are never shown publicly.

## Internal analytics and A/B tests

**Analytics / A-B** shows aggregate 30-day pageviews, unique visitors, and top pages. There are no tracking cookies and raw IPs are not stored: visitors are hashed with a daily salt and bots are excluded. Title/thumbnail A/B tests split visitors 50/50 deterministically without cookies, record impressions/clicks per variant, and the winner chosen by the admin is applied as the post title.

## Content quality & internal link audit

The **Content Audit** menu (`/admin/content-audit`, admin/editor; authors are refused because the report covers every author's articles — authors see their own article score in the editor SEO checker) scans **all published articles** and gives each a 0-100 quality score. It checks: too few words (target 800-1000; under 300 counts as thin content), missing featured image, missing meta description (empty excerpt too = needs work; excerpt present = suggestion), missing FAQ section, missing/too few internal links (target at least 2), empty in-content/featured image alt text, exact duplicate titles, duplicate meta title/description, duplicate focus keywords across articles (per language; empty keywords never count), orphan articles (no other published article links to them), stale articles not updated for over 6 months (from the actual `updated_at`), and titles/content similar to another article (title token similarity >= 70% or 5-word content shingle similarity >= 50%; exact titles are reported as duplicates, not similarity).

The site-wide summary shows total articles, average score, problem/healthy counts, a per-language breakdown, and affected-article counts per issue type. Indonesian and English articles are assessed separately: internal links, orphans, duplicates (including focus keywords), and similarity only count **within the same language** — cross-language links do not count. The article list can be filtered by language/issue type/category/author/title-slug search (combined) and sorted (worst score first by default; longest-since-updated is also available), each row lists its issues, a **Last updated** marker from `updated_at` (stale articles flagged red), the focus keyword, and **Edit**/**View** links, and the summary exports to **CSV/JSON** following the active filter (CSV includes the focus keyword and last-updated date).

For orphan articles or articles with fewer than 2 outbound internal links, the audit row shows **relevant link suggestions** (same category, shared tags, title similarity; only published same-language articles not already linked) with a one-click **Insert** button. The link is added as a **Related reading:** paragraph at the end of the article (further inserts join the same paragraph; existing links are never duplicated), no other content changes, the body still passes the sanitizer, and a revision of the pre-change state is saved first so it can be restored from the editor. For orphans the button inserts an inbound link from the chosen relevant source article. Only admins/editors can insert (authors are refused), and nothing is ever linked automatically — every insert is the click itself. The score is advice only and never blocks saving/publishing; drafts and pages are not audited.

## Broken link monitor & 404 log

The **Monitor Link & 404** menu (`/admin/link-monitor`, admin/editor; authors are refused) shows two lists: broken links in published articles and the top public 404 log. The 404 log is aggregated per host+path (hit count, last referrer without query, first/last seen) and **never stores raw IPs**; bot probes such as `/.env` and `/wp-login.php` are not recorded. From a 404 row, an admin creates a **one-click 301 redirect** to a target suggested by slug similarity (editable before saving), and the log entry is marked resolved; editors can ignore/mark resolved but cannot create redirects (same as the admin-only Redirect Manager).

Broken-link scanning runs **automatically every week** and can be started manually with the **Pindai Broken Link Sekarang** (Scan Broken Links Now) button. Every `<a href>` in published articles is checked: internal links are matched against paths the app actually knows (published posts/pages, archives, forms, products, media, existing redirects), external links are checked with HEAD/GET behind an SSRF guard (public IPs only, ports 80/443, at most 300 unique external URLs per scan). Only HTTP 404/410 counts as **broken**; timeouts, 401/403/429, 5xx, and DNS/TLS failures are recorded as **unknown** ("tidak dapat dipastikan") so false positives are never reported as broken. Links that recover are marked resolved automatically on the next scan.

Each broken link can be **fixed in one click**: the href in the article is replaced with the suggested target (editable), a pre-change revision is saved, or — admin only, internal links — a 301 redirect is created from the broken path. Rows can also be ignored (hidden from the open list and preserved across scans), marked resolved, or reopened. Resolved/ignored logs older than 180 days are pruned automatically.

## Reader search insights

The **Wawasan Pencarian** (Search Insights) menu (`/admin/search-insights`, admin/editor; authors are refused) records the keywords readers search for in site search (`/cari/` and `/en/cari/`), aggregated per normalized keyword + language + host together with result counts: how often it was searched, how often it returned nothing, the last result count, the average result count, and first/last searched. **Raw IPs and user agents are never stored.** Bot/crawler searches and logged-in users (admin/editor/author) are not recorded, so your own test searches do not pollute the report; only the first results page counts (pagination is not a new search), refreshing the same keyword from the same visitor within a minute counts once, and keywords resembling an email/URL/token/long number (phone/OTP/account number) plus overly long queries are discarded before recording.

The page shows a summary, a **Pencarian Hasil Kosong — Celah Konten** (zero-result searches — content gaps: what readers look for but no article covers yet) list, and **Kata Kunci Teratas** (top keywords), with language (all/Indonesian/English) and last-searched period (7/30/90 days/all) filters. The **Buat Draft dari Kata Kunci** (Create Draft from Keyword) button creates a draft article in one click: initial title from the keyword, language following the keyword, author set to the logged-in user, a unique anti-duplicate slug, then opens the editor; clicking again reopens the same draft instead of creating a duplicate.

Recording can be **turned off** at any time from the same page (existing data stays visible). **Retention** defaults to 90 days (adjustable 7–730 days): keywords last searched beyond the retention are deleted automatically on a schedule, or immediately via **Purge Lewat Retensi Sekarang**; each row can be deleted individually, and **Hapus Semua Data** clears the whole report.

## Affiliate links + automatic disclosure

> **AdSense recovery warning:** this feature is **FULLY OFF BY DEFAULT** and must stay off while the site is in AdSense recovery/review. Showing affiliate links during that period risks worsening the content assessment and delaying recovery. When in doubt, leave it off.

The **Tautan Afiliasi** (Affiliate Links) menu (`/admin/affiliate`) manages `/go/{slug}/` shortlinks to affiliate target URLs. Roles: **admins manage** (create/edit/delete links, per-link active toggle, turning the feature on/off, CSV export, manual target checks), **editors view the list and insert** links from the Affiliate Links panel in the post editor, **authors are refused** (403, no picker).

While the feature is **off** (the initial state, with no setting stored): `/go/{slug}/` answers **404** (no redirect, and Redirect Manager rules cannot revive it), the disclosure block **is not shown**, and `/go/...` anchors in article bodies **are not displayed as links** (anchor text only; stored content is unchanged). Admins may prepare the link list while it is off — no affiliate link is shown publicly. Turning the feature on is a manual admin action requiring **explicit confirmation**: ticking the AdSense-recovery statement **and** typing the exact confirmation text shown; without both, the server refuses and the feature stays off. Turning it off again takes effect immediately.

While the feature is **on**: active shortlinks redirect with **302** (not 301, so targets can be changed/disabled any time) to a target URL that must be **https** on a public host — `http`/`javascript:`/`data:` schemes, credential-bearing URLs, and local/private hosts are rejected on save. Clicks are recorded **aggregated per link per day** (Asia/Jakarta) with **no raw IPs/user agents**; bot and logged-in clicks are not counted, and repeated refreshes from the same visitor within a minute count once. Articles containing an active affiliate link automatically get `rel="sponsored nofollow noopener"` on the anchor and a **bilingual disclosure block** above the article body (Indonesian/English following the article language). Inactive links and unknown slugs still 404 and are not displayed as links in articles.

Target URLs are also **scanned by the broken link monitor** (weekly + the Check Target URLs Now button) with the same SSRF-guarded checker: only 404/410 counts as broken, everything else is unknown; the last check status is shown in the affiliate list and the scan summary. `/go/...` anchors in articles that are not active (feature off/inactive link/unknown slug) are reported by the monitor as problem links. The **CSV export** (admin only) contains slug, shortlink, label, target URL, active status, total/today clicks, last check status, and note.

## IndexNow

The **IndexNow** menu (`/admin/indexnow`, admin only) automatically pings IndexNow participating search engines — Bing, Yandex, Seznam, Naver, Yep, and others through the shared `api.indexnow.org` endpoint — whenever a post/page is **published, changed, unpublished, or deleted**, so those engines learn about changes sooner. **Google does not support IndexNow**: these pings do not speed up Google indexing; for Google keep using the sitemap + Search Console.

Click **Buat Kunci & Aktifkan** (Create Key & Enable) to generate your own random key (no signup with any service needed). The key is stored in site settings and served verbatim at `/{key}.txt` in the site root as proof of host ownership; the IndexNow page shows the key and its key-file link for owner verification (which is why this menu is admin-only). **Rotasi Kunci** (Rotate Key) replaces the old key immediately. IndexNow can be **disabled** at any time from the same page; queued URLs are not sent while disabled.

Pinged URLs are the bilingual canonical URLs (`/{slug}/` and `/en/{slug}/` from `SITE_URL`). Drafts, pending-review, and approved-but-unpublished posts are **never pinged**; scheduled posts ping at their publish time (if cancelled/deleted before publishing, their queue entry is cancelled without a ping). Changing a published post's slug/language pings the old URL as removed plus the new URL; unpublishing or deleting a published post pings its URL once as removed. Every write path is covered: the admin editor, the editorial workflow, the API, and MCP.

Sending runs through a database queue (rapid changes to the same URL are deduplicated) that a per-minute worker sends as a batch, or immediately via the **Kirim Antrean Sekarang** (Send Queue Now) button. Network/429/5xx failures retry with a bounded backoff (max 5 attempts, 1/5/15/60 minute delays); permanent 400/403/422 rejections are logged as failed without retry. The IndexNow page shows the pending queue (URL, action, attempts, next send time, last error) and a **per-URL result log** (time, sent/failed, HTTP status, short detail — the key is never written there; logs are kept 90 days).

On **staging/noindex IndexNow is fully off**: no queueing, no sending, and the key file answers 404, whatever the admin setting says. The same applies when no key exists yet, IndexNow is disabled, or `SITE_URL` is still a local host (localhost). The sending endpoint defaults to the official one; the `INDEXNOW_ENDPOINT` env is only for local tests/mocks.

## Automatic OG image

A post/page with **neither a manual OG image nor a featured image** automatically gets a fallback share image for Facebook/X/WhatsApp: a navy-teal **1280×720** PNG with a category badge, a large title (auto-wrapping; very long titles are trimmed neatly with an ellipsis), and the site name, with no faces. It is used as `og:image`, `twitter:image`, and the BlogPosting JSON-LD image, served from `/og/{slug}.png` (English posts at `/en/og/{slug}.png`) **for published posts only** — drafts/unpublished posts answer 404 so a draft title never leaks.

The priority is strict: **manual OG > manual featured > automatic image**. In the post editor, the **Gambar OG Otomatis / Automatic OG Image** card shows a live preview following the title/category/language being typed (including unpublished drafts; the preview requires login and is never cached), which source is currently active, and a **manual OG** picker from the media library to override the fallback at any time (choose "Tanpa OG manual" to go back to featured/automatic). This generator is **a fallback only, not a replacement for a main image** (e.g. a Canva design) — for important posts, still set a manual featured/OG image.

The image is deterministic (same title/category/site name = same bytes) with an ETag and a hash-versioned URL (`?v=...`): changing the title or category automatically changes the image URL so old caches are invalidated, and a matching versioned URL may be cached as immutable. The fonts are Go Bold/Regular embedded from `golang.org/x/image` (BSD-3-Clause, see `THIRD-PARTY-NOTICES.md`); emoji/non-Latin scripts are dropped from the image, while Indonesian Latin text renders normally.

## Newsletter and scheduled sharing

The footer newsletter form uses double opt-in: new subscribers stay pending until they click the email confirmation link, and can leave via the unsubscribe link. **Newsletter / Share** configures SMTP (or `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` env vars), scheduled campaigns including a latest-10-posts digest, and scheduled social shares through your own webhook (`SOCIAL_WEBHOOK_URL`, `SOCIAL_WEBHOOK_SECRET`). Without SMTP/webhook configured, sends are marked failed with a clear reason — never claimed as sent. JuGoBlog does not register provider accounts for you.

## Themes and multi-site

**Tema / Multi-site** (Themes / Multi-site): pick a built-in theme (berita/news, minimal, gelap/dark, majalah/magazine) and accent colour without touching core code; changes apply to the frontend immediately (page cache is cleared automatically), and theme preview links work only for signed-in admins.

**Editor CSS & HTML** menu (admin only, WordPress-Customizer style): **Additional CSS** is applied after the theme CSS (50 KB max; `@import`, external `url()`, `expression()`, and `javascript:` are rejected for safety), plus **custom HTML** after the header, before the footer, and before `</body>` with `{{site_title}}`, `{{site_description}}`, `{{year}}`, `{{lang}}`, and `{{home_url}}` placeholders. HTML is sanitized with the same allowlist as post content — scripts and event handlers do not pass. Includes preview without saving, reset to defaults, history of the last 5 CSS versions, and audit logging of every change. Multi-site: point an extra host at the same binary, register the host with its own title/theme, then assign posts to it — extra sites only show assigned posts, the main site shows everything.

## Membership, paywall, coupons

The `/membership` landing page handles member sign-up/sign-in and plan subscriptions. **Membership** in the admin manages plans, discount coupons, per-post paywalls (free paragraphs for non-members), orders, and members. Payment uses your own gateway link (`{order}`/`{amount}` template) with an HMAC-signed webhook callback, or manual paid marking by an admin; without payment settings orders stay pending and are never claimed paid.

## Portable import/export and PWA

**Import / Export** downloads portable JSON (posts, pages, categories, tags; no passwords/tokens/secrets) and imports it back with slug+language upserts so round-trips never duplicate. The frontend is a PWA: installable, previously opened articles readable offline, admin/API never cached by the service worker.

## Digital products and donations

**Produk / Donasi** (Products / Donations): add products with your own buy links (e.g. Lynk.id), the catalog shows at `/produk`, and buy-button clicks are recorded before redirecting. The `/donasi` page uses your official donation link and/or QRIS image. JuGoBlog does not create Lynk accounts/products/QRIS for you.

## Contact form and form builder

**Formulir / Kontak** (Forms / Contact, admin only, because submissions contain senders' personal data). The built-in contact form lives at `/kontak/` (English `/en/contact/`, linked as Kontak/Contact in the header and footer) with name, email, subject, and message fields; its title, description, fields, and thank-you message are editable, and it can be deactivated but not deleted. Custom forms live at `/form/{slug}/`: create a form, then manage its fields on the edit page (text, email, phone, URL, number, date, textarea, select/radio choices with one option per line, and consent checkbox; required flag, placeholder, help text, order). Every value is re-validated server-side per field type.

Each submission is stored as a copy in **Kiriman Formulir** (filter by form/status, mark read, delete individually, reply by email) and forwarded to the admin email through the same SMTP as the newsletter, with the sender's email as Reply-To. The notification address can be set per form; empty falls back to the general form setting, then the SMTP from address. Without SMTP configured, submissions are still stored and their email status is recorded honestly in the inbox — never claimed as sent. After sending, visitors see a thank-you page with your message.

Built-in anti-spam is always on: a hidden honeypot and a limit of 5 submissions per 10 minutes per network (IPs are stored only as hashes). Cloudflare Turnstile captcha is optional: it activates only when you enable it and enter your own site key + secret key in the form settings; otherwise no external service is loaded. Submission retention (180 days by default) deletes old submissions automatically on a schedule and can also be run manually from the inbox.
