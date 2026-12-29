package models

// Monitor broken link + log 404 (kartu #62): penyimpanan log 404
// publik teragregasi (tanpa IP mentah) dan hasil pemindaian link
// artikel terbit. Logika ekstraksi/klasifikasi/saran ada di
// internal/linkmonitor; halaman admin di controllers.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// NotFoundLog satu baris log 404 teragregasi per host+path.
type NotFoundLog struct {
	ID        int64
	Host      string
	Path      string
	Referrer  string // referrer terakhir, tanpa query/fragment
	Hits      int64
	Status    string // open | ignored | resolved
	FirstSeen time.Time
	LastSeen  time.Time
}

// BrokenLink satu tautan rusak/tidak-dapat-dipastikan di artikel.
type BrokenLink struct {
	ID          int64
	PostID      int64
	PostTitle   string
	PostSlug    string
	PostLang    string
	URL         string // href asli di artikel
	Kind        string // internal | external
	Result      string // broken | unknown
	HTTPStatus  int
	Detail      string
	AnchorText  string
	Occurrences int
	Status      string // open | ignored | resolved
	FirstSeen   time.Time
	LastChecked time.Time
}

// PostURLPath path publik artikel pemilik broken link.
func (b BrokenLink) PostURLPath() string {
	if NormalizeLanguage(b.PostLang) == "en" {
		return "/en/" + b.PostSlug + "/"
	}
	return "/" + b.PostSlug + "/"
}

func hashKey(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\n")))
	return hex.EncodeToString(sum[:])
}

// probePathPrefixes path pindaian bot yang tidak dicatat ke log
// 404: bukan kunjungan pembaca, hanya mengotori daftar teratas.
var probePathPrefixes = []string{
	"/wp-admin", "/wp-login", "/wp-content", "/wp-includes",
	"/.env", "/.git", "/.svn", "/xmlrpc", "/phpmyadmin",
	"/vendor/", "/cgi-bin/",
}

var probeExtensions = []string{
	".php", ".env", ".sql", ".zip", ".tar", ".gz", ".bak",
	".asp", ".aspx", ".jsp", ".cgi", ".ini", ".log",
}

// ShouldLogNotFound memutuskan 404 publik layak dicatat: hanya
// GET/HEAD halaman publik; admin/API/installer/aset/upload dan
// probe bot dikecualikan.
func ShouldLogNotFound(method, path string) bool {
	if method != "GET" && method != "HEAD" {
		return false
	}
	if path == "" || !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return false
	}
	lower := strings.ToLower(path)
	for _, p := range []string{"/admin", "/api", "/install", "/mcp", "/static/", "/uploads/", "/healthz"} {
		if lower == p || strings.HasPrefix(lower, strings.TrimSuffix(p, "/")+"/") {
			return false
		}
	}
	switch lower {
	case "/robots.txt", "/ads.txt", "/sitemap.xml", "/sitemap-images.xml",
		"/sitemap-news.xml", "/favicon.ico", "/sw.js", "/manifest.webmanifest":
		return false
	}
	for _, p := range probePathPrefixes {
		if strings.HasPrefix(lower, p) {
			return false
		}
	}
	for _, ext := range probeExtensions {
		if strings.HasSuffix(lower, ext) {
			return false
		}
	}
	if strings.ContainsAny(path, "\\\x00") {
		return false
	}
	return true
}

// sanitizeReferrer memangkas referrer jadi skema+host+path (query
// dan fragment dibuang: bisa memuat token), maks 500 karakter.
// Referrer bukan http/https dibuang.
func sanitizeReferrer(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	s := u.String()
	if len(s) > 500 {
		s = s[:500]
	}
	return s
}

