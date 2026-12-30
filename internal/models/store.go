package models

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/htmlsanitize"
)

// ErrNoDB dikembalikan operasi yang butuh database saat aplikasi jalan
// mode dummy (DB tidak dikonfigurasi).
var ErrNoDB = errors.New("database tidak dikonfigurasi")

// Jakarta adalah zona waktu blog untuk penjadwalan.
var Jakarta = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		return time.FixedZone("WIB", 7*3600)
	}
	return loc
}()

// Store adalah repository JuGoBlog. Bila DB nil, bacaan publik memakai
// data dummy (mode coba-coba tanpa database); tulis/admin/API menolak.
type Store struct {
	DB  *sql.DB
	Now func() time.Time
	// OnPostChange dipanggil setelah SavePost/DeletePost berhasil
	// commit (before nil = artikel baru, after nil = dihapus).
	// Dipakai IndexNow (kartu #65) supaya SEMUA jalur tulis —
	// editor admin, workflow editorial, API, MCP, perbaikan link —
	// ikut terping tanpa hook tersebar di tiap controller. Nil =
	// tidak ada hook (CLI impor WordPress sengaja tanpa ping
	// massal). Hook tidak boleh menggagalkan simpan: error di
	// dalamnya ditangani hook sendiri.
	OnPostChange func(ctx context.Context, before, after *Post)
}

func NewStore(db *sql.DB) *Store {
	return &Store{DB: db, Now: func() time.Time { return time.Now().In(Jakarta) }}
}

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now().In(Jakarta)
}

const postColumns = `p.id, p.author_id, u.display_name, u.slug,
	COALESCE(am.thumb_path, am.webp_path, am.file_path,''), COALESCE(am.alt_text,''),
	COALESCE(p.reviewer_id,0), COALESCE(ru.display_name,''),
	COALESCE(p.category_id,0), COALESCE(c.slug,''), COALESCE(c.name,''),
	p.type, COALESCE(p.language,'id'), COALESCE(p.translation_group_id,0), p.title, p.slug, COALESCE(p.excerpt,''), p.content, p.status,
	p.published_at, COALESCE(p.featured_image_id,0),
	COALESCE(fm.file_path,''), COALESCE(fm.webp_path,''),
	COALESCE(fm.thumb_path,''), COALESCE(fm.alt_text,''),
	COALESCE(fm.width,0), COALESCE(fm.height,0),
	COALESCE((SELECT GROUP_CONCAT(CONCAT(mv.width,':',mv.height,':',mv.file_path)
		ORDER BY mv.width SEPARATOR ',')
		FROM media_variants mv WHERE mv.media_id=fm.id),''),
	COALESCE(p.meta_title,''), COALESCE(p.meta_description,''),
	COALESCE(p.focus_keyword,''), COALESCE(p.canonical_url,''),
	COALESCE(p.og_image_id,0), COALESCE(om.file_path,''),
	p.created_at, p.updated_at,
	COALESCE(pse.series_id,0), COALESCE(sr.slug,''), COALESCE(sr.title,''),
	COALESCE(pse.sort_order,0)`

const postJoins = `FROM posts p
	JOIN users u ON u.id = p.author_id
	LEFT JOIN media am ON am.id = u.avatar_media_id
	LEFT JOIN users ru ON ru.id = p.reviewer_id
	LEFT JOIN categories c ON c.id = p.category_id
	LEFT JOIN media fm ON fm.id = p.featured_image_id
	LEFT JOIN media om ON om.id = p.og_image_id
	LEFT JOIN post_series pse ON pse.post_id = p.id
	LEFT JOIN series sr ON sr.id = pse.series_id`

// visibleWhere adalah syarat artikel tampil publik (termasuk scheduled
// yang jamnya sudah tiba). Dua parameter: now, now.
const visibleWhere = `((p.status='published' AND (p.published_at IS NULL OR p.published_at<=?))
	OR (p.status='scheduled' AND p.published_at IS NOT NULL AND p.published_at<=?))`

// scanPost memindai kolom postColumns; extra untuk kolom tambahan
// di akhir SELECT (mis. skor artikel terkait).
func scanPost(rows interface{ Scan(...any) error }, extra ...any) (Post, error) {
	var p Post
	var published sql.NullTime
	var variantsRaw string
	dests := []any{&p.ID, &p.AuthorID, &p.AuthorName, &p.AuthorSlug,
		&p.AuthorAvatarURL, &p.AuthorAvatarAlt,
		&p.ReviewerID, &p.ReviewerName,
		&p.CategoryID, &p.CategorySlug, &p.CategoryName,
		&p.Type, &p.Language, &p.TranslationGroupID, &p.Title, &p.Slug, &p.Excerpt, &p.ContentHTML, &p.Status,
		&published, &p.FeaturedImageID, &p.FeaturedImageURL,
		&p.FeaturedImageWebPURL, &p.FeaturedImageThumbURL, &p.FeaturedImageAlt,
		&p.FeaturedImageWidth, &p.FeaturedImageHeight, &variantsRaw,
		&p.MetaTitle, &p.MetaDescription, &p.FocusKeyword, &p.CanonicalURL,
		&p.OGImageID, &p.OGImageURL, &p.CreatedAt, &p.UpdatedAt,
		&p.SeriesID, &p.SeriesSlug, &p.SeriesTitle, &p.SeriesOrder}
	err := rows.Scan(append(dests, extra...)...)
	p.FeaturedVariants = parseVariants(variantsRaw)
	if published.Valid {
		p.PublishedAt = published.Time
	}
	return p, err
}

