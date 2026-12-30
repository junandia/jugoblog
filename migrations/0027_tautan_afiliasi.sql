-- Migration 0027: manajer tautan afiliasi + disclosure otomatis
-- (kartu #68).
--
-- KEBIJAKAN KEAMANAN: fitur ini DEFAULT OFF TOTAL. Tidak ada baris
-- settings yang ditanam migration ini; ketiadaan setting
-- affiliate_enabled berarti MATI. Selama mati: shortlink
-- /go/{slug}/ menjawab 404 (tidak redirect), blok disclosure tidak
-- tampil publik, dan tautan /go/... di artikel tidak ditampilkan
-- sebagai tautan. Admin harus menyalakan manual di
-- /admin/affiliate dengan konfirmasi eksplisit peringatan mode
-- pemulihan AdSense (checkbox + teks ketik) sebelum fitur aktif.
--
-- affiliate_links: daftar tautan afiliasi yang dikelola admin
-- (slug shortlink, URL tujuan https, label, aktif per tautan,
-- catatan internal) + status pemeriksaan terakhir dari monitor
-- broken link (#62): check_result '' (belum diperiksa) / ok /
-- broken / unknown, kode HTTP, detail, waktu cek.
-- affiliate_clicks: klik shortlink TERAGREGASI per tautan per
-- hari (Asia/Jakarta). IP mentah dan user agent TIDAK disimpan;
-- bot dan pengguna login tidak dihitung, refresh berulang dari
-- IP yang sama di-dedupe di memori (hash IP saja, tidak ke DB).
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS affiliate_links (
  id           BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  slug         VARCHAR(80) NOT NULL,
  target_url   VARCHAR(2000) NOT NULL,
  label        VARCHAR(255) NOT NULL DEFAULT '',
  note         VARCHAR(500) NOT NULL DEFAULT '',
  is_active    TINYINT(1) NOT NULL DEFAULT 1,
  check_result ENUM('','ok','broken','unknown') NOT NULL DEFAULT '',
  check_status INT NOT NULL DEFAULT 0,
  check_detail VARCHAR(255) NOT NULL DEFAULT '',
  last_checked TIMESTAMP NULL DEFAULT NULL,
  created_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at   TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
                 ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uq_affiliate_links_slug (slug),
  INDEX idx_affiliate_links_active (is_active),
  INDEX idx_affiliate_links_check (check_result)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS affiliate_clicks (
  link_id   BIGINT UNSIGNED NOT NULL,
  click_day DATE NOT NULL,
  clicks    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  PRIMARY KEY (link_id, click_day),
  INDEX idx_affiliate_clicks_day (click_day),
  CONSTRAINT fk_affiliate_clicks_link FOREIGN KEY (link_id)
    REFERENCES affiliate_links(id) ON DELETE CASCADE
) ENGINE=InnoDB;