// RecordNotFound mencatat satu 404 publik: baris host+path yang
// sama ditambah hit-nya (bukan baris baru), referrer terakhir
// diperbarui bila ada, status resolved dibuka kembali (404-nya
// nyata lagi), ignored tetap ignored. IP tidak pernah disimpan.
// Best-effort: pemanggil mengabaikan error agar halaman 404 tetap
// tampil walau pencatatan gagal.
func (s *Store) RecordNotFound(ctx context.Context, host, path, referrer string) error {
	if s.DB == nil || path == "" {
		return nil
	}
	if len(path) > 500 {
		path = path[:500]
	}
	host = strings.ToLower(strings.TrimSpace(host))
	if len(host) > 191 {
		host = host[:191]
	}
	_, err := s.DB.ExecContext(ctx, `
		INSERT INTO not_found_logs (host, path, path_hash, referrer, hits)
		VALUES (?,?,?,?,1)
		ON DUPLICATE KEY UPDATE
		  hits = hits + 1,
		  referrer = IF(VALUES(referrer) <> '', VALUES(referrer), referrer),
		  status = IF(status = 'resolved', 'open', status),
		  last_seen = CURRENT_TIMESTAMP`,
		host, path, hashKey(host, path), sanitizeReferrer(referrer))
	return err
}

const notFoundColumns = `id, host, path, referrer, hits, status, first_seen, last_seen`

func scanNotFound(rows interface{ Scan(...any) error }) (NotFoundLog, error) {
	var n NotFoundLog
	err := rows.Scan(&n.ID, &n.Host, &n.Path, &n.Referrer, &n.Hits,
		&n.Status, &n.FirstSeen, &n.LastSeen)
	return n, err
}