func (s *Store) loadTags(ctx context.Context, posts []Post) error {
	if s.DB == nil || len(posts) == 0 {
		return nil
	}
	ids := make([]any, len(posts))
	idx := map[int64]int{}
	for i, p := range posts {
		ids[i] = p.ID
		idx[p.ID] = i
	}
	q := `SELECT pt.post_id, t.id, t.slug, t.name FROM post_tags pt
		JOIN tags t ON t.id = pt.tag_id WHERE pt.post_id IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `) ORDER BY t.name`
	rows, err := s.DB.QueryContext(ctx, q, ids...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var postID int64
		var t Tag
		if err := rows.Scan(&postID, &t.ID, &t.Slug, &t.Name); err != nil {
			return err
		}
		if i, ok := idx[postID]; ok {
			posts[i].Tags = append(posts[i].Tags, t)
		}
	}
	return rows.Err()
}

func (s *Store) queryPosts(ctx context.Context, where string, args ...any) ([]Post, error) {
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+postColumns+" "+postJoins+" WHERE "+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var posts []Post
	for rows.Next() {
		p, err := scanPost(rows)
		if err != nil {
			return nil, err
		}
		posts = append(posts, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadTags(ctx, posts); err != nil {
		return nil, err
	}
	return posts, nil
}

// PublishedPostsCtx mengembalikan artikel (type post) yang tampil publik,
// urut terbaru dulu.
func (s *Store) PublishedPostsCtx(ctx context.Context, limit int) ([]Post, error) {
	return s.PublishedPostsCtxLang(ctx, limit, "id")
}

// PublishedPostsCtxLang artikel tampil publik satu bahasa saja.
func (s *Store) PublishedPostsCtxLang(ctx context.Context, limit int, lang string) ([]Post, error) {
	lang = NormalizeLanguage(lang)
	if s.DB == nil {
		return PublishedPostsLang(lang), nil
	}
	if limit <= 0 {
		limit = 20
	}
	now := s.now()
	return s.queryPosts(ctx, "p.type='post' AND p.language=? AND "+visibleWhere+
		" ORDER BY p.published_at DESC, p.id DESC LIMIT ?", lang, now, now, limit)
}

// PostBySlug mengembalikan artikel/halaman tampil publik by slug.
// Draft, scheduled belum waktunya, dan slug tak dikenal: ErrPostNotFound.
func (s *Store) PostBySlug(ctx context.Context, slug string) (Post, error) {
	return s.PostBySlugLang(ctx, slug, "id")
}

// PostBySlugLang artikel/halaman tampil publik by slug + bahasa.
func (s *Store) PostBySlugLang(ctx context.Context, slug, lang string) (Post, error) {
	lang = NormalizeLanguage(lang)
	if s.DB == nil {
		post, err := FindPostBySlugLang(slug, lang)
		if err == nil {
			post.CategoryName = CategoryName(post.CategorySlug)
			post.AuthorName = "Admin"
			post.AuthorSlug = "junandia"
			if post.Type == "" {
				post.Type = "post"
			}
		}
		return post, err
	}
	now := s.now()
	posts, err := s.queryPosts(ctx, "p.slug=? AND p.language=? AND "+visibleWhere+" LIMIT 1", slug, lang, now, now)
	if err != nil {
		return Post{}, err
	}
	if len(posts) == 0 {
		return Post{}, ErrPostNotFound
	}
	return posts[0], nil
}

// Archive mengembalikan judul arsip + artikel tampil publik untuk
// kategori/tag/author by slug. Term tak dikenal: ErrPostNotFound.
func (s *Store) Archive(ctx context.Context, kind, slug string) (string, []Post, error) {
	return s.ArchiveLang(ctx, kind, slug, "id")
}

// ArchiveLang arsip kategori/tag/author berisi artikel satu bahasa.
func (s *Store) ArchiveLang(ctx context.Context, kind, slug, lang string) (string, []Post, error) {
	lang = NormalizeLanguage(lang)
	if s.DB == nil {
		var title string
		var out []Post
		switch kind {
		case "kategori":
			if cat, ok := Categories[slug]; ok {
				title = cat.Name
			}
		case "author":
			if slug == "junandia" {
				title = "JuGoBlog"
			}
		}
		if title == "" {
			return "", nil, ErrPostNotFound
		}
		for _, p := range PublishedPostsLang(lang) {
			if (kind == "kategori" && p.CategorySlug == slug) ||
				(kind == "author" && p.AuthorSlug == slug) {
				out = append(out, p)
			}
		}
		return title, out, nil
	}
	var title string
	var titleQuery, where string
	switch kind {
	case "kategori":
		titleQuery = "SELECT name FROM categories WHERE slug=?"
		where = "c.slug=?"
	case "tag":
		titleQuery = "SELECT name FROM tags WHERE slug=?"
		where = "p.id IN (SELECT pt.post_id FROM post_tags pt JOIN tags t ON t.id=pt.tag_id WHERE t.slug=?)"
	case "author":
		titleQuery = "SELECT display_name FROM users WHERE slug=?"
		where = "u.slug=?"
	default:
		return "", nil, ErrPostNotFound
	}
	if err := s.DB.QueryRowContext(ctx, titleQuery, slug).Scan(&title); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return "", nil, ErrPostNotFound
		}
		return "", nil, err
	}
	now := s.now()
	posts, err := s.queryPosts(ctx, "p.type='post' AND p.language=? AND "+where+" AND "+visibleWhere+
		" ORDER BY p.published_at DESC, p.id DESC LIMIT 50", lang, slug, now, now)
	return title, posts, err
}

// SitemapEntries mengembalikan slug+updated artikel/halaman tampil publik.
func (s *Store) SitemapEntries(ctx context.Context) ([]Post, error) {
	if s.DB == nil {
		return append(PublishedPostsLang("id"), PublishedPostsLang("en")...), nil
	}
	now := s.now()
	return s.queryPosts(ctx, visibleWhere+" ORDER BY p.published_at DESC LIMIT 5000", now, now)
}

// NewsSitemapEntries artikel (type post) tampil publik yang terbit
// sejak batas waktu (sitemap Google News: 2 hari terakhir), semua
// bahasa, urut terbaru dulu, maks 1000 entri sesuai batas Google.
func (s *Store) NewsSitemapEntries(ctx context.Context, since time.Time) ([]Post, error) {
	if s.DB == nil {
		var out []Post
		for _, lang := range []string{"id", "en"} {
			for _, p := range PublishedPostsLang(lang) {
				if !p.PublishedAt.Before(since) {
					out = append(out, p)
				}
			}
		}
		return out, nil
	}
	now := s.now()
	return s.queryPosts(ctx, "p.type='post' AND p.published_at>=? AND "+visibleWhere+
		" ORDER BY p.published_at DESC, p.id DESC LIMIT 1000", since, now, now)
}

// PublishedPostsForAudit semua artikel (type post) yang tampil
// publik, kedua bahasa, tanpa LIMIT — bahan audit kualitas konten
// se-situs (kartu #57). Halaman (type page) tidak diaudit.
func (s *Store) PublishedPostsForAudit(ctx context.Context) ([]Post, error) {
	if s.DB == nil {
		return append(PublishedPostsLang("id"), PublishedPostsLang("en")...), nil
	}
	now := s.now()
	return s.queryPosts(ctx, "p.type='post' AND "+visibleWhere+
		" ORDER BY p.language ASC, p.published_at DESC, p.id DESC", now, now)
}

// --- Admin / tulis (butuh DB) ---

func (s *Store) requireDB() error {
	if s.DB == nil {
		return ErrNoDB
	}
	return nil
}

// ListPostsAdmin semua artikel/halaman untuk panel admin.
func (s *Store) ListPostsAdmin(ctx context.Context) ([]Post, error) {
	return s.ListPostsAdminLang(ctx, "")
}

// ListPostsAdminLang daftar admin, filter bahasa bila lang id/en.
func (s *Store) ListPostsAdminLang(ctx context.Context, lang string) ([]Post, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if lang == "id" || lang == "en" {
		return s.queryPosts(ctx, "p.language=? ORDER BY p.updated_at DESC LIMIT 200", lang)
	}
	return s.queryPosts(ctx, "1=1 ORDER BY p.updated_at DESC LIMIT 200")
}

// ListAllPostsAdmin semua artikel/halaman tanpa LIMIT daftar admin;
// khusus export portabel agar situs >200 artikel tidak terpotong diam-diam.
func (s *Store) ListAllPostsAdmin(ctx context.Context) ([]Post, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	return s.queryPosts(ctx, "1=1 ORDER BY p.updated_at DESC")
}

// Translations pasangan terjemahan yang tampil publik (termasuk diri
// sendiri), untuk hreflang/pengalih bahasa. Kosong bila tanpa pasangan
// atau pasangan belum tampil publik — tidak ada hreflang palsu.
func (s *Store) Translations(ctx context.Context, post Post) ([]Post, error) {
	if post.TranslationGroupID == 0 {
		return nil, nil
	}
	if s.DB == nil {
		return DummyTranslations(post), nil
	}
	now := s.now()
	posts, err := s.queryPosts(ctx, "p.translation_group_id=? AND "+visibleWhere+
		" ORDER BY p.language ASC", post.TranslationGroupID, now, now)
	if err != nil || len(posts) < 2 {
		return nil, err
	}
	return posts, nil
}

// TranslationCounterpartAdmin pasangan terjemahan untuk form admin
// (termasuk draft), kosong bila belum ditautkan.
func (s *Store) TranslationCounterpartAdmin(ctx context.Context, post Post) (Post, bool) {
	if s.DB == nil || post.TranslationGroupID == 0 {
		return Post{}, false
	}
	posts, err := s.queryPosts(ctx,
		"p.translation_group_id=? AND p.id<>? ORDER BY p.id ASC LIMIT 1",
		post.TranslationGroupID, post.ID)
	if err != nil || len(posts) == 0 {
		return Post{}, false
	}
	return posts[0], true
}

// GetPostAdmin satu artikel by id (termasuk draft).
func (s *Store) GetPostAdmin(ctx context.Context, id int64) (Post, error) {
	if err := s.requireDB(); err != nil {
		return Post{}, err
	}
	posts, err := s.queryPosts(ctx, "p.id=? LIMIT 1", id)
	if err != nil {
		return Post{}, err
	}
	if len(posts) == 0 {
		return Post{}, ErrPostNotFound
	}
	return posts[0], nil
}

// ValidateCanonicalURL menolak skema selain http/https pada
// canonical_url (temuan pentest L4 19 Des 2026: javascript: diterima
// dan merambat ke og:url/JSON-LD/tombol salin; ter-escape sehingga
// bukan XSS, tetapi metadata/share rusak dan bisa jadi vektor di
// klien lain). Kosong dan path relatif "/..." tetap boleh.
func ValidateCanonicalURL(v string) error {
	v = strings.TrimSpace(v)
	if v == "" {
		return nil
	}
	if strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//") {
		return nil
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" ||
		(u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("canonical_url hanya boleh http/https atau path relatif")
	}
	return nil
}

// SavePost insert (ID=0) atau update artikel + relasi tag-nya.
// Isi HTML selalu disanitasi allowlist di sini (temuan pentest A1
// 19 Des 2026) supaya semua jalur tulis — editor admin, API token,
// auto-translate, impor WordPress — tidak bisa menyimpan stored XSS,
// siapa pun penulisnya (admin maupun author).
func (s *Store) SavePost(ctx context.Context, p Post) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	p.ContentHTML = htmlsanitize.Clean(p.ContentHTML)
	if err := ValidateCanonicalURL(p.CanonicalURL); err != nil {
		return 0, err
	}
	p.CanonicalURL = strings.TrimSpace(p.CanonicalURL)
	if p.Slug == "" {
		p.Slug = Slugify(p.Title)
	}
	if p.Type == "" {
		p.Type = "post"
	}
	if p.Status == "" {
		p.Status = "draft"
	}
	p.Language = NormalizeLanguage(p.Language)
	var published any
	if !p.PublishedAt.IsZero() {
		published = p.PublishedAt
	} else if p.Status == "published" {
		published = s.now()
	}
	var catID, featID, ogID, reviewerID any
	if p.ReviewerID > 0 {
		reviewerID = p.ReviewerID
	}
	if p.CategoryID > 0 {
		catID = p.CategoryID
	}
	if p.FeaturedImageID > 0 {
		featID = p.FeaturedImageID
	}
	if p.OGImageID > 0 {
		ogID = p.OGImageID
	}
	// Keadaan sebelum update untuk hook OnPostChange (IndexNow):
	// slug/bahasa/status lama menentukan URL lama yang perlu
	// diping sebagai terhapus bila berubah/diturunkan.
	var before *Post
	if p.ID > 0 && s.OnPostChange != nil {
		if prev, found, err := s.PostVisibilityState(ctx, p.ID); err == nil && found {
			before = &prev
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if p.ID == 0 {
		var groupID any
		if p.TranslationGroupID > 0 {
			groupID = p.TranslationGroupID
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO posts
			(author_id, reviewer_id, category_id, type, language, translation_group_id, title, slug, excerpt, content, status,
			 published_at, featured_image_id, meta_title, meta_description,
			 focus_keyword, canonical_url, og_image_id)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			p.AuthorID, reviewerID, catID, p.Type, p.Language, groupID, p.Title, p.Slug, p.Excerpt, p.ContentHTML,
			p.Status, published, featID, p.MetaTitle, p.MetaDescription,
			p.FocusKeyword, p.CanonicalURL, ogID)
		if err != nil {
			return 0, err
		}
		p.ID, _ = res.LastInsertId()
	} else {
		// Revisi: snapshot keadaan SEBELUM update (hanya jalur admin
		// yang mengisi RevisionAuthorID), dalam transaksi yang sama
		// supaya snapshot dan update berhasil/gagal bersama.
		if p.RevisionAuthorID > 0 {
			if err := snapshotRevisionTx(ctx, tx, p.ID, p.RevisionAuthorID); err != nil {
				return 0, err
			}
		}
		var groupID any
		if p.TranslationGroupID > 0 {
			groupID = p.TranslationGroupID
		}
		_, err := tx.ExecContext(ctx, `UPDATE posts SET author_id=?, reviewer_id=?, category_id=?,
			type=?, language=?, translation_group_id=?, title=?, slug=?, excerpt=?, content=?, status=?, published_at=?,
			featured_image_id=?, meta_title=?, meta_description=?, focus_keyword=?,
			canonical_url=?, og_image_id=? WHERE id=?`,
			p.AuthorID, reviewerID, catID, p.Type, p.Language, groupID, p.Title, p.Slug, p.Excerpt, p.ContentHTML,
			p.Status, published, featID, p.MetaTitle, p.MetaDescription,
			p.FocusKeyword, p.CanonicalURL, ogID, p.ID)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM post_tags WHERE post_id=?", p.ID); err != nil {
			return 0, err
		}
	}
	// Tautan terjemahan: TranslationOfID >0 menautkan ke artikel
	// bahasa lain (group bersama dibuat bila belum ada), -1 melepas.
	if p.TranslationOfID == -1 {
		if _, err := tx.ExecContext(ctx,
			"UPDATE posts SET translation_group_id=NULL WHERE id=?", p.ID); err != nil {
			return 0, err
		}
		p.TranslationGroupID = 0
	} else if p.TranslationOfID > 0 {
		if p.TranslationOfID == p.ID {
			return 0, errors.New("artikel tidak bisa jadi terjemahan dirinya sendiri")
		}
		var otherLang string
		var otherGroup sql.NullInt64
		err := tx.QueryRowContext(ctx,
			"SELECT COALESCE(language,'id'), translation_group_id FROM posts WHERE id=?",
			p.TranslationOfID).Scan(&otherLang, &otherGroup)
		if errors.Is(err, sql.ErrNoRows) {
			return 0, errors.New("artikel pasangan terjemahan tidak ditemukan")
		}
		if err != nil {
			return 0, err
		}
		if NormalizeLanguage(otherLang) == p.Language {
			return 0, errors.New("pasangan terjemahan harus bahasa yang berbeda")
		}
		group := otherGroup.Int64
		if group == 0 {
			group = p.TranslationOfID
		}
		// Satu bahasa maksimal satu artikel per group.
		var clash int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM posts WHERE translation_group_id=?
			 AND language=? AND id<>?`, group, p.Language, p.ID).Scan(&clash); err != nil {
			return 0, err
		}
		if clash > 0 {
			return 0, errors.New("group terjemahan itu sudah punya artikel bahasa ini")
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE posts SET translation_group_id=? WHERE id IN (?,?)",
			group, p.ID, p.TranslationOfID); err != nil {
			return 0, err
		}
		p.TranslationGroupID = group
	}
	for _, t := range p.Tags {
		if t.ID == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT IGNORE INTO post_tags (post_id, tag_id) VALUES (?,?)", p.ID, t.ID); err != nil {
			return 0, err
		}
	}
	// Seri artikel (kartu #63): hanya diterapkan bila pemanggil
	// eksplisit mengisi SeriesSet (editor admin/API/MCP). Jalur lain
	// (workflow, translate, impor) mempertahankan relasi lama.
	// SeriesID 0 = lepas dari seri; artikel boleh tanpa seri.
	if p.SeriesSet {
		if _, err := tx.ExecContext(ctx,
			"DELETE FROM post_series WHERE post_id=?", p.ID); err != nil {
			return 0, err
		}
		if p.SeriesID > 0 {
			if p.Type != "post" {
				return 0, errors.New("hanya artikel yang bisa masuk seri, bukan halaman")
			}
			var seriesLang string
			err := tx.QueryRowContext(ctx,
				"SELECT COALESCE(language,'id') FROM series WHERE id=?",
				p.SeriesID).Scan(&seriesLang)
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.New("seri tidak ditemukan")
			}
			if err != nil {
				return 0, err
			}
			if NormalizeLanguage(seriesLang) != p.Language {
				return 0, errors.New("bahasa seri harus sama dengan bahasa artikel")
			}
			order := p.SeriesOrder
			if order <= 0 {
				// Tanpa nomor: bagian berikutnya di akhir seri.
				if err := tx.QueryRowContext(ctx,
					`SELECT COALESCE(MAX(sort_order),0)+1 FROM post_series
					 WHERE series_id=?`, p.SeriesID).Scan(&order); err != nil {
					return 0, err
				}
			}
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO post_series (post_id, series_id, sort_order) VALUES (?,?,?)",
				p.ID, p.SeriesID, order); err != nil {
				return 0, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	if s.OnPostChange != nil {
		after := p
		if t, ok := published.(time.Time); ok {
			after.PublishedAt = t
		}
		s.OnPostChange(ctx, before, &after)
	}
	return p.ID, nil
}

