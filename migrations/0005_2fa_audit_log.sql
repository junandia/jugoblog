-- Migration 0005: 2FA admin (TOTP + kode pemulihan + challenge login)
-- dan audit log. Idempotent: ADD COLUMN IF NOT EXISTS (MariaDB 10.2+)
-- dan CREATE TABLE IF NOT EXISTS.
--
-- totp_secret hanya terisi setelah verifikasi kode pertama berhasil;
-- secret yang sedang disiapkan disimpan terpisah di
-- totp_pending_secret dengan kedaluwarsa, jadi 2FA tidak pernah aktif
-- sebelum terbukti aplikasi authenticator user benar.
-- totp_last_counter mencegah replay kode TOTP yang sama.

ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_secret VARCHAR(64) NULL;
ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_enabled_at DATETIME NULL;
ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_pending_secret VARCHAR(64) NULL;
ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_pending_expires_at DATETIME NULL;
ALTER TABLE users ADD COLUMN IF NOT EXISTS totp_last_counter BIGINT NULL;

-- Kode pemulihan sekali pakai: hanya hash SHA-256 yang disimpan,
-- kode aslinya ditampilkan sekali saat dibuat.
CREATE TABLE IF NOT EXISTS totp_recovery_codes (
  id         BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  user_id    BIGINT UNSIGNED NOT NULL,
  code_hash  CHAR(64) NOT NULL,
  used_at    DATETIME NULL,
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_recovery_user (user_id),
  CONSTRAINT fk_recovery_user FOREIGN KEY (user_id)
    REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Challenge login tahap kedua: password sudah benar, menunggu kode
-- 2FA. id adalah hash SHA-256 token acak di cookie; sesi penuh belum
-- dibuat selama challenge belum lolos. Kedaluwarsa 5 menit, maks 5
-- percobaan kode salah lalu challenge dihapus.
CREATE TABLE IF NOT EXISTS login_challenges (
  id         CHAR(64) PRIMARY KEY,
  user_id    BIGINT UNSIGNED NOT NULL,
  expires_at DATETIME NOT NULL,
  attempts   INT NOT NULL DEFAULT 0,
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_challenges_user (user_id),
  CONSTRAINT fk_challenges_user FOREIGN KEY (user_id)
    REFERENCES users(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Audit log: siapa melakukan apa. username disimpan sebagai snapshot
-- supaya tetap terbaca bila user dihapus (user_id jadi NULL).
CREATE TABLE IF NOT EXISTS audit_logs (
  id           BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  user_id      BIGINT UNSIGNED NULL,
  username     VARCHAR(60) NOT NULL DEFAULT '',
  action       VARCHAR(60) NOT NULL,
  object_type  VARCHAR(40) NOT NULL DEFAULT '',
  object_id    BIGINT UNSIGNED NULL,
  object_label VARCHAR(255) NOT NULL DEFAULT '',
  ip_address   VARCHAR(45) NOT NULL DEFAULT '',
  details      VARCHAR(1000) NOT NULL DEFAULT '',
  created_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_audit_created (created_at),
  INDEX idx_audit_action (action),
  INDEX idx_audit_user (user_id),
  CONSTRAINT fk_audit_user FOREIGN KEY (user_id)
    REFERENCES users(id) ON DELETE SET NULL
) ENGINE=InnoDB;
