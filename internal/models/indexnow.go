package models

// Antrean + log IndexNow (kartu #65). Model hanya menyimpan data;
// keputusan aktif/mati (setting, kunci, noindex staging) dan
// pengiriman HTTP ada di controllers/indexnow.go.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"time"
)

// IndexNowQueueItem satu URL menunggu dikirim ke IndexNow.
type IndexNowQueueItem struct {
	ID            int64
	URLPath       string
	Action        string // upsert | removed
	PostID        int64  // 0 = tanpa artikel (sudah dihapus)
	Attempts      int
	NextAttemptAt time.Time
	LastError     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// IndexNowLogEntry hasil akhir pengiriman satu URL.
type IndexNowLogEntry struct {
	ID         int64
	URLPath    string
	Action     string
	Status     string // sent | failed
	HTTPStatus int
	Attempts   int
	Detail     string // ringkas, tidak pernah berisi kunci
	CreatedAt  time.Time
}

// IndexNowPathHash kunci deduplikasi antrean per path.
func IndexNowPathHash(path string) string {
	sum := sha256.Sum256([]byte(path))
	return hex.EncodeToString(sum[:])
}

// EnqueueIndexNow memasukkan/memperbarui satu URL di antrean.
// Path yang sama yang masih pending tidak menumpuk: action,
// post_id, dan jadwal kirim diperbarui ke keadaan terbaru dan
// hitungan percobaan di-reset (perubahan baru = kesempatan baru).
func (s *Store) EnqueueIndexNow(ctx context.Context, path, action string, postID int64, notBefore time.Time) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if action != "removed" {
		action = "upsert"
	}
	var pid any
	if postID > 0 {
		pid = postID
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO indexnow_queue
		(url_path, url_hash, action, post_id, attempts, next_attempt_at, last_error)
		VALUES (?,?,?,?,0,?,'')
		ON DUPLICATE KEY UPDATE action=VALUES(action), post_id=VALUES(post_id),
		  attempts=0, next_attempt_at=VALUES(next_attempt_at), last_error='',
		  updated_at=CURRENT_TIMESTAMP`,
		path, IndexNowPathHash(path), action, pid, notBefore)
	return err
}

// DueIndexNow antrean yang sudah waktunya dikirim (tertua dulu).
func (s *Store) DueIndexNow(ctx context.Context, now time.Time, limit int) ([]IndexNowQueueItem, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, url_path, action,
		COALESCE(post_id,0), attempts, next_attempt_at, last_error, created_at, updated_at
		FROM indexnow_queue WHERE next_attempt_at<=?
		ORDER BY next_attempt_at, id LIMIT ?`, now, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IndexNowQueueItem
	for rows.Next() {
		var it IndexNowQueueItem
		if err := rows.Scan(&it.ID, &it.URLPath, &it.Action, &it.PostID, &it.Attempts,
			&it.NextAttemptAt, &it.LastError, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// IndexNowQueue daftar antrean pending untuk admin (terbaru dulu).
func (s *Store) IndexNowQueue(ctx context.Context, limit int) ([]IndexNowQueueItem, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, url_path, action,
		COALESCE(post_id,0), attempts, next_attempt_at, last_error, created_at, updated_at
		FROM indexnow_queue ORDER BY updated_at DESC, id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IndexNowQueueItem
	for rows.Next() {
		var it IndexNowQueueItem
		if err := rows.Scan(&it.ID, &it.URLPath, &it.Action, &it.PostID, &it.Attempts,
			&it.NextAttemptAt, &it.LastError, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// IndexNowQueueCount jumlah antrean pending.
func (s *Store) IndexNowQueueCount(ctx context.Context) (int, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	var n int
	err := s.DB.QueryRowContext(ctx, "SELECT COUNT(*) FROM indexnow_queue").Scan(&n)
	return n, err
}

// DeleteIndexNowQueueItem menghapus baris antrean yang selesai
// (terkirim, gagal permanen, atau tidak lagi relevan).
func (s *Store) DeleteIndexNowQueueItem(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM indexnow_queue WHERE id=?", id)
	return err
}

// DeleteIndexNowByPathAction membatalkan antrean pending satu
// path+action (mis. artikel terjadwal dibatalkan sebelum terbit:
// URL-nya belum pernah publik, jadi tidak perlu diping sama sekali).
func (s *Store) DeleteIndexNowByPathAction(ctx context.Context, path, action string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"DELETE FROM indexnow_queue WHERE url_hash=? AND action=?",
		IndexNowPathHash(path), action)
	return err
}

// RescheduleIndexNow menjadwalkan ulang percobaan berikutnya
// (retry backoff) dan mencatat error ringkas terakhir.
func (s *Store) RescheduleIndexNow(ctx context.Context, id int64, attempts int, next time.Time, lastError string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if len(lastError) > 255 {
		lastError = lastError[:255]
	}
	_, err := s.DB.ExecContext(ctx, `UPDATE indexnow_queue
		SET attempts=?, next_attempt_at=?, last_error=?, updated_at=CURRENT_TIMESTAMP
		WHERE id=?`, attempts, next, lastError, id)
	return err
}

// AddIndexNowLog mencatat hasil akhir satu URL. Detail dipotong
// dan pemanggil wajib memastikan kunci tidak ikut tertulis.
func (s *Store) AddIndexNowLog(ctx context.Context, e IndexNowLogEntry) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if e.Action != "removed" {
		e.Action = "upsert"
	}
	if e.Status != "sent" {
		e.Status = "failed"
	}
	if len(e.Detail) > 255 {
		e.Detail = e.Detail[:255]
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO indexnow_logs
		(url_path, action, status, http_status, attempts, detail)
		VALUES (?,?,?,?,?,?)`,
		e.URLPath, e.Action, e.Status, e.HTTPStatus, e.Attempts, e.Detail)
	return err
}

// IndexNowLogs log hasil terbaru untuk admin.
func (s *Store) IndexNowLogs(ctx context.Context, limit int) ([]IndexNowLogEntry, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, url_path, action, status,
		http_status, attempts, detail, created_at
		FROM indexnow_logs ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IndexNowLogEntry
	for rows.Next() {
		var e IndexNowLogEntry
		if err := rows.Scan(&e.ID, &e.URLPath, &e.Action, &e.Status,
			&e.HTTPStatus, &e.Attempts, &e.Detail, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// PruneIndexNowLogs menghapus log lebih tua dari days hari
// (retensi; antrean pending tidak disentuh).
func (s *Store) PruneIndexNowLogs(ctx context.Context, days int) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if days <= 0 {
		days = 90
	}
	_, err := s.DB.ExecContext(ctx,
		"DELETE FROM indexnow_logs WHERE created_at < NOW() - INTERVAL ? DAY", days)
	return err
}

// PostVisibilityState keadaan publik satu artikel untuk validasi
// antrean sebelum kirim: slug, bahasa, status, published_at.
// found=false bila artikel sudah dihapus.
func (s *Store) PostVisibilityState(ctx context.Context, id int64) (post Post, found bool, err error) {
	if err := s.requireDB(); err != nil {
		return Post{}, false, err
	}
	var published sql.NullTime
	err = s.DB.QueryRowContext(ctx,
		"SELECT id, slug, COALESCE(language,'id'), status, published_at FROM posts WHERE id=?", id).
		Scan(&post.ID, &post.Slug, &post.Language, &post.Status, &published)
	if errors.Is(err, sql.ErrNoRows) {
		return Post{}, false, nil
	}
	if err != nil {
		return Post{}, false, err
	}
	if published.Valid {
		post.PublishedAt = published.Time
	}
	return post, true, nil
}
