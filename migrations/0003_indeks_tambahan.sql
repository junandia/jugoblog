-- Migration 0003: indeks bantu query publik dan admin.
-- MariaDB tidak mendukung CREATE INDEX IF NOT EXISTS di semua versi,
-- jadi migration runner mencatat versi yang sudah jalan dan file ini
-- hanya dieksekusi sekali per database.
CREATE INDEX idx_posts_type_status ON posts (type, status, published_at);
CREATE INDEX idx_sessions_expires ON sessions (expires_at);
