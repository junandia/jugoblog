-- Migration 0025: IndexNow (kartu #65).
-- indexnow_queue: antrean URL yang menunggu dikirim ke endpoint
-- IndexNow. Satu baris per path (url_hash = SHA-256 path) supaya
-- perubahan beruntun pada URL yang sama ter-deduplikasi: baris
-- pending yang sama diperbarui, bukan menumpuk (unik per
-- path+action: pemberitahuan 'removed' sekarang dan 'upsert'
-- terjadwal untuk path yang sama boleh hidup berdampingan).
-- action 'upsert'
-- = URL terbit/berubah, 'removed' = URL dihapus/diturunkan dari
-- terbit (tetap diping sekali supaya mesin pencari tahu).
-- post_id tanpa foreign key: baris 'removed' harus tetap hidup
-- setelah artikelnya dihapus. attempts/next_attempt_at untuk
-- retry backoff terbatas; last_error ringkas TANPA kunci IndexNow.
-- indexnow_logs: hasil akhir per URL (sent/failed, status HTTP,
-- jumlah percobaan, waktu). Kunci tidak pernah disimpan di log.
-- Pengaturan (aktif/nonaktif + kunci) di tabel settings yang ada.
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS indexnow_queue (
  id              BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  url_path        VARCHAR(500) NOT NULL,
  url_hash        CHAR(64) NOT NULL,
  action          ENUM('upsert','removed') NOT NULL DEFAULT 'upsert',
  post_id         BIGINT UNSIGNED NULL,
  attempts        INT NOT NULL DEFAULT 0,
  next_attempt_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  last_error      VARCHAR(255) NOT NULL DEFAULT '',
  created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_indexnow_queue_path_action (url_hash, action),
  INDEX idx_indexnow_queue_due (next_attempt_at)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS indexnow_logs (
  id          BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  url_path    VARCHAR(500) NOT NULL,
  action      ENUM('upsert','removed') NOT NULL DEFAULT 'upsert',
  status      ENUM('sent','failed') NOT NULL,
  http_status INT NOT NULL DEFAULT 0,
  attempts    INT NOT NULL DEFAULT 1,
  detail      VARCHAR(255) NOT NULL DEFAULT '',
  created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_indexnow_logs_created (created_at)
) ENGINE=InnoDB;
