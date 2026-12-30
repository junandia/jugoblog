package models

// Redirect manager: CRUD redirect 301/302 dari admin dengan deteksi
// loop (A -> B -> A), konflik dengan slug artikel/kategori/tag/author
// yang sudah ada, dan log hit (penghitung + terakhir diakses).
// Tabel redirects ada sejak migration 0001; kolom hit dari 0007.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
	"unicode"
)

// Redirect adalah satu aturan pengalihan URL lama -> tujuan.
type Redirect struct {
	ID         int64
	OldPath    string // path sumber, selalu diawali "/"
	NewPath    string // path internal "/..." atau URL http(s) penuh
	StatusCode int    // 301 atau 302
	HitCount   int64
	LastHitAt  time.Time // nol bila belum pernah diakses
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// ErrRedirectNotFound dikembalikan GetRedirect untuk id tak dikenal.
var ErrRedirectNotFound = errors.New("redirect tidak ditemukan")

// reservedRedirectPrefixes adalah path sistem yang tidak boleh
// dijadikan sumber redirect karena akan menelan route aplikasi.
var reservedRedirectPrefixes = []string{
	"/admin", "/install", "/api", "/static", "/uploads",
	"/healthz", "/sitemap.xml", "/sitemap-images.xml", "/sitemap-news.xml",
	"/robots.txt", "/ads.txt", "/feed", "/cari",
}

func hasBadChars(s string) bool {
	for _, r := range s {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r == '\\' {
			return true
		}
	}
	return false
}

// NormalizeRedirectSource memvalidasi + menormalkan path sumber.
// Sumber wajib path internal diawali "/" (bukan URL penuh), tanpa
// query/fragment, dan bukan path sistem/homepage.
func NormalizeRedirectSource(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("path sumber wajib diisi, contoh /artikel-lama/")
	}
	if len(s) > 500 {
		return "", fmt.Errorf("path sumber terlalu panjang (maks 500 karakter)")
	}
	if !strings.HasPrefix(s, "/") || strings.HasPrefix(s, "//") {
		return "", fmt.Errorf("path sumber harus diawali satu garis miring, contoh /artikel-lama/")
	}
	if hasBadChars(s) || strings.ContainsAny(s, "?#") {
		return "", fmt.Errorf("path sumber tidak boleh berisi spasi, tanda tanya, atau pagar")
	}
	if u, err := url.Parse(s); err != nil || u.Path != s {
		return "", fmt.Errorf("path sumber tidak valid")
	}
	if s == "/" {
		return "", fmt.Errorf("homepage (/) tidak boleh dijadikan sumber redirect")
	}
	lower := strings.ToLower(s)
	for _, p := range reservedRedirectPrefixes {
		if lower == p || strings.HasPrefix(lower, p+"/") {
			return "", fmt.Errorf("path sumber %s adalah path sistem dan tidak boleh di-redirect", s)
		}
	}
	return s, nil
}

// NormalizeRedirectTarget memvalidasi tujuan: path internal "/..."
// (query boleh, mis. /cari/?q=...) atau URL http/https penuh.
func NormalizeRedirectTarget(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("tujuan redirect wajib diisi")
	}
	if len(s) > 500 {
		return "", fmt.Errorf("tujuan redirect terlalu panjang (maks 500 karakter)")
	}
	if hasBadChars(s) {
		return "", fmt.Errorf("tujuan redirect tidak boleh berisi spasi atau backslash")
	}
	if strings.HasPrefix(s, "/") {
		if strings.HasPrefix(s, "//") {
			return "", fmt.Errorf("tujuan tidak boleh diawali // (protocol-relative ditolak)")
		}
		if _, err := url.Parse(s); err != nil {
			return "", fmt.Errorf("tujuan redirect tidak valid")
		}
		return s, nil
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("tujuan harus path diawali / atau URL http:// / https:// penuh")
	}
	return s, nil
}

// canonicalRedirectPath menyamakan varian trailing slash untuk
// perbandingan loop/konflik: /lama dan /lama/ dianggap sama.
func canonicalRedirectPath(p string) string {
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	return p
}

// internalTargetPath mengembalikan path internal tujuan (tanpa query)
// untuk penelusuran loop; "" bila tujuan URL eksternal.
func internalTargetPath(target string) string {
	if !strings.HasPrefix(target, "/") {
		return ""
	}
	if u, err := url.Parse(target); err == nil {
		return u.Path
	}
	return target
}