func (s *Store) DeletePost(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	var before *Post
	if s.OnPostChange != nil {
		if prev, found, err := s.PostVisibilityState(ctx, id); err == nil && found {
			before = &prev
		}
	}
	if _, err := s.DB.ExecContext(ctx, "DELETE FROM posts WHERE id=?", id); err != nil {
		return err
	}
	if s.OnPostChange != nil && before != nil {
		s.OnPostChange(ctx, before, nil)
	}
	return nil
}

// Categories/Tags/Users untuk admin dan form.
func (s *Store) Categories(ctx context.Context) ([]Category, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		"SELECT id, slug, name, COALESCE(description,'') FROM categories ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Slug, &c.Name, &c.Description); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) SaveCategory(ctx context.Context, c Category) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if c.Slug == "" {
		c.Slug = Slugify(c.Name)
	}
	if c.ID == 0 {
		_, err := s.DB.ExecContext(ctx,
			`INSERT INTO categories (name, slug, description) VALUES (?,?,?)
			 ON DUPLICATE KEY UPDATE name=VALUES(name), description=VALUES(description)`,
			c.Name, c.Slug, c.Description)
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE categories SET name=?, slug=?, description=? WHERE id=?", c.Name, c.Slug, c.Description, c.ID)
	return err
}

func (s *Store) DeleteCategory(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM categories WHERE id=?", id)
	return err
}