// ListNotFoundLogs log 404 teratas (hit terbanyak, lalu terbaru).
// status "" = semua; limit <=0 berarti 100.
func (s *Store) ListNotFoundLogs(ctx context.Context, status string, limit int) ([]NotFoundLog, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	query := "SELECT " + notFoundColumns + " FROM not_found_logs"
	var args []any
	if status == "open" || status == "ignored" || status == "resolved" {
		query += " WHERE status=?"
		args = append(args, status)
	}
	query += " ORDER BY hits DESC, last_seen DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []NotFoundLog
	for rows.Next() {
		n, err := scanNotFound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// GetNotFoundLog satu baris log 404 by id.
func (s *Store) GetNotFoundLog(ctx context.Context, id int64) (NotFoundLog, error) {
	if err := s.requireDB(); err != nil {
		return NotFoundLog{}, err
	}
	n, err := scanNotFound(s.DB.QueryRowContext(ctx,
		"SELECT "+notFoundColumns+" FROM not_found_logs WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return NotFoundLog{}, ErrPostNotFound
	}
	return n, err
}

// SetNotFoundStatus mengubah status log 404 (abaikan/selesai/
// buka lagi). Status di luar daftar ditolak.
func (s *Store) SetNotFoundStatus(ctx context.Context, id int64, status string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if status != "open" && status != "ignored" && status != "resolved" {
		return fmt.Errorf("status log 404 tidak dikenal: %s", status)
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE not_found_logs SET status=? WHERE id=?", status, id)
	return err
}

// LinkMonitorSummary angka ringkasan halaman admin.
type LinkMonitorSummary struct {
	NotFoundOpen, NotFoundIgnored, NotFoundResolved int
	NotFoundHits                                    int64
	BrokenOpen, UnknownOpen, BrokenIgnored          int
}

// LinkMonitorCounts ringkasan jumlah per status.
func (s *Store) LinkMonitorCounts(ctx context.Context) (LinkMonitorSummary, error) {
	var sum LinkMonitorSummary
	if err := s.requireDB(); err != nil {
		return sum, err
	}
	err := s.DB.QueryRowContext(ctx, `
		SELECT
		  COALESCE(SUM(status='open'),0),
		  COALESCE(SUM(status='ignored'),0),
		  COALESCE(SUM(status='resolved'),0),
		  COALESCE(SUM(hits),0)
		FROM not_found_logs`).Scan(
		&sum.NotFoundOpen, &sum.NotFoundIgnored, &sum.NotFoundResolved, &sum.NotFoundHits)
	if err != nil {
		return sum, err
	}
	err = s.DB.QueryRowContext(ctx, `
		SELECT
		  COALESCE(SUM(status='open' AND result='broken'),0),
		  COALESCE(SUM(status='open' AND result='unknown'),0),
		  COALESCE(SUM(status='ignored'),0)
		FROM broken_links`).Scan(&sum.BrokenOpen, &sum.UnknownOpen, &sum.BrokenIgnored)
	return sum, err
}

// BrokenLinkFinding satu temuan pemindaian untuk disimpan.
type BrokenLinkFinding struct {
	PostID      int64
	URL         string
	Kind        string
	Result      string // broken | unknown
	HTTPStatus  int
	Detail      string
	AnchorText  string
	Occurrences int
}

// SaveBrokenLinkFindings menyimpan hasil satu pemindaian penuh:
// temuan di-upsert (status ignored admin dipertahankan, resolved
// yang rusak lagi dibuka kembali), dan baris open lama yang tidak
// lagi ditemukan (link sudah sehat/dihapus dari artikel) ditandai
// resolved. Mengembalikan jumlah baris yang baru resolved.
func (s *Store) SaveBrokenLinkFindings(ctx context.Context, findings []BrokenLinkFinding, scannedPostIDs []int64) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	seen := map[string]bool{}
	for _, f := range findings {
		if len(f.URL) > 1000 {
			f.URL = f.URL[:1000]
		}
		key := fmt.Sprintf("%d\n%s", f.PostID, f.URL)
		seen[key] = true
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO broken_links
			  (post_id, url, url_hash, kind, result, http_status, detail, anchor_text, occurrences)
			VALUES (?,?,?,?,?,?,?,?,?)
			ON DUPLICATE KEY UPDATE
			  kind=VALUES(kind), result=VALUES(result),
			  http_status=VALUES(http_status), detail=VALUES(detail),
			  anchor_text=VALUES(anchor_text), occurrences=VALUES(occurrences),
			  status=IF(status='resolved','open',status),
			  last_checked=CURRENT_TIMESTAMP`,
			f.PostID, f.URL, hashKey(f.URL), f.Kind, f.Result, f.HTTPStatus,
			truncateStr(f.Detail, 255), truncateStr(f.AnchorText, 255),
			max(f.Occurrences, 1)); err != nil {
			return 0, err
		}
	}
	// Baris open pada artikel yang dipindai tapi tidak ditemukan
	// lagi = sudah sehat/diperbaiki/dihapus -> resolved.
	var resolved int64
	if len(scannedPostIDs) > 0 {
		placeholders := make([]string, len(scannedPostIDs))
		args := make([]any, len(scannedPostIDs))
		for i, id := range scannedPostIDs {
			placeholders[i] = "?"
			args[i] = id
		}
		rows, err := tx.QueryContext(ctx,
			"SELECT id, post_id, url FROM broken_links WHERE status='open' AND post_id IN ("+
				strings.Join(placeholders, ",")+")", args...)
		if err != nil {
			return 0, err
		}
		var staleIDs []int64
		for rows.Next() {
			var id, postID int64
			var u string
			if err := rows.Scan(&id, &postID, &u); err != nil {
				rows.Close()
				return 0, err
			}
			if !seen[fmt.Sprintf("%d\n%s", postID, u)] {
				staleIDs = append(staleIDs, id)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return 0, err
		}
		for _, id := range staleIDs {
			res, err := tx.ExecContext(ctx,
				"UPDATE broken_links SET status='resolved', last_checked=CURRENT_TIMESTAMP WHERE id=?", id)
			if err != nil {
				return 0, err
			}
			n, _ := res.RowsAffected()
			resolved += n
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return resolved, nil
}

func truncateStr(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

const brokenLinkColumns = `b.id, b.post_id, p.title, p.slug, p.language,
	b.url, b.kind, b.result, b.http_status, b.detail, b.anchor_text,
	b.occurrences, b.status, b.first_seen, b.last_checked`

func scanBrokenLink(rows interface{ Scan(...any) error }) (BrokenLink, error) {
	var b BrokenLink
	err := rows.Scan(&b.ID, &b.PostID, &b.PostTitle, &b.PostSlug, &b.PostLang,
		&b.URL, &b.Kind, &b.Result, &b.HTTPStatus, &b.Detail, &b.AnchorText,
		&b.Occurrences, &b.Status, &b.FirstSeen, &b.LastChecked)
	return b, err
}

// ListBrokenLinks daftar broken link: rusak dulu, lalu tidak
// dapat dipastikan, terbaru diperiksa. status "" = open+ignored
// (resolved disembunyikan kecuali diminta eksplisit).
func (s *Store) ListBrokenLinks(ctx context.Context, status string, limit int) ([]BrokenLink, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	query := "SELECT " + brokenLinkColumns +
		" FROM broken_links b JOIN posts p ON p.id=b.post_id"
	var args []any
	switch status {
	case "open", "ignored", "resolved":
		query += " WHERE b.status=?"
		args = append(args, status)
	default:
		query += " WHERE b.status IN ('open','ignored')"
	}
	query += " ORDER BY (b.result='unknown') ASC, b.last_checked DESC, b.id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.DB.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BrokenLink
	for rows.Next() {
		b, err := scanBrokenLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// GetBrokenLink satu broken link by id.
func (s *Store) GetBrokenLink(ctx context.Context, id int64) (BrokenLink, error) {
	if err := s.requireDB(); err != nil {
		return BrokenLink{}, err
	}
	b, err := scanBrokenLink(s.DB.QueryRowContext(ctx,
		"SELECT "+brokenLinkColumns+
			" FROM broken_links b JOIN posts p ON p.id=b.post_id WHERE b.id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return BrokenLink{}, ErrPostNotFound
	}
	return b, err
}

// SetBrokenLinkStatus mengubah status broken link (abaikan/
// selesai/buka lagi).
func (s *Store) SetBrokenLinkStatus(ctx context.Context, id int64, status string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if status != "open" && status != "ignored" && status != "resolved" {
		return fmt.Errorf("status broken link tidak dikenal: %s", status)
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE broken_links SET status=? WHERE id=?", status, id)
	return err
}

// UploadPaths semua path file media + varian yang dikenal, untuk
// memeriksa tautan internal /uploads/... tanpa akses filesystem.
func (s *Store) UploadPaths(ctx context.Context) (map[string]bool, error) {
	out := map[string]bool{}
	if s.DB == nil {
		return out, nil
	}
	for _, q := range []string{
		"SELECT file_path FROM media WHERE file_path <> ''",
		"SELECT webp_path FROM media WHERE webp_path <> ''",
		"SELECT thumb_path FROM media WHERE thumb_path <> ''",
		"SELECT file_path FROM media_variants WHERE file_path <> ''",
	} {
		rows, err := s.DB.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return nil, err
			}
			if p != "" {
				if !strings.HasPrefix(p, "/") {
					p = "/" + p
				}
				out[p] = true
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// PruneLinkMonitorLogs menghapus log 404 resolved/ignored dan
// broken link resolved yang lebih tua dari retensi hari, supaya
// tabel tidak tumbuh tanpa batas. Baris open tidak pernah dihapus.
func (s *Store) PruneLinkMonitorLogs(ctx context.Context, retentionDays int) error {
	if s.DB == nil {
		return nil
	}
	if retentionDays <= 0 {
		retentionDays = 180
	}
	if _, err := s.DB.ExecContext(ctx,
		"DELETE FROM not_found_logs WHERE status IN ('resolved','ignored') AND last_seen < NOW() - INTERVAL ? DAY",
		retentionDays); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"DELETE FROM broken_links WHERE status='resolved' AND last_checked < NOW() - INTERVAL ? DAY",
		retentionDays)
	return err
}
