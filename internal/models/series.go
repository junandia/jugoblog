package models

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Series adalah seri artikel / jalur belajar (kartu #63): rangkaian
// tutorial berurutan (Bagian 1..n) satu bahasa. Artikel menempel
// lewat post_series, maksimal satu seri per artikel, artikel boleh
// tanpa seri.
type Series struct {
	ID          int64
	Slug        string
	Language    string // id (utama) atau en (prefix /en/)
	Title       string
	Description string
	PostCount   int       // jumlah artikel anggota (semua status, admin)
	UpdatedAt   time.Time // untuk lastmod sitemap arsip seri
}

// Lang bahasa seri ternormalisasi (kosong = id).
func (s Series) Lang() string { return NormalizeLanguage(s.Language) }

// URLPath path publik arsip seri sesuai bahasanya.
func (s Series) URLPath() string {
	if s.Lang() == "en" {
		return "/en/series/" + s.Slug + "/"
	}
	return "/seri/" + s.Slug + "/"
}

// SeriesURLPath path arsip seri artikel ini (kosong bila tanpa seri).
func (p Post) SeriesURLPath() string {
	if p.SeriesSlug == "" {
		return ""
	}
	return Series{Slug: p.SeriesSlug, Language: p.Language}.URLPath()
}

const seriesColumns = `s.id, s.slug, COALESCE(s.language,'id'), s.title,
	COALESCE(s.description,''), s.updated_at,
	(SELECT COUNT(*) FROM post_series ps WHERE ps.series_id=s.id)`

func scanSeries(rows interface{ Scan(...any) error }) (Series, error) {
	var s Series
	err := rows.Scan(&s.ID, &s.Slug, &s.Language, &s.Title,
		&s.Description, &s.UpdatedAt, &s.PostCount)
	return s, err
}

// ListSeries semua seri (lang "" = kedua bahasa), urut bahasa+judul.
func (s *Store) ListSeries(ctx context.Context, lang string) ([]Series, error) {
	if s.DB == nil {
		return nil, nil
	}
	q := "SELECT " + seriesColumns + " FROM series s"
	var args []any
	if lang == "id" || lang == "en" {
		q += " WHERE s.language=?"
		args = append(args, lang)
	}
	q += " ORDER BY s.language ASC, s.title ASC"
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Series
	for rows.Next() {
		sr, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sr)
	}
	return out, rows.Err()
}

// SeriesBySlugLang satu seri by slug + bahasa; tak dikenal
// ErrPostNotFound (controller membalas 404 arsip).
func (s *Store) SeriesBySlugLang(ctx context.Context, slug, lang string) (Series, error) {
	if s.DB == nil {
		return Series{}, ErrPostNotFound
	}
	sr, err := scanSeries(s.DB.QueryRowContext(ctx,
		"SELECT "+seriesColumns+" FROM series s WHERE s.slug=? AND s.language=?",
		slug, NormalizeLanguage(lang)))
	if errors.Is(err, sql.ErrNoRows) {
		return Series{}, ErrPostNotFound
	}
	return sr, err
}

// GetSeriesAdmin satu seri by id (form edit admin).
func (s *Store) GetSeriesAdmin(ctx context.Context, id int64) (Series, error) {
	if err := s.requireDB(); err != nil {
		return Series{}, err
	}
	sr, err := scanSeries(s.DB.QueryRowContext(ctx,
		"SELECT "+seriesColumns+" FROM series s WHERE s.id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Series{}, ErrPostNotFound
	}
	return sr, err
}

// SaveSeries insert (ID=0) atau update seri. Judul wajib; slug
// kosong dibuat dari judul; bahasa dinormalisasi id/en. Slug sama
// dalam bahasa yang sama ditolak database (unique key).
func (s *Store) SaveSeries(ctx context.Context, sr Series) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	sr.Title = strings.TrimSpace(sr.Title)
	if sr.Title == "" {
		return 0, errors.New("judul seri wajib diisi")
	}
	sr.Slug = Slugify(sr.Slug)
	if sr.Slug == "" {
		sr.Slug = Slugify(sr.Title)
	}
	if sr.Slug == "" {
		return 0, errors.New("slug seri tidak valid")
	}
	sr.Language = NormalizeLanguage(sr.Language)
	sr.Description = strings.TrimSpace(sr.Description)
	if sr.ID == 0 {
		res, err := s.DB.ExecContext(ctx,
			"INSERT INTO series (slug, language, title, description) VALUES (?,?,?,?)",
			sr.Slug, sr.Language, sr.Title, sr.Description)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE series SET slug=?, language=?, title=?, description=? WHERE id=?",
		sr.Slug, sr.Language, sr.Title, sr.Description, sr.ID)
	return sr.ID, err
}