func (s *Store) Tags(ctx context.Context) ([]Tag, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, "SELECT id, slug, name FROM tags ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Tag
	for rows.Next() {
		var t Tag
		if err := rows.Scan(&t.ID, &t.Slug, &t.Name); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) SaveTag(ctx context.Context, t Tag) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if t.Slug == "" {
		t.Slug = Slugify(t.Name)
	}
	if t.ID == 0 {
		_, err := s.DB.ExecContext(ctx, "INSERT INTO tags (name, slug) VALUES (?,?)", t.Name, t.Slug)
		return err
	}
	_, err := s.DB.ExecContext(ctx, "UPDATE tags SET name=?, slug=? WHERE id=?", t.Name, t.Slug, t.ID)
	return err
}

func (s *Store) DeleteTag(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM tags WHERE id=?", id)
	return err
}

// EnsureTag membuat tag bila belum ada (dipakai API/importer).
func (s *Store) EnsureTag(ctx context.Context, name string) (Tag, error) {
	if err := s.requireDB(); err != nil {
		return Tag{}, err
	}
	slug := Slugify(name)
	if _, err := s.DB.ExecContext(ctx,
		"INSERT INTO tags (name, slug) VALUES (?,?) ON DUPLICATE KEY UPDATE name=VALUES(name)",
		name, slug); err != nil {
		return Tag{}, err
	}
	var t Tag
	err := s.DB.QueryRowContext(ctx, "SELECT id, slug, name FROM tags WHERE slug=?", slug).
		Scan(&t.ID, &t.Slug, &t.Name)
	return t, err
}

