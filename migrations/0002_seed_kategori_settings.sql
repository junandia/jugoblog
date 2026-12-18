-- Migration 0002: seed generik fresh install: satu kategori Umum + settings dasar.
-- Kategori/halaman situs tertentu (mis. hasil impor WordPress) tidak di-seed di sini.
INSERT INTO categories (name, slug) VALUES
  ('Umum', 'umum')
ON DUPLICATE KEY UPDATE name = VALUES(name);

INSERT INTO settings (setting_key, setting_value) VALUES
  ('site_title', 'JuGoBlog'),
  ('site_description', 'Blog yang berjalan di JuGoBlog'),
  ('timezone', 'Asia/Jakarta')
ON DUPLICATE KEY UPDATE setting_value = VALUES(setting_value);
