-- Migration 0008: monitoring internal + alert webhook (kartu #39).
-- Metrik request diagregasi per jam (bukan per request) supaya ringan:
-- total, error 5xx, jumlah latensi, dan histogram latensi sederhana
-- untuk perkiraan p95. Konfigurasi alert + toggle noindex memakai
-- tabel settings yang sudah ada (alert_webhook_url, alert_enabled,
-- site_noindex, dst), jadi tidak perlu tabel konfigurasi baru.
-- Idempotent: CREATE TABLE IF NOT EXISTS.

CREATE TABLE IF NOT EXISTS monitor_hourly (
  hour_start       DATETIME NOT NULL PRIMARY KEY,
  requests         BIGINT UNSIGNED NOT NULL DEFAULT 0,
  errors_5xx       BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_sum_ms   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_le_10    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_le_50    BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_le_100   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_le_250   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_le_500   BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_le_1000  BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_le_2500  BIGINT UNSIGNED NOT NULL DEFAULT 0,
  latency_gt_2500  BIGINT UNSIGNED NOT NULL DEFAULT 0,
  updated_at       TIMESTAMP NOT NULL DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP
) ENGINE=InnoDB;
