-- Migration 0009: multi-bahasa / bilingual (kartu #44).
-- Artikel punya bahasa (id = utama di path biasa, en = prefix /en/)
-- dan pasangan terjemahan lewat translation_group_id yang sama.
-- Artikel lama/importer default 'id' tanpa pasangan.
-- Slug unik per bahasa, jadi slug yang sama boleh dipakai versi id
-- dan en (mis. /halo/ dan /en/halo/).

ALTER TABLE posts
  ADD COLUMN IF NOT EXISTS language CHAR(2) NOT NULL DEFAULT 'id' AFTER type,
  ADD COLUMN IF NOT EXISTS translation_group_id BIGINT UNSIGNED NULL AFTER language;

ALTER TABLE posts DROP INDEX IF EXISTS slug;
ALTER TABLE posts
  ADD UNIQUE INDEX IF NOT EXISTS uq_posts_language_slug (language, slug),
  ADD INDEX IF NOT EXISTS idx_posts_language_status (language, status, published_at),
  ADD INDEX IF NOT EXISTS idx_posts_translation_group (translation_group_id);
