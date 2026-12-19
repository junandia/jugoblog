-- Migration 0013: newsletter double opt-in + share terjadwal (kartu #42).
CREATE TABLE IF NOT EXISTS newsletter_subscribers (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  email VARCHAR(191) NOT NULL UNIQUE,
  name VARCHAR(100) NOT NULL DEFAULT '',
  status ENUM('pending','confirmed','unsubscribed') NOT NULL DEFAULT 'pending',
  confirm_token_hash CHAR(64) NOT NULL DEFAULT '',
  unsubscribe_token_hash CHAR(64) NOT NULL DEFAULT '',
  confirmed_at DATETIME NULL,
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  INDEX idx_newsletter_status(status)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS newsletter_campaigns (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  subject VARCHAR(255) NOT NULL,
  body TEXT NOT NULL,
  status ENUM('draft','scheduled','sending','sent','failed') NOT NULL DEFAULT 'draft',
  scheduled_at DATETIME NULL,
  sent_at DATETIME NULL,
  recipients INT NOT NULL DEFAULT 0,
  last_error VARCHAR(500) NOT NULL DEFAULT '',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_campaign_due(status,scheduled_at)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS social_shares (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  platform VARCHAR(40) NOT NULL,
  text TEXT NOT NULL,
  url VARCHAR(500) NOT NULL DEFAULT '',
  status ENUM('scheduled','sent','failed','cancelled') NOT NULL DEFAULT 'scheduled',
  scheduled_at DATETIME NOT NULL,
  sent_at DATETIME NULL,
  last_error VARCHAR(500) NOT NULL DEFAULT '',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_share_due(status,scheduled_at)
) ENGINE=InnoDB;
