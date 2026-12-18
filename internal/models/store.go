package models

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"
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
	COALESCE(p.category_id,0), COALESCE(c.slug,''), COALESCE(c.name,''),
	p.type, p.title, p.slug, COALESCE(p.excerpt,''), p.content, p.status,
	p.published_at, COALESCE(p.featured_image_id,0),
	COALESCE(fm.file_path,''), COALESCE(fm.webp_path,''),
	COALESCE(fm.thumb_path,''), COALESCE(fm.alt_text,''),
	COALESCE(p.meta_title,''), COALESCE(p.meta_description,''),
	COALESCE(p.focus_keyword,''), COALESCE(p.canonical_url,''),
	COALESCE(p.og_image_id,0), COALESCE(om.file_path,''),
	p.created_at, p.updated_at`

const postJoins = `FROM posts p
	JOIN users u ON u.id = p.author_id
	LEFT JOIN categories c ON c.id = p.category_id
	LEFT JOIN media fm ON fm.id = p.featured_image_id
	LEFT JOIN media om ON om.id = p.og_image_id`

// visibleWhere adalah syarat artikel tampil publik (termasuk scheduled
// yang jamnya sudah tiba). Dua parameter: now, now.
const visibleWhere = `((p.status='published' AND (p.published_at IS NULL OR p.published_at<=?))
	OR (p.status='scheduled' AND p.published_at IS NOT NULL AND p.published_at<=?))`

func scanPost(rows interface{ Scan(...any) error }) (Post, error) {
	var p Post
	var published sql.NullTime
	err := rows.Scan(&p.ID, &p.AuthorID, &p.AuthorName, &p.AuthorSlug,
		&p.CategoryID, &p.CategorySlug, &p.CategoryName,
		&p.Type, &p.Title, &p.Slug, &p.Excerpt, &p.ContentHTML, &p.Status,
		&published, &p.FeaturedImageID, &p.FeaturedImageURL,
		&p.FeaturedImageWebPURL, &p.FeaturedImageThumbURL, &p.FeaturedImageAlt,
		&p.MetaTitle, &p.MetaDescription, &p.FocusKeyword, &p.CanonicalURL,
		&p.OGImageID, &p.OGImageURL, &p.CreatedAt, &p.UpdatedAt)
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
	if s.DB == nil {
		return PublishedPosts(), nil
	}
	if limit <= 0 {
		limit = 20
	}
	now := s.now()
	return s.queryPosts(ctx, "p.type='post' AND "+visibleWhere+
		" ORDER BY p.published_at DESC, p.id DESC LIMIT ?", now, now, limit)
}

// PostBySlug mengembalikan artikel/halaman tampil publik by slug.
// Draft, scheduled belum waktunya, dan slug tak dikenal: ErrPostNotFound.
func (s *Store) PostBySlug(ctx context.Context, slug string) (Post, error) {
	if s.DB == nil {
		post, err := FindPostBySlug(slug)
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
	posts, err := s.queryPosts(ctx, "p.slug=? AND "+visibleWhere+" LIMIT 1", slug, now, now)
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
		for _, p := range PublishedPosts() {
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
	posts, err := s.queryPosts(ctx, "p.type='post' AND "+where+" AND "+visibleWhere+
		" ORDER BY p.published_at DESC, p.id DESC LIMIT 50", slug, now, now)
	return title, posts, err
}

// SitemapEntries mengembalikan slug+updated artikel/halaman tampil publik.
func (s *Store) SitemapEntries(ctx context.Context) ([]Post, error) {
	if s.DB == nil {
		return PublishedPosts(), nil
	}
	now := s.now()
	return s.queryPosts(ctx, visibleWhere+" ORDER BY p.published_at DESC LIMIT 5000", now, now)
}

// RedirectFor mencari redirect 301 untuk path lama.
func (s *Store) RedirectFor(ctx context.Context, path string) (string, int, bool) {
	if s.DB == nil {
		return "", 0, false
	}
	var target string
	var code int
	err := s.DB.QueryRowContext(ctx,
		"SELECT new_path, status_code FROM redirects WHERE old_path=?", path).Scan(&target, &code)
	if err != nil {
		return "", 0, false
	}
	return target, code, true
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
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	return s.queryPosts(ctx, "1=1 ORDER BY p.updated_at DESC LIMIT 200")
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

// SavePost insert (ID=0) atau update artikel + relasi tag-nya.
func (s *Store) SavePost(ctx context.Context, p Post) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if p.Slug == "" {
		p.Slug = Slugify(p.Title)
	}
	if p.Type == "" {
		p.Type = "post"
	}
	if p.Status == "" {
		p.Status = "draft"
	}
	var published any
	if !p.PublishedAt.IsZero() {
		published = p.PublishedAt
	} else if p.Status == "published" {
		published = s.now()
	}
	var catID, featID, ogID any
	if p.CategoryID > 0 {
		catID = p.CategoryID
	}
	if p.FeaturedImageID > 0 {
		featID = p.FeaturedImageID
	}
	if p.OGImageID > 0 {
		ogID = p.OGImageID
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if p.ID == 0 {
		res, err := tx.ExecContext(ctx, `INSERT INTO posts
			(author_id, category_id, type, title, slug, excerpt, content, status,
			 published_at, featured_image_id, meta_title, meta_description,
			 focus_keyword, canonical_url, og_image_id)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			p.AuthorID, catID, p.Type, p.Title, p.Slug, p.Excerpt, p.ContentHTML,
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
		_, err := tx.ExecContext(ctx, `UPDATE posts SET author_id=?, category_id=?,
			type=?, title=?, slug=?, excerpt=?, content=?, status=?, published_at=?,
			featured_image_id=?, meta_title=?, meta_description=?, focus_keyword=?,
			canonical_url=?, og_image_id=? WHERE id=?`,
			p.AuthorID, catID, p.Type, p.Title, p.Slug, p.Excerpt, p.ContentHTML,
			p.Status, published, featID, p.MetaTitle, p.MetaDescription,
			p.FocusKeyword, p.CanonicalURL, ogID, p.ID)
		if err != nil {
			return 0, err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM post_tags WHERE post_id=?", p.ID); err != nil {
			return 0, err
		}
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
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return p.ID, nil
}