func (s *Store) Users(ctx context.Context) ([]User, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT u.id, u.username, u.email, u.display_name, u.slug, COALESCE(u.bio,''),
		        u.role, u.is_active, `+authorProfileColumns+`
		 FROM users u LEFT JOIN media am ON am.id = u.avatar_media_id
		 ORDER BY u.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var active int
		dests := []any{&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Slug, &u.Bio, &u.Role, &active}
		if err := rows.Scan(append(dests, profileScanDests(&u)...)...); err != nil {
			return nil, err
		}
		u.IsActive = active != 0
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	if err := s.requireDB(); err != nil {
		return User{}, err
	}
	var u User
	var enabledAt, lastLogin sql.NullTime
	var active int
	err := s.DB.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.email, u.password_hash, u.display_name, u.slug,
		        COALESCE(u.bio,''), u.role, u.totp_enabled_at, u.is_active, u.last_login_at, `+
			authorProfileColumns+`
		 FROM users u LEFT JOIN media am ON am.id = u.avatar_media_id
		 WHERE u.username=?`, username).
		Scan(append([]any{&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.DisplayName,
			&u.Slug, &u.Bio, &u.Role, &enabledAt, &active, &lastLogin},
			profileScanDests(&u)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrPostNotFound
	}
	u.IsActive = active != 0
	if enabledAt.Valid {
		u.TOTPEnabledAt = enabledAt.Time
	}
	if lastLogin.Valid {
		u.LastLoginAt = lastLogin.Time
	}
	return u, err
}

func (s *Store) UserBySlug(ctx context.Context, slug string) (User, error) {
	if err := s.requireDB(); err != nil {
		return User{}, err
	}
	var u User
	var active int
	err := s.DB.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.email, u.display_name, u.slug, COALESCE(u.bio,''),
		        u.role, u.is_active, `+authorProfileColumns+`
		 FROM users u LEFT JOIN media am ON am.id = u.avatar_media_id
		 WHERE u.slug=?`, slug).
		Scan(append([]any{&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Slug,
			&u.Bio, &u.Role, &active}, profileScanDests(&u)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrPostNotFound
	}
	u.IsActive = active != 0
	return u, err
}