// DeleteSeries menghapus seri; artikel anggotanya tetap ada dan
// menjadi tanpa seri (relasi post_series CASCADE).
func (s *Store) DeleteSeries(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM series WHERE id=?", id)
	return err
}

// SeriesPostsPublic artikel tampil publik anggota seri, urut nomor
// bagian lalu tanggal terbit + id (penentu bila nomor sama).
// Draft/terjadwal belum waktunya tidak ikut, jadi kotak seri dan
// arsip tidak membocorkan bagian yang belum terbit.
func (s *Store) SeriesPostsPublic(ctx context.Context, seriesID int64) ([]Post, error) {
	if s.DB == nil || seriesID == 0 {
		return nil, nil
	}
	now := s.now()
	return s.queryPosts(ctx,
		"p.type='post' AND p.id IN (SELECT ps.post_id FROM post_series ps WHERE ps.series_id=?) AND "+
			visibleWhere+
			" ORDER BY pse.sort_order ASC, p.published_at ASC, p.id ASC",
		seriesID, now, now)
}

// SeriesMembersAdmin semua artikel anggota seri (termasuk draft)
// untuk halaman admin seri + pengaturan urutan.
func (s *Store) SeriesMembersAdmin(ctx context.Context, seriesID int64) ([]Post, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	return s.queryPosts(ctx,
		"p.id IN (SELECT ps.post_id FROM post_series ps WHERE ps.series_id=?) "+
			"ORDER BY pse.sort_order ASC, p.published_at ASC, p.id ASC", seriesID)
}

// SetSeriesOrder mengatur nomor bagian banyak anggota sekaligus
// (form urutan di admin seri). Hanya baris anggota seri itu yang
// diubah; post_id asing diabaikan diam-diam oleh WHERE series_id.
func (s *Store) SetSeriesOrder(ctx context.Context, seriesID int64, orders map[int64]int) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for postID, order := range orders {
		if _, err := tx.ExecContext(ctx,
			"UPDATE post_series SET sort_order=? WHERE series_id=? AND post_id=?",
			order, seriesID, postID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SeriesForCategory seri yang punya artikel tampil publik di
// kategori itu (tautan seri dari arsip kategori terkait).
func (s *Store) SeriesForCategory(ctx context.Context, categorySlug, lang string) ([]Series, error) {
	if s.DB == nil {
		return nil, nil
	}
	now := s.now()
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+seriesColumns+` FROM series s
		 WHERE s.language=? AND EXISTS (
		   SELECT 1 FROM post_series ps
		   JOIN posts p ON p.id=ps.post_id
		   JOIN categories c ON c.id=p.category_id
		   WHERE ps.series_id=s.id AND c.slug=? AND p.type='post' AND `+visibleWhere+`)
		 ORDER BY s.title ASC`,
		NormalizeLanguage(lang), categorySlug, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Series
	for rows.Next() {
		sr, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sr)
	}
	return out, rows.Err()
}

// PublicSeries seri yang punya minimal satu artikel tampil publik,
// untuk sitemap (arsip seri kosong tidak diiklankan ke mesin pencari).
func (s *Store) PublicSeries(ctx context.Context) ([]Series, error) {
	if s.DB == nil {
		return nil, nil
	}
	now := s.now()
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+seriesColumns+` FROM series s
		 WHERE EXISTS (
		   SELECT 1 FROM post_series ps
		   JOIN posts p ON p.id=ps.post_id
		   WHERE ps.series_id=s.id AND p.type='post' AND `+visibleWhere+`)
		 ORDER BY s.language ASC, s.title ASC`, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Series
	for rows.Next() {
		sr, err := scanSeries(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sr)
	}
	return out, rows.Err()
}
