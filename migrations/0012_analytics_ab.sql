-- Migration 0012: analytics internal ringan + A/B judul/thumbnail (kartu #40).
CREATE TABLE IF NOT EXISTS analytics_daily (
  day DATE NOT NULL, path VARCHAR(500) NOT NULL,
  views BIGINT UNSIGNED NOT NULL DEFAULT 0,
  uniques BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY(day,path), INDEX idx_analytics_day(day)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS analytics_visitors (
  day DATE NOT NULL, path VARCHAR(500) NOT NULL, visitor_hash CHAR(64) NOT NULL,
  PRIMARY KEY(day,path,visitor_hash)
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS ab_tests (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  post_id BIGINT UNSIGNED NOT NULL,
  name VARCHAR(150) NOT NULL,
  title_a VARCHAR(255) NOT NULL, title_b VARCHAR(255) NOT NULL,
  image_a VARCHAR(500) NOT NULL DEFAULT '', image_b VARCHAR(500) NOT NULL DEFAULT '',
  status ENUM('running','stopped','winner_a','winner_b') NOT NULL DEFAULT 'running',
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_ab_post_status(post_id,status),
  CONSTRAINT fk_ab_post FOREIGN KEY(post_id) REFERENCES posts(id) ON DELETE CASCADE
) ENGINE=InnoDB;
CREATE TABLE IF NOT EXISTS ab_events (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  test_id BIGINT UNSIGNED NOT NULL,
  variant ENUM('a','b') NOT NULL,
  event ENUM('impression','click') NOT NULL,
  visitor_hash CHAR(64) NOT NULL,
  day DATE NOT NULL,
  UNIQUE KEY uq_ab_event(test_id,variant,event,visitor_hash,day),
  CONSTRAINT fk_ab_event FOREIGN KEY(test_id) REFERENCES ab_tests(id) ON DELETE CASCADE
) ENGINE=InnoDB;
