-- Migration 0014: tema + multi-site satu binary (kartu #45).
CREATE TABLE IF NOT EXISTS sites (
  id BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  host VARCHAR(191) NOT NULL UNIQUE,
  name VARCHAR(150) NOT NULL,
  title VARCHAR(200) NOT NULL DEFAULT '',
  description VARCHAR(320) NOT NULL DEFAULT '',
  theme VARCHAR(40) NOT NULL DEFAULT 'berita',
  accent VARCHAR(20) NOT NULL DEFAULT '',
  active TINYINT(1) NOT NULL DEFAULT 1,
  created_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
) ENGINE=InnoDB;
INSERT IGNORE INTO sites(id,host,name,theme) VALUES(1,'','Situs utama','berita');
CREATE TABLE IF NOT EXISTS post_sites (
  post_id BIGINT UNSIGNED NOT NULL,
  site_id BIGINT UNSIGNED NOT NULL,
  PRIMARY KEY(post_id,site_id),
  INDEX idx_post_sites_site(site_id),
  CONSTRAINT fk_post_sites_post FOREIGN KEY(post_id) REFERENCES posts(id) ON DELETE CASCADE,
  CONSTRAINT fk_post_sites_site FOREIGN KEY(site_id) REFERENCES sites(id) ON DELETE CASCADE
) ENGINE=InnoDB;
INSERT IGNORE INTO settings(setting_key,setting_value) VALUES('theme','berita'),('theme_accent','');
