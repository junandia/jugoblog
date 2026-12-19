[Bahasa Indonesia](../migrasi-wordpress.md) | **English**

# Migrating from WordPress to JuGoBlog

The goal of the migration: every URL, all the content, and the site's
SEO signals stay exactly the same after the move. The source WordPress
site is not modified during the process; the importer only reads.

## Importer

`cmd/import-wordpress` reads the WordPress database **read-only** and
writes to the target JuGoBlog database:

- published articles and pages, categories, tags (slugs preserved
  exactly), and authors (slug from the WordPress nicename);
- featured image URL + alt text from the attachment metadata;
- Yoast SEO fields: meta description, focus keyword, SEO title.

Configuration is via environment variables: `WP_DB_HOST`, `WP_DB_PORT`,
`WP_DB_NAME`, `WP_DB_USER`, and `WP_DB_PASSWORD` for the WordPress
source, and `DB_*` for the JuGoBlog target. The importer is
idempotent: running it twice does not duplicate data. For now the
physical image files are still served from the WordPress uploads URLs;
it is their metadata that moves.

Imported content arrives as Indonesian articles at their original root
URLs (`/{slug}/`) — that is what keeps the existing indexed URLs
intact. English versions can be added afterwards as paired articles
under `/en/` (see the [API](api.md) for the `language` and
`translation_of_id` fields); adding them does not change the imported
Indonesian URLs.

## Parity check

`cmd/parity-check` compares WordPress against JuGoBlog: the counts of
articles, pages, categories, and tags, plus a sample of old URLs
(status 200, title, meta, image). URLs that changed are handled with
301 redirects through the `redirects` table. Parity only counts as
passing when the numbers match and the sampled URLs open the same
content — not merely when the importer finishes without an error.

## Pre-launch checklist

- [ ] Content and URL parity proven from the WordPress sitemap, not a
      random sample.
- [ ] No `noindex` carried over to the public vhost; canonicals point
      at the public domain.
- [ ] Ad code + `ads.txt` (if used) identical to the old site.
- [ ] Admin, editor, uploads, and scheduling proven in a test
      environment.
- [ ] Backups of both WordPress and JuGoBlog made **and** their
      restore tested.
- [ ] A light load test passes and `/healthz` is green.
- [ ] A rollback plan is ready: the old WordPress stays intact during
      the trial, so the reverse proxy can be pointed back at WordPress
      if something goes wrong.
- [ ] The cutover window is chosen at a low-traffic hour.
