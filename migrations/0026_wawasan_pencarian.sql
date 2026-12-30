-- Migration 0026: wawasan pencarian pembaca (kartu #67).
-- search_queries: pencarian publik /cari/ + /en/cari/ teragregasi
-- per host+bahasa+kata kunci ternormalisasi (huruf kecil, spasi
-- dirapikan). Yang disimpan hanya kata kunci + hitungan: jumlah
-- pencarian, berapa kali hasil kosong, total hasil (untuk rata-
-- rata), jumlah hasil terakhir, pertama/terakhir dicari, dan
-- draft yang dibuat dari kata kunci ini (bila ada).
-- IP mentah dan user agent TIDAK disimpan sama sekali. Kata kunci
-- sensitif (mirip email/token/nomor panjang) dan yang terlalu
-- panjang dibuang sebelum sampai tabel ini (models).
-- keyword_hash = SHA-256(host + bahasa + kata kunci) untuk kunci
-- unik. Pengaturan aktif/nonaktif + retensi hari di tabel
-- settings yang ada (search_insights_enabled,
-- search_insights_retention_days, default aktif + 90 hari);
-- baris lewat retensi (last_seen lama) dihapus ticker berkala.
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS search_queries (
  id             BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  host           VARCHAR(191) NOT NULL DEFAULT '',
  language       VARCHAR(5) NOT NULL DEFAULT 'id',
  keyword        VARCHAR(120) NOT NULL,
  keyword_hash   CHAR(64) NOT NULL,
  searches       BIGINT UNSIGNED NOT NULL DEFAULT 1,
  zero_searches  BIGINT UNSIGNED NOT NULL DEFAULT 0,
  total_results  BIGINT UNSIGNED NOT NULL DEFAULT 0,
  last_results   INT NOT NULL DEFAULT 0,
  draft_post_id  BIGINT UNSIGNED NULL,
  first_seen     TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_seen      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_search_queries_hash (keyword_hash),
  INDEX idx_search_queries_lang_searches (language, searches),
  INDEX idx_search_queries_last_results (last_results, searches),
  INDEX idx_search_queries_last_seen (last_seen),
  CONSTRAINT fk_search_queries_draft FOREIGN KEY (draft_post_id)
    REFERENCES posts(id) ON DELETE SET NULL
) ENGINE=InnoDB;
