-- Migration 0004: media library WebP/thumbnail + revisi artikel.
-- Idempotent sebisa mungkin: ADD COLUMN IF NOT EXISTS (MariaDB 10.2+)
-- dan CREATE TABLE IF NOT EXISTS, aman bila sebagian sudah terbentuk.

ALTER TABLE media ADD COLUMN IF NOT EXISTS webp_path VARCHAR(500) NULL;
ALTER TABLE media ADD COLUMN IF NOT EXISTS thumb_path VARCHAR(500) NULL;

CREATE TABLE IF NOT EXISTS post_revisions (
  id                BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  post_id           BIGINT UNSIGNED NOT NULL,
  author_id         BIGINT UNSIGNED NULL,
  title             VARCHAR(255) NOT NULL,
  excerpt           TEXT NULL,
  content           LONGTEXT NOT NULL,
  status            ENUM('draft','scheduled','published') NOT NULL DEFAULT 'draft',
  meta_title        VARCHAR(255) NULL,
  meta_description  VARCHAR(320) NULL,
  focus_keyword     VARCHAR(150) NULL,
  canonical_url     VARCHAR(500) NULL,
  featured_image_id BIGINT UNSIGNED NULL,
  category_id       BIGINT UNSIGNED NULL,
  created_at        TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_post_revisions_post_created (post_id, created_at),
  CONSTRAINT fk_post_revisions_post FOREIGN KEY (post_id)
    REFERENCES posts(id) ON DELETE CASCADE,
  CONSTRAINT fk_post_revisions_author FOREIGN KEY (author_id)
    REFERENCES users(id) ON DELETE SET NULL
) ENGINE=InnoDB;
