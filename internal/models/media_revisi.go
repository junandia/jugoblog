package models

import (
	"context"
	"database/sql"
	"errors"

	"github.com/junandia/jugoblog/internal/htmlsanitize"
)

// MaxRevisions adalah jumlah revisi terakhir yang disimpan per artikel.
const MaxRevisions = 20

const mediaColumns = `id, file_name, file_path, COALESCE(webp_path,''),
	COALESCE(thumb_path,''), mime_type, file_size, COALESCE(width,0),
	COALESCE(height,0), COALESCE(alt_text,''), COALESCE(uploaded_by,0), created_at`

func scanMedia(rows interface{ Scan(...any) error }) (Media, error) {
	var m Media
	err := rows.Scan(&m.ID, &m.FileName, &m.FilePath, &m.WebPPath, &m.ThumbPath,
		&m.MimeType, &m.FileSize, &m.Width, &m.Height, &m.AltText,
		&m.UploadedBy, &m.CreatedAt)
	return m, err
}

// ListMedia semua media untuk media library + picker, terbaru dulu.
func (s *Store) ListMedia(ctx context.Context, limit int) ([]Media, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+mediaColumns+" FROM media ORDER BY id DESC LIMIT ?", limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Media
	for rows.Next() {
		m, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := s.loadVariants(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetMedia satu media by id.
func (s *Store) GetMedia(ctx context.Context, id int64) (Media, error) {
	if err := s.requireDB(); err != nil {
		return Media{}, err
	}
	m, err := scanMedia(s.DB.QueryRowContext(ctx,
		"SELECT "+mediaColumns+" FROM media WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Media{}, ErrPostNotFound
	}
	if err != nil {
		return Media{}, err
	}
	one := []Media{m}
	if err := s.loadVariants(ctx, one); err != nil {
		return Media{}, err
	}
	return one[0], nil
}

// DeleteMedia menghapus baris media. Referensi featured/og image di
// posts lepas sendiri lewat FK ON DELETE SET NULL. File fisik
// dihapus pemanggil (controller) setelah baris terhapus.
func (s *Store) DeleteMedia(ctx context.Context, id int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx, "DELETE FROM media WHERE id=?", id)
	return err
}

// snapshotRevisionTx menyimpan keadaan posts saat ini sebagai revisi
// atas nama editorID, lalu memangkas ke MaxRevisions terakhir.
// Jalan di dalam transaksi pemanggil (SavePost / RestoreRevision).
func snapshotRevisionTx(ctx context.Context, tx *sql.Tx, postID, editorID int64) error {
	var editor any
	if editorID > 0 {
		editor = editorID
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO post_revisions
		(post_id, author_id, title, excerpt, content, status, meta_title,
		 meta_description, focus_keyword, canonical_url, featured_image_id,
		 category_id)
		SELECT id, ?, title, excerpt, content, status, meta_title,
		 meta_description, focus_keyword, canonical_url, featured_image_id,
		 category_id FROM posts WHERE id=?`, editor, postID)
	if err != nil {
		return err
	}
	return pruneRevisionsTx(ctx, tx, postID)
}

// pruneRevisionsTx menghapus revisi lebih tua dari MaxRevisions
// terakhir (urut id, karena created_at hanya presisi detik).
func pruneRevisionsTx(ctx context.Context, tx *sql.Tx, postID int64) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM post_revisions
		WHERE post_id=? AND id NOT IN (
			SELECT id FROM (
				SELECT id FROM post_revisions WHERE post_id=?
				ORDER BY id DESC LIMIT ?
			) AS keep_ids
		)`, postID, postID, MaxRevisions)
	return err
}

const revisionColumns = `r.id, r.post_id, COALESCE(r.author_id,0),
	COALESCE(u.display_name,''), r.title, COALESCE(r.excerpt,''),
	r.content, r.status, COALESCE(r.meta_title,''),
	COALESCE(r.meta_description,''), COALESCE(r.focus_keyword,''),
	COALESCE(r.canonical_url,''), COALESCE(r.featured_image_id,0),
	COALESCE(r.category_id,0), r.created_at`

const revisionJoins = `FROM post_revisions r
	LEFT JOIN users u ON u.id = r.author_id`

func scanRevision(rows interface{ Scan(...any) error }) (PostRevision, error) {
	var rev PostRevision
	err := rows.Scan(&rev.ID, &rev.PostID, &rev.AuthorID, &rev.AuthorName,
		&rev.Title, &rev.Excerpt, &rev.ContentHTML, &rev.Status,
		&rev.MetaTitle, &rev.MetaDescription, &rev.FocusKeyword,
		&rev.CanonicalURL, &rev.FeaturedImageID, &rev.CategoryID, &rev.CreatedAt)
	return rev, err
}

// ListRevisions revisi satu artikel, terbaru dulu.
func (s *Store) ListRevisions(ctx context.Context, postID int64) ([]PostRevision, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		"SELECT "+revisionColumns+" "+revisionJoins+
			" WHERE r.post_id=? ORDER BY r.id DESC LIMIT ?", postID, MaxRevisions)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PostRevision
	for rows.Next() {
		rev, err := scanRevision(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rev)
	}
	return out, rows.Err()
}

// GetRevision satu revisi milik artikel tertentu.
func (s *Store) GetRevision(ctx context.Context, postID, revID int64) (PostRevision, error) {
	if err := s.requireDB(); err != nil {
		return PostRevision{}, err
	}
	rev, err := scanRevision(s.DB.QueryRowContext(ctx,
		"SELECT "+revisionColumns+" "+revisionJoins+
			" WHERE r.post_id=? AND r.id=?", postID, revID))
	if errors.Is(err, sql.ErrNoRows) {
		return PostRevision{}, ErrPostNotFound
	}
	return rev, err
}

// RestoreRevision menerapkan revisi pilihan ke artikel. Keadaan saat
// ini disimpan dulu sebagai revisi baru (atas nama editor), jadi
// restore bisa dibatalkan dengan restore revisi baru itu. Slug, tipe,
// author, tanggal terbit, dan tag tidak diubah revisi.
func (s *Store) RestoreRevision(ctx context.Context, postID, revID, editorID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	// Keadaan sebelum restore untuk hook OnPostChange (IndexNow
	// #65): restore mengubah isi/status artikel terbit.
	var before *Post
	if s.OnPostChange != nil {
		if prev, found, err := s.PostVisibilityState(ctx, postID); err == nil && found {
			before = &prev
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var rev PostRevision
	var featuredID, categoryID sql.NullInt64
	err = tx.QueryRowContext(ctx, `SELECT title, COALESCE(excerpt,''), content,
		status, COALESCE(meta_title,''), COALESCE(meta_description,''),
		COALESCE(focus_keyword,''), COALESCE(canonical_url,''),
		featured_image_id, category_id
		FROM post_revisions WHERE post_id=? AND id=?`, postID, revID).
		Scan(&rev.Title, &rev.Excerpt, &rev.ContentHTML, &rev.Status,
			&rev.MetaTitle, &rev.MetaDescription, &rev.FocusKeyword,
			&rev.CanonicalURL, &featuredID, &categoryID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrPostNotFound
	}
	if err != nil {
		return err
	}
	// Featured/kategori di revisi bisa sudah terhapus sejak snapshot;
	// FK posts akan menolak id yatim, jadi kosongkan bila tidak ada.
	var featArg, catArg any
	if featuredID.Valid {
		var n int
		if err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM media WHERE id=?", featuredID.Int64).Scan(&n); err == nil && n > 0 {
			featArg = featuredID.Int64
		}
	}
	if categoryID.Valid {
		var n int
		if err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM categories WHERE id=?", categoryID.Int64).Scan(&n); err == nil && n > 0 {
			catArg = categoryID.Int64
		}
	}
	if err := snapshotRevisionTx(ctx, tx, postID, editorID); err != nil {
		return err
	}
	// Revisi lama bisa berisi HTML sebelum sanitasi A1 ada; bersihkan
	// lagi saat restore supaya payload lama tidak hidup kembali.
	rev.ContentHTML = htmlsanitize.Clean(rev.ContentHTML)
	res, err := tx.ExecContext(ctx, `UPDATE posts SET title=?, excerpt=?,
		content=?, status=?, meta_title=?, meta_description=?,
		focus_keyword=?, canonical_url=?, featured_image_id=?, category_id=?
		WHERE id=?`, rev.Title, rev.Excerpt, rev.ContentHTML, rev.Status,
		rev.MetaTitle, rev.MetaDescription, rev.FocusKeyword, rev.CanonicalURL,
		featArg, catArg, postID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPostNotFound
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if s.OnPostChange != nil {
		if after, found, err := s.PostVisibilityState(ctx, postID); err == nil && found {
			s.OnPostChange(ctx, before, &after)
		}
	}
	return nil
}
