-- Migration 0002: seed kategori blog sekarang + settings dasar.
INSERT INTO categories (name, slug) VALUES
  ('Tutorial HP', 'tutorial-hp'),
  ('Tutorial Laptop', 'tutorial-laptop'),
  ('Aplikasi', 'aplikasi'),
  ('Keamanan Akun', 'keamanan-akun'),
  ('Pemrograman', 'pemrograman'),
  ('Keamanan Siber', 'keamanan-siber'),
  ('Berita Indonesia', 'berita-indonesia'),
  ('CPNS 2026', 'cpns-2026'),
  ('Edukasi', 'edukasi')
ON DUPLICATE KEY UPDATE name = VALUES(name);

INSERT INTO settings (setting_key, setting_value) VALUES
  ('site_title', 'Junandia'),
  ('site_description', 'Tutorial teknologi praktis untuk pemula'),
  ('timezone', 'Asia/Jakarta')
ON DUPLICATE KEY UPDATE setting_value = VALUES(setting_value);
