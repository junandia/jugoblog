-- Migration 0011: komentar + moderasi + anti-spam (kartu #36).
CREATE TABLE IF NOT EXISTS comments (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  post_id BIGINT UNSIGNED NOT NULL,
  parent_id BIGINT UNSIGNED NULL,
  author_name VARCHAR(100) NOT NULL,
  author_email VARCHAR(191) NOT NULL,
  body TEXT NOT NULL,
  status ENUM('pending','approved','spam','trash') NOT NULL DEFAULT 'pending',
  spam_score INT NOT NULL DEFAULT 0,
  ip_hash CHAR(64) NOT NULL DEFAULT '',
  user_agent VARCHAR(255) NOT NULL DEFAULT '',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP,
  INDEX idx_comments_post_status (post_id,status,created_at),
  INDEX idx_comments_status (status,created_at),
  INDEX idx_comments_ip_time (ip_hash,created_at),
  CONSTRAINT fk_comments_post FOREIGN KEY (post_id) REFERENCES posts(id) ON DELETE CASCADE,
  CONSTRAINT fk_comments_parent FOREIGN KEY (parent_id) REFERENCES comments(id) ON DELETE CASCADE
) ENGINE=InnoDB;
INSERT IGNORE INTO settings (setting_key,setting_value) VALUES
 ('comments_enabled','1'),('comments_moderation','1');
