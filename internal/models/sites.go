package models

import (
	"context"
	"strings"
	"time"
)

type Site struct {
	ID          int64
	Host        string
	Name        string
	Title       string
	Description string
	Theme       string
	Accent      string
	Active      bool
	CreatedAt   time.Time
	PostCount   int
}

var Themes = []string{"berita", "minimal", "gelap", "majalah"}

func NormalizeTheme(t string) string {
	for _, x := range Themes {
		if t == x {
			return t
		}
	}
	return "berita"
}
func NormalizeHost(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if i := strings.LastIndex(h, ":"); i > 0 {
		h = h[:i]
	}
	return strings.Trim(h, "[]")
}

func (s *Store) SiteByHost(ctx context.Context, host string) (Site, bool) {
	if s.DB == nil {
		return Site{ID: 1, Theme: "berita", Active: true}, true
	}
	var site Site
	var active int
	err := s.DB.QueryRowContext(ctx, `SELECT id,host,name,title,description,theme,accent,active,created_at
		FROM sites WHERE host=? AND active=1`, NormalizeHost(host)).
		Scan(&site.ID, &site.Host, &site.Name, &site.Title, &site.Description, &site.Theme, &site.Accent, &active, &site.CreatedAt)
	if err != nil {
		return Site{ID: 1, Theme: "berita", Active: true}, false
	}
	site.Active = active == 1
	site.Theme = NormalizeTheme(site.Theme)
	return site, true
}
func (s *Store) ListSites(ctx context.Context) ([]Site, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT s.id,s.host,s.name,s.title,s.description,s.theme,s.accent,s.active,s.created_at,
		(SELECT COUNT(*) FROM post_sites ps WHERE ps.site_id=s.id) FROM sites s ORDER BY s.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Site
	for rows.Next() {
		var site Site
		var active int
		if err := rows.Scan(&site.ID, &site.Host, &site.Name, &site.Title, &site.Description, &site.Theme, &site.Accent, &active, &site.CreatedAt, &site.PostCount); err != nil {
			return nil, err
		}
		site.Active = active == 1
		out = append(out, site)
	}
	return out, rows.Err()
}
func (s *Store) SaveSite(ctx context.Context, site Site) (int64, error) {
	active := 0
	if site.Active {
		active = 1
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO sites(host,name,title,description,theme,accent,active) VALUES(?,?,?,?,?,?,?)
		ON DUPLICATE KEY UPDATE name=VALUES(name),title=VALUES(title),description=VALUES(description),
		theme=VALUES(theme),accent=VALUES(accent),active=VALUES(active)`,
		NormalizeHost(site.Host), site.Name, site.Title, site.Description, NormalizeTheme(site.Theme), site.Accent, active)
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	if id == 0 {
		_ = s.DB.QueryRowContext(ctx, `SELECT id FROM sites WHERE host=?`, NormalizeHost(site.Host)).Scan(&id)
	}
	return id, nil
}
func (s *Store) AssignPostSite(ctx context.Context, postID, siteID int64, assign bool) error {
	if assign {
		_, err := s.DB.ExecContext(ctx, `INSERT IGNORE INTO post_sites(post_id,site_id) VALUES(?,?)`, postID, siteID)
		return err
	}
	_, err := s.DB.ExecContext(ctx, `DELETE FROM post_sites WHERE post_id=? AND site_id=?`, postID, siteID)
	return err
}

// PostIDsForSite: situs utama (id 1) melihat semua artikel; situs lain
// hanya artikel yang ditugaskan eksplisit (isolasi multi-site).
func (s *Store) PostIDsForSite(ctx context.Context, siteID int64) (map[int64]bool, bool) {
	if siteID <= 1 || s.DB == nil {
		return nil, false
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT post_id FROM post_sites WHERE site_id=?`, siteID)
	if err != nil {
		return map[int64]bool{}, true
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			out[id] = true
		}
	}
	return out, true
}
