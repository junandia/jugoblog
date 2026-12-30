package models

// Manajemen pengguna & role (menu admin Pengguna & Role).
// Password tidak pernah dibaca untuk ditampilkan: daftar user tidak
// memuat password_hash sama sekali.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// UsersAdmin daftar semua user untuk menu Pengguna & Role: role,
// status aktif, 2FA, login terakhir, dan jumlah artikel. Tanpa hash
// password.
func (s *Store) UsersAdmin(ctx context.Context) ([]User, error) {
	if err := s.requireDB(); err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx,
		`SELECT u.id, u.username, u.email, u.display_name, u.slug,
		        COALESCE(u.bio,''), u.role, u.is_active, u.last_login_at,
		        u.totp_enabled_at,
		        (SELECT COUNT(*) FROM posts p WHERE p.author_id = u.id), `+
			authorProfileColumns+`
		 FROM users u LEFT JOIN media am ON am.id = u.avatar_media_id
		 ORDER BY FIELD(u.role,'admin','editor','author'), u.display_name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		var u User
		var active int
		var lastLogin, enabledAt sql.NullTime
		dests := []any{&u.ID, &u.Username, &u.Email, &u.DisplayName,
			&u.Slug, &u.Bio, &u.Role, &active, &lastLogin, &enabledAt,
			&u.PostCount}
		if err := rows.Scan(append(dests, profileScanDests(&u)...)...); err != nil {
			return nil, err
		}
		u.IsActive = active != 0
		if lastLogin.Valid {
			u.LastLoginAt = lastLogin.Time
		}
		if enabledAt.Valid {
			u.TOTPEnabledAt = enabledAt.Time
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// CreateUser membuat user baru dari menu Pengguna & Role. Slug
// diturunkan dari username bila kosong. Username/email/slug unik
// ditegakkan database; error duplikat diteruskan apa adanya.
func (s *Store) CreateUser(ctx context.Context, u User) (int64, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	if u.Slug == "" {
		u.Slug = Slugify(u.Username)
	}
	u.Role = NormalizeRole(u.Role)
	active := 0
	if u.IsActive {
		active = 1
	}
	res, err := s.DB.ExecContext(ctx,
		`INSERT INTO users
		   (username, email, password_hash, display_name, slug, bio, bio_en,
		    avatar_media_id, website_url, linkedin_url, github_url,
		    instagram_url, x_url, youtube_url, expertise, expertise_en,
		    role, is_active)
		 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.Username, u.Email, u.PasswordHash, u.DisplayName, u.Slug, u.Bio,
		u.BioEN, avatarArg(u.AvatarMediaID), u.WebsiteURL, u.LinkedInURL,
		u.GitHubURL, u.InstagramURL, u.XURL, u.YouTubeURL, u.Expertise,
		u.ExpertiseEN, u.Role, active)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateUserAdmin mengubah nama tampil, email, bio + profil author
// kaya (kartu #64), role, dan status aktif. Username dan slug tidak
// diubah (URL author tetap stabil).
// Menonaktifkan user sekaligus menghapus semua sesinya.
func (s *Store) UpdateUserAdmin(ctx context.Context, u User) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	u.Role = NormalizeRole(u.Role)
	active := 0
	if u.IsActive {
		active = 1
	}
	res, err := s.DB.ExecContext(ctx,
		`UPDATE users SET display_name=?, email=?, bio=?, bio_en=?,
		        avatar_media_id=?, website_url=?, linkedin_url=?, github_url=?,
		        instagram_url=?, x_url=?, youtube_url=?, expertise=?,
		        expertise_en=?, role=?, is_active=?
		 WHERE id=?`,
		u.DisplayName, u.Email, u.Bio, u.BioEN, avatarArg(u.AvatarMediaID),
		u.WebsiteURL, u.LinkedInURL, u.GitHubURL, u.InstagramURL, u.XURL,
		u.YouTubeURL, u.Expertise, u.ExpertiseEN, u.Role, active, u.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Baris ada tapi nilai sama persis juga RowsAffected=0 di
		// MariaDB; cek keberadaan agar tidak salah lapor.
		var count int
		if err := s.DB.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM users WHERE id=?", u.ID).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return ErrPostNotFound
		}
	}
	if !u.IsActive {
		_, err = s.DB.ExecContext(ctx,
			"DELETE FROM sessions WHERE user_id=?", u.ID)
	}
	return err
}

// SetUserPassword mengganti hash password (reset oleh admin) dan
// menghapus semua sesi user itu, jadi password lama langsung mati.
func (s *Store) SetUserPassword(ctx context.Context, id int64, hash string) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	if _, err := s.DB.ExecContext(ctx,
		"UPDATE users SET password_hash=? WHERE id=?", hash, id); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"DELETE FROM sessions WHERE user_id=?", id)
	return err
}

// CountActiveAdmins jumlah admin aktif; pengaman admin terakhir.
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	var n int
	err := s.DB.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM users WHERE role='admin' AND is_active=1").Scan(&n)
	return n, err
}

// ErrUserHasPosts dikembalikan DeleteUser bila user masih punya
// artikel dan tidak ada tujuan pengalihan yang valid.
var ErrUserHasPosts = errors.New("user masih punya artikel")

// DeleteUser menghapus user. Artikelnya dialihkan ke reassignToID
// (wajib bila user punya artikel, tidak boleh dirinya sendiri);
// revisi/media/audit miliknya jadi anonim lewat FK SET NULL, sesi
// dan kode 2FA ikut terhapus lewat FK CASCADE. Transaksional.
func (s *Store) DeleteUser(ctx context.Context, id, reassignToID int64) (int, error) {
	if err := s.requireDB(); err != nil {
		return 0, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var posts int
	if err := tx.QueryRowContext(ctx,
		"SELECT COUNT(*) FROM posts WHERE author_id=?", id).Scan(&posts); err != nil {
		return 0, err
	}
	if posts > 0 {
		if reassignToID <= 0 || reassignToID == id {
			return posts, ErrUserHasPosts
		}
		var target int
		if err := tx.QueryRowContext(ctx,
			"SELECT COUNT(*) FROM users WHERE id=?", reassignToID).Scan(&target); err != nil {
			return 0, err
		}
		if target == 0 {
			return posts, fmt.Errorf("user tujuan pengalihan artikel tidak ditemukan")
		}
		if _, err := tx.ExecContext(ctx,
			"UPDATE posts SET author_id=? WHERE author_id=?",
			reassignToID, id); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, "DELETE FROM users WHERE id=?", id)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, ErrPostNotFound
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return posts, nil
}

// TouchLastLogin mencatat login berhasil. Kegagalan tidak boleh
// menggagalkan login; pemanggil menelan errornya.
func (s *Store) TouchLastLogin(ctx context.Context, id int64, at time.Time) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		"UPDATE users SET last_login_at=? WHERE id=?", at, id)
	return err
}