// UpsertUser membuat/memperbarui user by username (seed/importer).
// PasswordHash kosong berarti tidak mengubah hash yang ada.
func (s *Store) UpsertUser(ctx context.Context, u User) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if u.Slug == "" {
		u.Slug = Slugify(u.DisplayName)
	}
	u.Role = NormalizeRole(u.Role)
	_, err := s.DB.ExecContext(ctx, `INSERT INTO users
		(username, email, password_hash, display_name, slug, bio, bio_en,
		 avatar_media_id, website_url, linkedin_url, github_url,
		 instagram_url, x_url, youtube_url, expertise, expertise_en, role)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE email=VALUES(email), display_name=VALUES(display_name),
		slug=VALUES(slug), bio=VALUES(bio), bio_en=VALUES(bio_en),
		avatar_media_id=VALUES(avatar_media_id), website_url=VALUES(website_url),
		linkedin_url=VALUES(linkedin_url), github_url=VALUES(github_url),
		instagram_url=VALUES(instagram_url), x_url=VALUES(x_url),
		youtube_url=VALUES(youtube_url), expertise=VALUES(expertise),
		expertise_en=VALUES(expertise_en), role=VALUES(role),
		password_hash=IF(VALUES(password_hash)='', password_hash, VALUES(password_hash))`,
		u.Username, u.Email, u.PasswordHash, u.DisplayName, u.Slug, u.Bio, u.BioEN,
		avatarArg(u.AvatarMediaID), u.WebsiteURL, u.LinkedInURL, u.GitHubURL,
		u.InstagramURL, u.XURL, u.YouTubeURL, u.Expertise, u.ExpertiseEN, u.Role)
	if err != nil {
		return 0, err
	}
	got, err := s.UserByUsername(ctx, u.Username)
	return got.ID, err
}

