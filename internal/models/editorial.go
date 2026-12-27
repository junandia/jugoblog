package models

// Workflow editorial (kartu #61): komentar internal per artikel,
// penugasan reviewer, dan query kalender editorial bulanan.
// Komentar internal hanya dibaca panel admin (author pemilik
// artikel + editor/admin); tidak ada jalur publik/API publik yang
// mengembalikan baris tabel ini.

import (
	"context"
	"time"
)

// EditorialComment adalah satu komentar internal pada artikel.
type EditorialComment struct {
	ID        int64
	PostID    int64
	UserID    int64 // 0 bila penulis komentar sudah terhapus
	UserName  string
	UserRole  string
	Body      string
	CreatedAt time.Time
}

// ListEditorialComments komentar internal satu artikel, lama dulu
// (urutan diskusi). Maks 200 terakhir yang ditampilkan panel.
func (s *Store) ListEditorialComments(ctx context.Context, postID int64) ([]EditorialComment, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT ec.id, ec.post_id, COALESCE(ec.user_id,0),
		        COALESCE(u.display_name,''), COALESCE(u.role,''),
		        ec.body, ec.created_at
		 FROM editorial_comments ec
		 LEFT JOIN users u ON u.id = ec.user_id
		 WHERE ec.post_id=?
		 ORDER BY ec.id DESC LIMIT 200`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EditorialComment
	for rows.Next() {
		var c EditorialComment
		if err := rows.Scan(&c.ID, &c.PostID, &c.UserID, &c.UserName,
			&c.UserRole, &c.Body, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Query mengambil 200 terbaru; tampilkan urut diskusi (lama dulu).
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}

// AddEditorialComment menyimpan komentar internal; body sudah
// divalidasi/dipotong controller.
func (s *Store) AddEditorialComment(ctx context.Context, postID, userID int64, body string) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO editorial_comments (post_id, user_id, body) VALUES (?,?,?)`,
		postID, userID, body)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// SetPostReviewer menugaskan reviewer (editor/admin, divalidasi
// controller) ke artikel; reviewerID 0 melepas penugasan.
func (s *Store) SetPostReviewer(ctx context.Context, postID, reviewerID int64) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	var arg any
	if reviewerID > 0 {
		arg = reviewerID
	}
	res, err := s.DB.ExecContext(ctx,
		`UPDATE posts SET reviewer_id=? WHERE id=?`, arg, postID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Nilai sama persis juga RowsAffected=0 di MariaDB; cek
		// keberadaan agar tidak salah lapor tidak ditemukan.
		var count int
		if err := s.DB.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM posts WHERE id=?`, postID).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return ErrPostNotFound
		}
	}
	return nil
}

// EditorialCalendarPosts artikel kalender editorial pada rentang
// [start, end): status scheduled/published/approved/pending yang
// punya tanggal (published_at dipakai sebagai tanggal rencana
// untuk pending/approved). Draft tidak ikut kalender.
// categoryID/authorID 0 = tanpa filter. Urut tanggal lalu judul.
func (s *Store) EditorialCalendarPosts(ctx context.Context, start, end time.Time, categoryID, authorID int64) ([]Post, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	where := `p.type='post' AND p.status IN ('pending','approved','scheduled','published')
		AND p.published_at IS NOT NULL AND p.published_at>=? AND p.published_at<?`
	args := []any{start, end}
	if categoryID > 0 {
		where += ` AND p.category_id=?`
		args = append(args, categoryID)
	}
	if authorID > 0 {
		where += ` AND p.author_id=?`
		args = append(args, authorID)
	}
	where += ` ORDER BY p.published_at ASC, p.title ASC`
	return s.queryPosts(ctx, where, args...)
}
