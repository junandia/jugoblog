-- Migration 0024: kotak author + profil author kaya / E-E-A-T
-- (kartu #64). Profil publik author diperluas dari bio tunggal:
--   bio_en         bio versi Inggris (kosong = pakai bio utama)
--   avatar_media_id foto/avatar dari media library; media terhapus
--                  -> avatar lepas (SET NULL), tampil inisial
--   website_url + *_url tautan profil/sosial yang DIISI admin/author
--                  sendiri (validasi https di aplikasi; kosong =
--                  tidak tampil dan tidak masuk schema sameAs)
--   expertise / expertise_en keahlian/topik pisah koma per bahasa
-- Email user tidak pernah ditampilkan publik. Idempotent:
-- ADD COLUMN IF NOT EXISTS (MariaDB 10.2+); constraint FK mengikuti
-- pola migration 0021 (dijalankan sekali lewat schema_migrations).

ALTER TABLE users
  ADD COLUMN IF NOT EXISTS bio_en TEXT NULL AFTER bio,
  ADD COLUMN IF NOT EXISTS avatar_media_id BIGINT UNSIGNED NULL AFTER bio_en,
  ADD COLUMN IF NOT EXISTS website_url VARCHAR(500) NULL AFTER avatar_media_id,
  ADD COLUMN IF NOT EXISTS linkedin_url VARCHAR(500) NULL AFTER website_url,
  ADD COLUMN IF NOT EXISTS github_url VARCHAR(500) NULL AFTER linkedin_url,
  ADD COLUMN IF NOT EXISTS instagram_url VARCHAR(500) NULL AFTER github_url,
  ADD COLUMN IF NOT EXISTS x_url VARCHAR(500) NULL AFTER instagram_url,
  ADD COLUMN IF NOT EXISTS youtube_url VARCHAR(500) NULL AFTER x_url,
  ADD COLUMN IF NOT EXISTS expertise VARCHAR(500) NULL AFTER youtube_url,
  ADD COLUMN IF NOT EXISTS expertise_en VARCHAR(500) NULL AFTER expertise,
  ADD INDEX IF NOT EXISTS idx_users_avatar_media (avatar_media_id);

ALTER TABLE users
  ADD CONSTRAINT fk_users_avatar_media FOREIGN KEY (avatar_media_id)
    REFERENCES media(id) ON DELETE SET NULL;