func (s *Store) CreateSession(ctx context.Context, id string, userID int64, expires time.Time) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"INSERT INTO sessions (id, user_id, expires_at) VALUES (?,?,?)", id, userID, expires)
	return err
}

func (s *Store) UserBySession(ctx context.Context, id string) (User, error) {
	if err := s.requireDB(); err != nil {
		return User{}, err
	}
	var u User
	var enabledAt sql.NullTime
	var active int
	err := s.DB.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.email, u.display_name, u.slug, COALESCE(u.bio,''),
		        u.role, u.totp_enabled_at, u.is_active, `+authorProfileColumns+`
		 FROM sessions s JOIN users u ON u.id=s.user_id
		 LEFT JOIN media am ON am.id = u.avatar_media_id
		 WHERE s.id=? AND s.expires_at>? AND u.is_active=1`, id, s.now()).
		Scan(append([]any{&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Slug,
			&u.Bio, &u.Role, &enabledAt, &active}, profileScanDests(&u)...)...)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrPostNotFound
	}
	u.IsActive = active != 0
	if enabledAt.Valid {
		u.TOTPEnabledAt = enabledAt.Time
	}
	return u, err
}

// UserBySessionLegacy mencari sesi lama yang masih tersimpan
// plaintext (sebelum sesi di-hash), lalu mengganti barisnya dengan
// hash supaya dump DB berikutnya tidak memuat token sesi utuh.
func (s *Store) UserBySessionLegacy(ctx context.Context, plainID, hashedID string) (User, error) {
	u, err := s.UserBySession(ctx, plainID)
	if err != nil {
		return u, err
	}
	_, _ = s.DB.ExecContext(ctx, "UPDATE sessions SET id=? WHERE id=?", hashedID, plainID)
	return u, nil
}

func (s *Store) DeleteSession(ctx context.Context, id string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM sessions WHERE id=?", id)
	return err
}

func (s *Store) CreateMedia(ctx context.Context, m Media, uploadedBy int64) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	var by any
	if uploadedBy > 0 {
		by = uploadedBy
	}
	var webpPath, thumbPath, width, height any
	if m.WebPPath != "" {
		webpPath = m.WebPPath
	}
	if m.ThumbPath != "" {
		thumbPath = m.ThumbPath
	}
	if m.Width > 0 {
		width = m.Width
	}
	if m.Height > 0 {
		height = m.Height
	}
	if len(m.Variants) == 0 {
		res, err := s.DB.ExecContext(ctx,
			`INSERT INTO media (file_name, file_path, webp_path, thumb_path, mime_type,
			 file_size, width, height, alt_text, uploaded_by)
			 VALUES (?,?,?,?,?,?,?,?,?,?)`, m.FileName, m.FilePath, webpPath, thumbPath,
			m.MimeType, m.FileSize, width, height, m.AltText, by)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`INSERT INTO media (file_name, file_path, webp_path, thumb_path, mime_type,
		 file_size, width, height, alt_text, uploaded_by)
		 VALUES (?,?,?,?,?,?,?,?,?,?)`, m.FileName, m.FilePath, webpPath, thumbPath,
		m.MimeType, m.FileSize, width, height, m.AltText, by)
	if err != nil {
		return 0, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err := insertVariantsTx(ctx, tx, id, m.Variants); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return id, nil
}

func (s *Store) UpdateMediaAlt(ctx context.Context, id int64, alt string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "UPDATE media SET alt_text=? WHERE id=?", alt, id)
	return err
}

// VerifyAPIToken mengecek hash token dan mencatat pemakaian terakhir.
func (s *Store) VerifyAPIToken(ctx context.Context, tokenHash string) bool {
	if s.DB == nil || tokenHash == "" {
		return false
	}
	var id int64
	err := s.DB.QueryRowContext(ctx,
		"SELECT id FROM api_tokens WHERE token_hash=? AND revoked_at IS NULL", tokenHash).Scan(&id)
	if err != nil {
		return false
	}
	_, _ = s.DB.ExecContext(ctx, "UPDATE api_tokens SET last_used_at=NOW() WHERE id=?", id)
	return true
}

func (s *Store) UpsertAPIToken(ctx context.Context, name, tokenHash string) error {
	return s.UpsertAPITokenForUser(ctx, name, tokenHash, "", 0)
}

// UpsertAPITokenForUser seperti UpsertAPIToken + scope + pemilik
// (token installer/seed terikat admin pertamanya untuk MCP).
func (s *Store) UpsertAPITokenForUser(ctx context.Context, name, tokenHash, scopes string, userID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	var owner any
	if userID > 0 {
		owner = userID
	}
	if scopes == "" {
		scopes = "posts:read,posts:write"
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO api_tokens (name, token_hash, scopes, user_id) VALUES (?,?,?,?)
		 ON DUPLICATE KEY UPDATE name=VALUES(name), scopes=VALUES(scopes),
		 user_id=VALUES(user_id), revoked_at=NULL`, name, tokenHash, scopes, owner)
	return err
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify mengubah judul/nama jadi slug URL bentuk WordPress.
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
}

