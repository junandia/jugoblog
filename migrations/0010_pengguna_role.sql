-- Migration 0010: manajemen pengguna & role.
-- Role bertambah 'editor' di antara admin dan author:
--   admin  = penuh (termasuk Sistem, Pengguna & Role, Audit, Monitoring)
--   editor = artikel/media/kategori/tag semua user, tanpa Sistem/user
--   author = hanya artikel sendiri, selalu draft
-- is_active: user nonaktif tidak bisa login dan sesinya tidak berlaku.
-- last_login_at: diisi saat login berhasil (termasuk setelah 2FA).

ALTER TABLE users
  MODIFY COLUMN role ENUM('admin','editor','author') NOT NULL DEFAULT 'author';

ALTER TABLE users
  ADD COLUMN IF NOT EXISTS is_active TINYINT(1) NOT NULL DEFAULT 1 AFTER role,
  ADD COLUMN IF NOT EXISTS last_login_at DATETIME NULL AFTER is_active;
