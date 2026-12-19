-- Migration 0007: log hit redirect manager.
-- Tabel redirects sudah ada sejak 0001; kartu redirect manager UI
-- menambah penghitung hit + waktu akses terakhir + updated_at.
-- Idempotent: ADD COLUMN IF NOT EXISTS (MariaDB 10.2+).

ALTER TABLE redirects ADD COLUMN IF NOT EXISTS hit_count BIGINT UNSIGNED NOT NULL DEFAULT 0;
ALTER TABLE redirects ADD COLUMN IF NOT EXISTS last_hit_at DATETIME NULL;
ALTER TABLE redirects ADD COLUMN IF NOT EXISTS updated_at TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP;