// UniqueSlugLang mengembalikan slug yang belum dipakai artikel lain
// dalam bahasa yang sama (slug unik per bahasa, migration 0009):
// base, lalu base-2, base-3, dst. Dipakai auto-translate untuk slug
// draft dari judul terjemahan.
func (s *Store) UniqueSlugLang(ctx context.Context, base, lang string) (string, error) {
	if err := s.requireDB(); err != nil {
		return "", err
	}
	base = Slugify(base)
	if base == "" {
		base = "artikel"
	}
	lang = NormalizeLanguage(lang)
	slug := base
	for i := 2; ; i++ {
		var n int
		err := s.DB.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM posts WHERE language=? AND slug=?", lang, slug).Scan(&n)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return slug, nil
		}
		slug = fmt.Sprintf("%s-%d", base, i)
	}
}

// EnsureTagWithSlug seperti EnsureTag tapi slug persis yang diminta
// (slug tag WordPress dipertahankan apa adanya saat impor).
func (s *Store) EnsureTagWithSlug(ctx context.Context, name, slug string) (Tag, error) {
	if err := s.requireDB(); err != nil {
		return Tag{}, err
	}
	if slug == "" {
		slug = Slugify(name)
	}
	if _, err := s.DB.ExecContext(ctx,
		"INSERT INTO tags (name, slug) VALUES (?,?) ON DUPLICATE KEY UPDATE name=VALUES(name)",
		name, slug); err != nil {
		return Tag{}, err
	}
	var t Tag
	err := s.DB.QueryRowContext(ctx, "SELECT id, slug, name FROM tags WHERE slug=?", slug).
		Scan(&t.ID, &t.Slug, &t.Name)
	return t, err
}

// PublicCategories kategori untuk menu frontend. Mode dummy memakai
// daftar contoh; mode database selalu dari tabel categories.
func (s *Store) PublicCategories(ctx context.Context) ([]Category, error) {
	if s.DB == nil {
		return DummyCategories, nil
	}
	return s.Categories(ctx)
}

// PublicPages halaman statis terbit untuk menu header/footer.
// Fresh install tidak punya halaman bawaan, jadi hasilnya kosong
// sampai admin membuat halaman atau importer membawa halaman sumber.
func (s *Store) PublicPages(ctx context.Context) ([]Post, error) {
	return s.PublicPagesLang(ctx, "id")
}

// PublicPagesLang halaman statis terbit satu bahasa untuk menu.
func (s *Store) PublicPagesLang(ctx context.Context, lang string) ([]Post, error) {
	if s.DB == nil {
		return nil, nil
	}
	now := s.now()
	return s.queryPosts(ctx,
		"p.type='page' AND p.language=? AND "+visibleWhere+" ORDER BY p.title ASC",
		NormalizeLanguage(lang), now, now)
}

// SeedWelcomePosts artikel pertama dwibahasa berpasangan untuk fresh
// install (Halo dari JuGoBlog + Hello from JuGoBlog). Idempotent by
// slug+bahasa: yang sudah ada diperbarui, pasangan ditautkan.
func (s *Store) SeedWelcomePosts(ctx context.Context, authorID, categoryID int64, siteTitle string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	now := s.now()
	idPost := Post{
		AuthorID: authorID, CategoryID: categoryID, Type: "post", Language: "id",
		Title: "Halo dari JuGoBlog", Slug: "halo-dari-jugoblog",
		Excerpt:     "Artikel pertama situs ini, dibuat otomatis oleh installer JuGoBlog.",
		ContentHTML: "<p>Selamat datang di <strong>" + html.EscapeString(siteTitle) + "</strong>. Situs ini berjalan di JuGoBlog, CMS bikinan Junandia dari Golang. Masuk ke <a href=\"/admin/\">panel admin</a> untuk menulis artikel pertama Anda, lalu hapus atau ubah artikel contoh ini. Versi Inggrisnya ada di <a href=\"/en/hello-from-jugoblog/\">Hello from JuGoBlog</a>.</p>",
		Status:      "published", PublishedAt: now,
	}
	if existing, err := s.PostBySlugLang(ctx, idPost.Slug, "id"); err == nil {
		idPost.ID = existing.ID
		idPost.TranslationGroupID = existing.TranslationGroupID
	}
	idID, err := s.SavePost(ctx, idPost)
	if err != nil {
		return err
	}
	enPost := Post{
		AuthorID: authorID, CategoryID: categoryID, Type: "post", Language: "en",
		TranslationOfID: idID,
		Title:           "Hello from JuGoBlog", Slug: "hello-from-jugoblog",
		Excerpt:     "The first post on this site, created automatically by the JuGoBlog installer.",
		ContentHTML: "<p>Welcome to <strong>" + html.EscapeString(siteTitle) + "</strong>. This site runs on JuGoBlog, a CMS built by Junandia in Go. Sign in to the <a href=\"/admin/\">admin panel</a> to write your first real post, then edit or delete this sample. The Indonesian version is <a href=\"/halo-dari-jugoblog/\">Halo dari JuGoBlog</a>.</p>",
		Status:      "published", PublishedAt: now,
	}
	if existing, err := s.PostBySlugLang(ctx, enPost.Slug, "en"); err == nil {
		enPost.ID = existing.ID
	}
	_, err = s.SavePost(ctx, enPost)
	return err
}