// DetectRedirectLoop menelusuri rantai redirect internal mulai dari
// candidate (yang belum/tidak ikut di existing) dan mengembalikan
// error bila rantainya berputar kembali (A->B->A, termasuk A->A).
// Rantai lurus A->B->C->/artikel/ bukan loop dan diizinkan.
func DetectRedirectLoop(candidate Redirect, existing []Redirect) error {
	bySource := map[string]Redirect{}
	for _, r := range existing {
		if r.ID != 0 && r.ID == candidate.ID {
			continue // versi lama dari redirect yang sedang diedit
		}
		bySource[canonicalRedirectPath(r.OldPath)] = r
	}
	visited := map[string]bool{canonicalRedirectPath(candidate.OldPath): true}
	chain := []string{candidate.OldPath}
	next := internalTargetPath(candidate.NewPath)
	for next != "" {
		key := canonicalRedirectPath(next)
		chain = append(chain, next)
		if visited[key] {
			return fmt.Errorf("redirect membentuk loop: %s", strings.Join(chain, " -> "))
		}
		visited[key] = true
		r, ok := bySource[key]
		if !ok {
			return nil
		}
		next = internalTargetPath(r.NewPath)
		if len(chain) > 50 {
			return fmt.Errorf("rantai redirect terlalu panjang: %s", strings.Join(chain, " -> "))
		}
	}
	return nil
}

const redirectColumns = `id, old_path, new_path, status_code,
	hit_count, last_hit_at, created_at, updated_at`

func scanRedirect(rows interface{ Scan(...any) error }) (Redirect, error) {
	var r Redirect
	var lastHit sql.NullTime
	err := rows.Scan(&r.ID, &r.OldPath, &r.NewPath, &r.StatusCode,
		&r.HitCount, &lastHit, &r.CreatedAt, &r.UpdatedAt)
	if lastHit.Valid {
		r.LastHitAt = lastHit.Time
	}
	return r, err
}

