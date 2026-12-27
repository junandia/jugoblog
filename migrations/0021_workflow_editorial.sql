-- Migration 0021: workflow editorial + kalender konten (kartu #61).
-- Status artikel bertambah 'pending' (menunggu review) dan
-- 'approved' (disetujui) di antara draft dan scheduled/published.
-- Author hanya boleh draft/pending; approved/scheduled/published
-- hanya editor/admin (ditegakkan server-side di semua jalur tulis:
-- form admin, API, MCP). Status pending/approved tidak pernah
-- tampil publik (query publik tetap hanya published/scheduled
-- yang waktunya tiba).
-- reviewer_id: editor/admin yang ditugaskan me-review artikel;
-- user terhapus -> penugasan lepas (SET NULL), artikel tetap ada.
-- editorial_comments: komentar internal per artikel untuk diskusi
-- author/reviewer; tidak pernah tampil di frontend/API publik,
-- ikut terhapus bila artikel dihapus (CASCADE), penulis komentar
-- yang terhapus jadi anonim (user_id SET NULL).

ALTER TABLE posts
  MODIFY COLUMN status ENUM('draft','pending','approved','scheduled','published')
    NOT NULL DEFAULT 'draft';

ALTER TABLE post_revisions
  MODIFY COLUMN status ENUM('draft','pending','approved','scheduled','published')
    NOT NULL DEFAULT 'draft';

ALTER TABLE posts
  ADD COLUMN IF NOT EXISTS reviewer_id BIGINT UNSIGNED NULL AFTER author_id,
  ADD INDEX IF NOT EXISTS idx_posts_reviewer (reviewer_id);

ALTER TABLE posts
  ADD CONSTRAINT fk_posts_reviewer FOREIGN KEY (reviewer_id)
    REFERENCES users(id) ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS editorial_comments (
  id         BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  post_id    BIGINT UNSIGNED NOT NULL,
  user_id    BIGINT UNSIGNED NULL,
  body       TEXT NOT NULL,
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_editorial_comments_post_created (post_id, created_at),
  CONSTRAINT fk_editorial_comments_post FOREIGN KEY (post_id)
    REFERENCES posts(id) ON DELETE CASCADE,
  CONSTRAINT fk_editorial_comments_user FOREIGN KEY (user_id)
    REFERENCES users(id) ON DELETE SET NULL
) ENGINE=InnoDB;
