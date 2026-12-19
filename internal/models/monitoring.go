package models

// Persistensi monitoring: agregat request per jam (monitor_hourly,
// migration 0008) dan ping database untuk health check internal.

import (
	"context"
	"time"

	"github.com/junandia/jugoblog/internal/monitoring"
)

// PingDB memeriksa koneksi database dengan timeout dari ctx pemanggil.
func (s *Store) PingDB(ctx context.Context) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	return s.DB.PingContext(ctx)
}

// SaveMonitorHour menulis (upsert) agregat satu jam. Nilai yang
// ditulis adalah total gabungan base+proses saat ini, jadi upsert
// menimpa dengan angka yang sama/lebih besar, tidak pernah mundur
// selama base sudah dimuat sebelum flush pertama.
func (s *Store) SaveMonitorHour(ctx context.Context, h monitoring.HourBucket) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO monitor_hourly
		(hour_start, requests, errors_5xx, latency_sum_ms,
		 latency_le_10, latency_le_50, latency_le_100, latency_le_250,
		 latency_le_500, latency_le_1000, latency_le_2500, latency_gt_2500)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE
		 requests=VALUES(requests), errors_5xx=VALUES(errors_5xx),
		 latency_sum_ms=VALUES(latency_sum_ms),
		 latency_le_10=VALUES(latency_le_10), latency_le_50=VALUES(latency_le_50),
		 latency_le_100=VALUES(latency_le_100), latency_le_250=VALUES(latency_le_250),
		 latency_le_500=VALUES(latency_le_500), latency_le_1000=VALUES(latency_le_1000),
		 latency_le_2500=VALUES(latency_le_2500), latency_gt_2500=VALUES(latency_gt_2500)`,
		h.HourStart.In(Jakarta).Format("2006-01-02 15:00:00"),
		h.Requests, h.Errors5xx, h.LatencySumMs,
		h.Hist[0], h.Hist[1], h.Hist[2], h.Hist[3],
		h.Hist[4], h.Hist[5], h.Hist[6], h.Hist[7])
	return err
}

// LoadMonitorHours membaca agregat per jam sejak waktu tertentu
// (wall-clock Jakarta, konsisten dengan kolom DATETIME lain).
func (s *Store) LoadMonitorHours(ctx context.Context, since time.Time) ([]monitoring.HourBucket, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT hour_start, requests, errors_5xx,
		latency_sum_ms, latency_le_10, latency_le_50, latency_le_100,
		latency_le_250, latency_le_500, latency_le_1000, latency_le_2500,
		latency_gt_2500 FROM monitor_hourly WHERE hour_start >= ?
		ORDER BY hour_start`, since.In(Jakarta).Format("2006-01-02 15:00:00"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []monitoring.HourBucket
	for rows.Next() {
		var h monitoring.HourBucket
		if err := rows.Scan(&h.HourStart, &h.Requests, &h.Errors5xx,
			&h.LatencySumMs, &h.Hist[0], &h.Hist[1], &h.Hist[2], &h.Hist[3],
			&h.Hist[4], &h.Hist[5], &h.Hist[6], &h.Hist[7]); err != nil {
			return nil, err
		}
		// Driver mengembalikan DATETIME sebagai wall-clock; tafsirkan
		// sebagai Jakarta supaya kunci jam cocok dengan bucket memori.
		h.HourStart = time.Date(h.HourStart.Year(), h.HourStart.Month(), h.HourStart.Day(),
			h.HourStart.Hour(), 0, 0, 0, Jakarta)
		out = append(out, h)
	}
	return out, rows.Err()
}

// PruneMonitorHours menghapus agregat lebih tua dari batas (mis. 90
// hari) supaya tabel tetap kecil. Dipanggil berkala dari background.
func (s *Store) PruneMonitorHours(ctx context.Context, before time.Time) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"DELETE FROM monitor_hourly WHERE hour_start < ?",
		before.In(Jakarta).Format("2006-01-02 15:00:00"))
	return err
}
