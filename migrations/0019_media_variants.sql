-- Migration 0019: varian gambar responsif (kartu #58 Optimasi
-- Gambar v2). Satu baris per lebar varian (320/640/960/1280)
-- per media; file fisiknya di samping original
-- (<nama>-320w.webp dst). Media lama tanpa baris varian tetap
-- tampil lewat webp_path/file_path (fallback), dan bisa dibuatkan
-- variannya lewat tombol regenerasi di admin media.
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS media_variants (
  id         BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  media_id   BIGINT UNSIGNED NOT NULL,
  width      INT NOT NULL,
  height     INT NOT NULL,
  file_path  VARCHAR(500) NOT NULL,
  file_size  BIGINT NOT NULL DEFAULT 0,
  format     VARCHAR(20) NOT NULL DEFAULT 'webp-lossy',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_media_variants_media_width (media_id, width),
  INDEX idx_media_variants_path (file_path(191)),
  CONSTRAINT fk_media_variants_media FOREIGN KEY (media_id)
    REFERENCES media(id) ON DELETE CASCADE
) ENGINE=InnoDB;
