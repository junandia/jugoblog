-- MCP (Model Context Protocol): token API terikat ke user pemiliknya
-- supaya agent AI mengikuti RBAC user itu (author hanya konten sendiri,
-- editor konten semua user, admin penuh). Token lama user_id NULL =
-- token layanan legacy berperilaku admin (installer-awal); token baru
-- dari admin selalu memilih pemilik.
ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS user_id BIGINT NULL;
ALTER TABLE api_tokens ADD INDEX IF NOT EXISTS idx_api_tokens_user (user_id);