func (s *Store) DeletePost(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM posts WHERE id=?", id)
	return err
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
		"SELECT id, username, email, display_name, slug, COALESCE(bio,''), role FROM users ORDER BY display_name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Slug, &u.Bio, &u.Role); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) UserByUsername(ctx context.Context, username string) (User, error) {
	if err := s.requireDB(); err != nil {
		return User{}, err
	}
	var u User
	var enabledAt sql.NullTime
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, username, email, password_hash, display_name, slug, COALESCE(bio,''), role, totp_enabled_at
		 FROM users WHERE username=?`, username).
		Scan(&u.ID, &u.Username, &u.Email, &u.PasswordHash, &u.DisplayName, &u.Slug, &u.Bio, &u.Role, &enabledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrPostNotFound
	}
	if enabledAt.Valid {
		u.TOTPEnabledAt = enabledAt.Time
	}
	return u, err
}

func (s *Store) UserBySlug(ctx context.Context, slug string) (User, error) {
	if err := s.requireDB(); err != nil {
		return User{}, err
	}
	var u User
	err := s.DB.QueryRowContext(ctx,
		`SELECT id, username, email, display_name, slug, COALESCE(bio,''), role
		 FROM users WHERE slug=?`, slug).
		Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Slug, &u.Bio, &u.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrPostNotFound
	}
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
	if u.Role == "" {
		u.Role = "author"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO users
		(username, email, password_hash, display_name, slug, bio, role)
		VALUES (?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE email=VALUES(email), display_name=VALUES(display_name),
		slug=VALUES(slug), bio=VALUES(bio), role=VALUES(role),
		password_hash=IF(VALUES(password_hash)='', password_hash, VALUES(password_hash))`,
		u.Username, u.Email, u.PasswordHash, u.DisplayName, u.Slug, u.Bio, u.Role)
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
	err := s.DB.QueryRowContext(ctx,
		`SELECT u.id, u.username, u.email, u.display_name, u.slug, COALESCE(u.bio,''), u.role, u.totp_enabled_at
		 FROM sessions s JOIN users u ON u.id=s.user_id
		 WHERE s.id=? AND s.expires_at>?`, id, s.now()).
		Scan(&u.ID, &u.Username, &u.Email, &u.DisplayName, &u.Slug, &u.Bio, &u.Role, &enabledAt)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrPostNotFound
	}
	if enabledAt.Valid {
		u.TOTPEnabledAt = enabledAt.Time
	}
	return u, err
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
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO api_tokens (name, token_hash) VALUES (?,?)
		 ON DUPLICATE KEY UPDATE name=VALUES(name), revoked_at=NULL`, name, tokenHash)
	return err
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify mengubah judul/nama jadi slug URL bentuk WordPress.
func Slugify(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = slugRe.ReplaceAllString(s, "-")
	return strings.Trim(s, "-")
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
	if s.DB == nil {
		return nil, nil
	}
	now := s.now()
	return s.queryPosts(ctx,
		"p.type='page' AND "+visibleWhere+" ORDER BY p.title ASC",
		now, now)
}

// RelatedPosts artikel terkait: kategori sama, tampil publik, bukan
// artikel itu sendiri. Tanpa kategori / tidak ada yang sekategori,
// cadangan artikel terbaru lain.
func (s *Store) RelatedPosts(ctx context.Context, post Post, limit int) ([]Post, error) {
	if limit <= 0 {
		limit = 3
	}
	if s.DB == nil {
		var same, other []Post
		for _, p := range PublishedPosts() {
			if p.Slug == post.Slug {
				continue
			}
			if post.CategorySlug != "" && p.CategorySlug == post.CategorySlug {
				same = append(same, p)
			} else {
				other = append(other, p)
			}
		}
		out := append(same, other...)
		if len(out) > limit {
			out = out[:limit]
		}
		return out, nil
	}
	now := s.now()
	if post.CategoryID > 0 {
		posts, err := s.queryPosts(ctx,
			"p.type='post' AND p.id<>? AND p.category_id=? AND "+visibleWhere+
				" ORDER BY p.published_at DESC, p.id DESC LIMIT ?",
			post.ID, post.CategoryID, now, now, limit)
		if err != nil || len(posts) > 0 {
			return posts, err
		}
	}
	return s.queryPosts(ctx,
		"p.type='post' AND p.id<>? AND "+visibleWhere+
			" ORDER BY p.published_at DESC, p.id DESC LIMIT ?",
		post.ID, now, now, limit)
}

// SearchPosts pencarian sederhana judul/excerpt/isi artikel tampil publik.
func (s *Store) SearchPosts(ctx context.Context, q string, limit int) ([]Post, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	if limit <= 0 {
		limit = 30
	}
	if s.DB == nil {
		needle := strings.ToLower(q)
		var out []Post
		for _, p := range PublishedPosts() {
			hay := strings.ToLower(p.Title + " " + p.Excerpt + " " +
				strings.Join(p.Content, " ") + " " + p.CategoryName)
			if strings.Contains(hay, needle) {
				out = append(out, p)
			}
		}
		return out, nil
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	like := "%" + esc + "%"
	now := s.now()
	return s.queryPosts(ctx,
		"p.type='post' AND (p.title LIKE ? OR p.excerpt LIKE ? OR p.content LIKE ?) AND "+
			visibleWhere+" ORDER BY p.published_at DESC, p.id DESC LIMIT ?",
		like, like, like, now, now, limit)
}
