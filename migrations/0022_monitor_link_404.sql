-- Migration 0022: monitor broken link + log 404 (kartu #62).
-- not_found_logs: 404 publik teragregasi per host+path (hit,
-- referrer terakhir tanpa query, pertama/terakhir terlihat).
-- IP pengunjung TIDAK disimpan sama sekali. path_hash =
-- SHA-256(host + "\n" + path) untuk kunci unik (path bisa 500
-- karakter, terlalu panjang untuk indeks unik utf8mb4).
-- status: open (perlu ditindak), ignored (diabaikan admin),
-- resolved (sudah dibuatkan redirect / ditandai selesai);
-- resolved yang kena 404 lagi dibuka kembali otomatis.
-- broken_links: hasil pemindaian link artikel terbit. Hanya
-- link rusak (broken) dan yang tidak dapat dipastikan (unknown:
-- timeout/403/429/5xx/anti-SSRF) yang disimpan; link sehat tidak
-- disimpan dan baris lama yang kembali sehat ditandai resolved.
-- status admin: open/ignored/resolved, terpisah dari result
-- supaya "diabaikan" tidak tertimpa hasil pindai berikutnya.
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS not_found_logs (
  id          BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  host        VARCHAR(191) NOT NULL DEFAULT '',
  path        VARCHAR(500) NOT NULL,
  path_hash   CHAR(64) NOT NULL,
  referrer    VARCHAR(500) NOT NULL DEFAULT '',
  hits        BIGINT UNSIGNED NOT NULL DEFAULT 1,
  status      ENUM('open','ignored','resolved') NOT NULL DEFAULT 'open',
  first_seen  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_seen   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_not_found_host_path (path_hash),
  INDEX idx_not_found_status_hits (status, hits),
  INDEX idx_not_found_last_seen (last_seen)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS broken_links (
  id           BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  post_id      BIGINT UNSIGNED NOT NULL,
  url          VARCHAR(1000) NOT NULL,
  url_hash     CHAR(64) NOT NULL,
  kind         ENUM('internal','external') NOT NULL DEFAULT 'internal',
  result       ENUM('broken','unknown') NOT NULL DEFAULT 'broken',
  http_status  INT NOT NULL DEFAULT 0,
  detail       VARCHAR(255) NOT NULL DEFAULT '',
  anchor_text  VARCHAR(255) NOT NULL DEFAULT '',
  occurrences  INT NOT NULL DEFAULT 1,
  status       ENUM('open','ignored','resolved') NOT NULL DEFAULT 'open',
  first_seen   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_checked TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_broken_links_post_url (post_id, url_hash),
  INDEX idx_broken_links_status_result (status, result),
  INDEX idx_broken_links_last_checked (last_checked),
  CONSTRAINT fk_broken_links_post FOREIGN KEY (post_id)
    REFERENCES posts(id) ON DELETE CASCADE
) ENGINE=InnoDB;