// ListRedirects semua redirect untuk admin, terbaru dulu.
func (s *Store) ListRedirects(ctx context.Context) ([]Redirect, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+redirectColumns+" FROM redirects ORDER BY old_path ASC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Redirect
	for rows.Next() {
		r, err := scanRedirect(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRedirect satu redirect by id.
func (s *Store) GetRedirect(ctx context.Context, id int64) (Redirect, error) {
	if err := s.requireDB(); err != nil {
		return Redirect{}, err
	}
	r, err := scanRedirect(s.DB.QueryRowContext(ctx,
		"SELECT "+redirectColumns+" FROM redirects WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Redirect{}, ErrRedirectNotFound
	}
	return r, err
}

// redirectConflictSlug memeriksa sumber redirect menabrak slug yang
// sudah hidup: /{slug}/ artikel/halaman, /kategori/{slug}/,
// /tag/{slug}/, /author/{slug}/. Slug draft pun ditolak supaya
// redirect tidak menelan artikel yang nanti diterbitkan.
func (s *Store) redirectConflictSlug(ctx context.Context, source string) error {
	trimmed := strings.Trim(canonicalRedirectPath(source), "/")
	parts := strings.Split(trimmed, "/")
	check := func(query, slug, label string) error {
		var n int
		if err := s.DB.QueryRowContext(ctx, query, slug).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("path sumber konflik dengan %s yang sudah ada (%s)", label, source)
		}
		return nil
	}
	switch {
	case len(parts) == 1 && parts[0] != "":
		return check("SELECT COUNT(*) FROM posts WHERE slug=?", parts[0], "slug artikel/halaman")
	case len(parts) == 2 && parts[0] == "kategori":
		return check("SELECT COUNT(*) FROM categories WHERE slug=?", parts[1], "slug kategori")
	case len(parts) == 2 && parts[0] == "tag":
		return check("SELECT COUNT(*) FROM tags WHERE slug=?", parts[1], "slug tag")
	case len(parts) == 2 && parts[0] == "author":
		return check("SELECT COUNT(*) FROM users WHERE slug=?", parts[1], "slug author")
	case len(parts) == 2 && parts[0] == "seri":
		return check("SELECT COUNT(*) FROM series WHERE slug=? AND language='id'", parts[1], "slug seri")
	case len(parts) == 3 && parts[0] == "en" && parts[1] == "series":
		return check("SELECT COUNT(*) FROM series WHERE slug=? AND language='en'", parts[2], "slug seri")
	}
	return nil
}

// SaveRedirect insert (ID=0) atau update redirect setelah validasi
// format, status, duplikat sumber, konflik slug, dan loop.
func (s *Store) SaveRedirect(ctx context.Context, r Redirect) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	source, err := NormalizeRedirectSource(r.OldPath)
	if err != nil {
		return 0, err
	}
	target, err := NormalizeRedirectTarget(r.NewPath)
	if err != nil {
		return 0, err
	}
	if r.StatusCode == 0 {
		r.StatusCode = 301
	}
	if r.StatusCode != 301 && r.StatusCode != 302 {
		return 0, fmt.Errorf("status redirect hanya boleh 301 atau 302")
	}
	r.OldPath, r.NewPath = source, target
	if err := s.redirectConflictSlug(ctx, source); err != nil {
		return 0, err
	}
	existing, err := s.ListRedirects(ctx)
	if err != nil {
		return 0, err
	}
	for _, e := range existing {
		if e.ID != r.ID &&
			canonicalRedirectPath(e.OldPath) == canonicalRedirectPath(source) {
			return 0, fmt.Errorf("path sumber %s sudah dipakai redirect lain (ke %s)", source, e.NewPath)
		}
	}
	if err := DetectRedirectLoop(r, existing); err != nil {
		return 0, err
	}
	if r.ID == 0 {
		res, err := s.DB.ExecContext(ctx,
			"INSERT INTO redirects (old_path, new_path, status_code) VALUES (?,?,?)",
			r.OldPath, r.NewPath, r.StatusCode)
		if err != nil {
			if strings.Contains(err.Error(), "Duplicate") {
				return 0, fmt.Errorf("path sumber %s sudah dipakai redirect lain", source)
			}
			return 0, err
		}
		return res.LastInsertId()
	}
	res, err := s.DB.ExecContext(ctx,
		"UPDATE redirects SET old_path=?, new_path=?, status_code=? WHERE id=?",
		r.OldPath, r.NewPath, r.StatusCode, r.ID)
	if err != nil {
		if strings.Contains(err.Error(), "Duplicate") {
			return 0, fmt.Errorf("path sumber %s sudah dipakai redirect lain", source)
		}
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Update tanpa perubahan juga 0 di MariaDB; bedakan dengan cek ada.
		if _, err := s.GetRedirect(ctx, r.ID); err != nil {
			return 0, err
		}
	}
	return r.ID, nil
}

// DeleteRedirect menghapus satu redirect.
func (s *Store) DeleteRedirect(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM redirects WHERE id=?", id)
	return err
}

// RecordRedirectHit mencatat satu hit: penghitung naik, waktu terakhir
// diperbarui. Best-effort dari middleware (error tidak menggagalkan
// redirect-nya sendiri).
func (s *Store) RecordRedirectHit(ctx context.Context, id int64) error {
	if s.DB == nil || id == 0 {
		return nil
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE redirects SET hit_count=hit_count+1, last_hit_at=NOW() WHERE id=?", id)
	return err
}

// RedirectFor mencari redirect untuk path lama (persis, lalu varian
// trailing slash) dan mencatat hit-nya.
func (s *Store) RedirectFor(ctx context.Context, path string) (string, int, bool) {
	if s.DB == nil {
		return "", 0, false
	}
	candidates := []string{path}
	if strings.HasSuffix(path, "/") && len(path) > 1 {
		candidates = append(candidates, strings.TrimSuffix(path, "/"))
	} else if path != "/" {
		candidates = append(candidates, path+"/")
	}
	for _, c := range candidates {
		var id int64
		var target string
		var code int
		err := s.DB.QueryRowContext(ctx,
			"SELECT id, new_path, status_code FROM redirects WHERE old_path=?", c).
			Scan(&id, &target, &code)
		if err == nil {
			_ = s.RecordRedirectHit(ctx, id)
			if code != 301 && code != 302 {
				code = 301
			}
			return target, code, true
		}
	}
	return "", 0, false
}
