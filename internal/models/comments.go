package models

import (
	"context"
	"strings"
	"time"
)

type Comment struct {
	ID, PostID, ParentID int64
	PostTitle, PostSlug  string
	AuthorName           string
	AuthorEmail          string
	Body                 string
	Status               string
	SpamScore            int
	IPHash               string
	UserAgent            string
	CreatedAt            time.Time
	Replies              []Comment
}

// SpamScore heuristik lokal tanpa layanan pihak ketiga/cookie.
func SpamScore(name, email, body string) int {
	s := strings.ToLower(name + " " + email + " " + body)
	score := 0
	links := strings.Count(s, "http://") + strings.Count(s, "https://") + strings.Count(s, "www.")
	if links > 0 {
		score += links * 2
	}
	for _, w := range []string{"casino", "judi", "slot gacor", "pinjaman online", "crypto giveaway", "viagra", "seo murah", "backlink murah", "klik di sini", "menang hadiah"} {
		if strings.Contains(s, w) {
			score += 3
		}
	}
	if len(body) > 2000 {
		score += 2
	}
	if strings.Count(body, "!") > 8 {
		score++
	}
	return score
}

func (s *Store) CreateComment(ctx context.Context, c Comment) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	var parent any
	if c.ParentID > 0 {
		parent = c.ParentID
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO comments
		(post_id,parent_id,author_name,author_email,body,status,spam_score,ip_hash,user_agent)
		VALUES (?,?,?,?,?,?,?,?,?)`, c.PostID, parent, c.AuthorName, c.AuthorEmail, c.Body, c.Status, c.SpamScore, c.IPHash, c.UserAgent)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func scanComments(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]Comment, error) {
	var out []Comment
	for rows.Next() {
		var c Comment
		var parent *int64
		if err := rows.Scan(&c.ID, &c.PostID, &parent, &c.AuthorName, &c.AuthorEmail, &c.Body, &c.Status, &c.SpamScore, &c.CreatedAt, &c.PostTitle, &c.PostSlug); err != nil {
			return nil, err
		}
		if parent != nil {
			c.ParentID = *parent
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

const commentCols = `c.id,c.post_id,c.parent_id,c.author_name,c.author_email,c.body,c.status,c.spam_score,c.created_at,p.title,p.slug`

func (s *Store) ApprovedComments(ctx context.Context, postID int64) ([]Comment, error) {
	if s.DB == nil {
		return nil, nil
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+commentCols+` FROM comments c JOIN posts p ON p.id=c.post_id
		WHERE c.post_id=? AND c.status='approved' ORDER BY c.created_at ASC LIMIT 200`, postID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	all, err := scanComments(rows)
	if err != nil {
		return nil, err
	}
	byID := map[int64]int{}
	var roots []Comment
	for _, c := range all {
		if c.ParentID == 0 {
			byID[c.ID] = len(roots)
			roots = append(roots, c)
		}
	}
	for _, c := range all {
		if c.ParentID > 0 {
			if i, ok := byID[c.ParentID]; ok {
				roots[i].Replies = append(roots[i].Replies, c)
			} else {
				roots = append(roots, c)
			}
		}
	}
	return roots, nil
}

func (s *Store) ListCommentsAdmin(ctx context.Context, status string) ([]Comment, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	q := `SELECT ` + commentCols + ` FROM comments c JOIN posts p ON p.id=c.post_id`
	var args []any
	if status != "" {
		q += ` WHERE c.status=?`
		args = append(args, status)
	}
	q += ` ORDER BY c.created_at DESC LIMIT 200`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanComments(rows)
}

func (s *Store) SetCommentStatus(ctx context.Context, id int64, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE comments SET status=? WHERE id=?`, status, id)
	return err
}
func (s *Store) DeleteComment(ctx context.Context, id int64) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM comments WHERE id=?`, id)
	return err
}
func (s *Store) RecentCommentsByIP(ctx context.Context, ipHash string, since time.Time) int {
	if s.DB == nil {
		return 0
	}
	var n int
	_ = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM comments WHERE ip_hash=? AND created_at>=?`, ipHash, since).Scan(&n)
	return n
}
func (s *Store) CommentCounts(ctx context.Context) map[string]int {
	out := map[string]int{}
	if s.DB == nil {
		return out
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT status,COUNT(*) FROM comments GROUP BY status`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var k string
		var n int
		if rows.Scan(&k, &n) == nil {
			out[k] = n
		}
	}
	return out
}

// GetComment satu komentar + judul/slug artikelnya (moderasi MCP/API).
func (s *Store) GetComment(ctx context.Context, id int64) (Comment, error) {
	if err := s.requireDB(); err != nil {
		return Comment{}, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT `+commentCols+` FROM comments c JOIN posts p ON p.id=c.post_id WHERE c.id=? LIMIT 1`, id)
	if err != nil {
		return Comment{}, err
	}
	defer rows.Close()
	out, err := scanComments(rows)
	if err != nil {
		return Comment{}, err
	}
	if len(out) == 0 {
		return Comment{}, ErrPostNotFound
	}
	return out[0], nil
}
