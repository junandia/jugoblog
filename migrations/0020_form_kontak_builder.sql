-- Migration 0020: form kontak + form builder ringan (kartu #59).
-- Form bawaan "kontak" tampil di /kontak/ (dan /en/contact/);
-- form lain yang dibuat admin tampil di /form/{slug}/. Kiriman
-- tersimpan sebagai salinan di admin (form_submissions) dan
-- diteruskan ke email admin lewat SMTP yang sudah ada; status
-- pengiriman email dicatat jujur per kiriman. IP pengirim hanya
-- disimpan sebagai hash SHA-256 (rate-limit anti-spam), bukan IP
-- mentah. Idempotent: CREATE TABLE IF NOT EXISTS + INSERT IGNORE.

CREATE TABLE IF NOT EXISTS forms (
  id              BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  slug            VARCHAR(100) NOT NULL,
  title           VARCHAR(200) NOT NULL,
  description     TEXT NULL,
  notify_email    VARCHAR(200) NOT NULL DEFAULT '',
  success_message VARCHAR(500) NOT NULL DEFAULT '',
  is_active       TINYINT(1) NOT NULL DEFAULT 1,
  is_system       TINYINT(1) NOT NULL DEFAULT 0,
  created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  updated_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP
                    ON UPDATE CURRENT_TIMESTAMP,
  UNIQUE KEY uq_forms_slug (slug)
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS form_fields (
  id          BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  form_id     BIGINT UNSIGNED NOT NULL,
  name        VARCHAR(60) NOT NULL,
  label       VARCHAR(200) NOT NULL,
  field_type  VARCHAR(20) NOT NULL DEFAULT 'text',
  placeholder VARCHAR(200) NOT NULL DEFAULT '',
  help_text   VARCHAR(300) NOT NULL DEFAULT '',
  options     TEXT NULL,
  required    TINYINT(1) NOT NULL DEFAULT 0,
  sort_order  INT NOT NULL DEFAULT 0,
  created_at  TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  UNIQUE KEY uq_form_fields_form_name (form_id, name),
  INDEX idx_form_fields_form_sort (form_id, sort_order),
  CONSTRAINT fk_form_fields_form FOREIGN KEY (form_id)
    REFERENCES forms(id) ON DELETE CASCADE
) ENGINE=InnoDB;

CREATE TABLE IF NOT EXISTS form_submissions (
  id              BIGINT UNSIGNED AUTO_INCREMENT PRIMARY KEY,
  form_id         BIGINT UNSIGNED NOT NULL,
  data            LONGTEXT NOT NULL,
  submitter_name  VARCHAR(200) NOT NULL DEFAULT '',
  submitter_email VARCHAR(200) NOT NULL DEFAULT '',
  status          VARCHAR(20) NOT NULL DEFAULT 'new',
  ip_hash         CHAR(64) NOT NULL DEFAULT '',
  user_agent      VARCHAR(255) NOT NULL DEFAULT '',
  email_sent      TINYINT(1) NOT NULL DEFAULT 0,
  email_error     VARCHAR(500) NOT NULL DEFAULT '',
  created_at      TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP,
  INDEX idx_form_submissions_form_created (form_id, created_at),
  INDEX idx_form_submissions_status (status, created_at),
  INDEX idx_form_submissions_ip_created (ip_hash, created_at),
  CONSTRAINT fk_form_submissions_form FOREIGN KEY (form_id)
    REFERENCES forms(id) ON DELETE CASCADE
) ENGINE=InnoDB;

-- Form kontak bawaan. INSERT IGNORE: admin yang sudah mengubah
-- judul/field-nya tidak ditimpa saat migration jalan lagi.
INSERT IGNORE INTO forms (slug, title, description, success_message, is_active, is_system)
VALUES ('kontak', 'Hubungi Kami',
  'Kirim pesan lewat formulir di bawah ini. Pesanmu tersimpan dan diteruskan ke email admin.',
  'Terima kasih, pesanmu sudah terkirim. Kami akan membalas lewat email yang kamu cantumkan.',
  1, 1);

INSERT IGNORE INTO form_fields (form_id, name, label, field_type, placeholder, required, sort_order)
SELECT id, 'nama', 'Nama', 'text', 'Nama kamu', 1, 1 FROM forms WHERE slug = 'kontak';
INSERT IGNORE INTO form_fields (form_id, name, label, field_type, placeholder, required, sort_order)
SELECT id, 'email', 'Email', 'email', 'email@contoh.com', 1, 2 FROM forms WHERE slug = 'kontak';
INSERT IGNORE INTO form_fields (form_id, name, label, field_type, placeholder, required, sort_order)
SELECT id, 'subjek', 'Subjek', 'text', 'Perihal pesan', 1, 3 FROM forms WHERE slug = 'kontak';
INSERT IGNORE INTO form_fields (form_id, name, label, field_type, placeholder, required, sort_order)
SELECT id, 'pesan', 'Pesan', 'textarea', 'Tulis pesanmu di sini', 1, 4 FROM forms WHERE slug = 'kontak';
