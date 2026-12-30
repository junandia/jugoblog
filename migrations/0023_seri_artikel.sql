-- Migration 0023: seri artikel / jalur belajar (kartu #63).
-- series: entitas seri per bahasa (id di /seri/{slug}/, en di
-- /en/series/{slug}/); slug unik per bahasa seperti artikel.
-- post_series: satu artikel maksimal satu seri (post_id PK),
-- sort_order = nomor bagian yang bisa diatur admin/editor
-- (seri sama boleh nomor sama; urutan tampil lalu tanggal terbit
-- + id sebagai penentu seri). Artikel tanpa baris = tanpa seri.
-- Hapus seri/artikel membersihkan relasi (CASCADE), artikelnya
-- sendiri tidak ikut terhapus saat seri dihapus.
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS series (
  id          BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  slug        VARCHAR(191) NOT NULL,
  language    VARCHAR(2) NOT NULL DEFAULT 'id',
  title       VARCHAR(255) NOT NULL,
  description TEXT NOT NULL,
  created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
              ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uq_series_language_slug (language, slug)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS post_series (
  post_id    BIGINT UNSIGNED NOT NULL PRIMARY KEY,
  series_id  BIGINT UNSIGNED NOT NULL,
  sort_order INT NOT NULL DEFAULT 0,
  INDEX idx_post_series_series_order (series_id, sort_order),
  CONSTRAINT fk_post_series_post FOREIGN KEY (post_id)
    REFERENCES posts(id) ON DELETE CASCADE,
  CONSTRAINT fk_post_series_series FOREIGN KEY (series_id)
    REFERENCES series(id) ON DELETE CASCADE
) ENGINE=InnoDB;
