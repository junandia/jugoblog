package models

// Profil author kaya / E-E-A-T (kartu #64): bio dwibahasa, avatar
// dari media library, tautan website/sosial, dan keahlian/topik.
// Semua opsional dan hanya berasal dari isian admin/author sendiri —
// tidak ada URL yang dikarang. Tautan publik wajib https; nilai lain
// (http, javascript:, tanpa host, ber-userinfo) tidak pernah tampil
// dan tidak masuk schema Person sameAs.

import (
	"context"
	"net/url"
	"strings"
	"unicode/utf8"
)

// SocialLink satu tautan profil publik author (label + URL https).
type SocialLink struct {
	Label string
	URL   string
}

// ValidProfileURL true bila raw adalah URL https publik yang layak
// ditampilkan/dijadikan sameAs: skema https persis, host berdomain
// (mengandung titik), tanpa userinfo, maks 500 karakter.
func ValidProfileURL(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" || utf8.RuneCountInString(raw) > 500 || strings.ContainsAny(raw, " \t\r\n") {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return false
	}
	host := u.Hostname()
	return host != "" && strings.Contains(host, ".") &&
		!strings.HasPrefix(host, ".") && !strings.HasSuffix(host, ".")
}

// BioFor bio sesuai bahasa halaman; versi Inggris kosong memakai
// bio utama (dan sebaliknya), jadi profil satu bahasa tetap tampil
// rapi di kedua versi situs.
func (u User) BioFor(lang string) string {
	if NormalizeLanguage(lang) == "en" && strings.TrimSpace(u.BioEN) != "" {
		return strings.TrimSpace(u.BioEN)
	}
	if strings.TrimSpace(u.Bio) != "" {
		return strings.TrimSpace(u.Bio)
	}
	return strings.TrimSpace(u.BioEN)
}

// ParseExpertise memecah isian keahlian (pisah koma/titik koma/baris
// baru) menjadi daftar bersih: trim, buang kosong + duplikat
// (case-insensitive), maks 12 topik @60 karakter.
func ParseExpertise(raw string) []string {
	var out []string
	seen := map[string]bool{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ';' || r == '\n' || r == '\r'
	}) {
		topic := strings.TrimSpace(part)
		if topic == "" || utf8.RuneCountInString(topic) > 60 {
			continue
		}
		key := strings.ToLower(topic)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, topic)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

// ExpertiseFor daftar keahlian sesuai bahasa; versi Inggris kosong
// memakai daftar utama (dan sebaliknya).
func (u User) ExpertiseFor(lang string) []string {
	if NormalizeLanguage(lang) == "en" {
		if list := ParseExpertise(u.ExpertiseEN); len(list) > 0 {
			return list
		}
	}
	if list := ParseExpertise(u.Expertise); len(list) > 0 {
		return list
	}
	return ParseExpertise(u.ExpertiseEN)
}

// SocialLinks tautan profil yang benar-benar diisi dan valid https,
// urut tetap website -> LinkedIn -> GitHub -> Instagram -> X ->
// YouTube. Nilai tidak valid dibuang diam-diam (pertahanan lapis
// kedua setelah validasi form).
func (u User) SocialLinks() []SocialLink {
	candidates := []SocialLink{
		{Label: "Website", URL: u.WebsiteURL},
		{Label: "LinkedIn", URL: u.LinkedInURL},
		{Label: "GitHub", URL: u.GitHubURL},
		{Label: "Instagram", URL: u.InstagramURL},
		{Label: "X", URL: u.XURL},
		{Label: "YouTube", URL: u.YouTubeURL},
	}
	var out []SocialLink
	seen := map[string]bool{}
	for _, link := range candidates {
		link.URL = strings.TrimSpace(link.URL)
		if !ValidProfileURL(link.URL) || seen[link.URL] {
			continue
		}
		seen[link.URL] = true
		out = append(out, link)
	}
	return out
}

// SameAsURLs URL sameAs schema Person: persis tautan profil valid
// yang diisi admin/author, tanpa tambahan karangan.
func (u User) SameAsURLs() []string {
	links := u.SocialLinks()
	if len(links) == 0 {
		return nil
	}
	out := make([]string, 0, len(links))
	for _, link := range links {
		out = append(out, link.URL)
	}
	return out
}

// authorProfileColumns kolom profil author (migration 0024) dengan
// alias user u + media avatar am. Pemanggil wajib LEFT JOIN media am
// ON am.id = u.avatar_media_id. Urutan scan: profileScanDests.
const authorProfileColumns = `COALESCE(u.bio_en,''), COALESCE(u.avatar_media_id,0),
	COALESCE(am.thumb_path, am.webp_path, am.file_path,''), COALESCE(am.alt_text,''),
	COALESCE(u.website_url,''), COALESCE(u.linkedin_url,''),
	COALESCE(u.github_url,''), COALESCE(u.instagram_url,''),
	COALESCE(u.x_url,''), COALESCE(u.youtube_url,''),
	COALESCE(u.expertise,''), COALESCE(u.expertise_en,'')`

func profileScanDests(u *User) []any {
	return []any{&u.BioEN, &u.AvatarMediaID, &u.AvatarURL, &u.AvatarAlt,
		&u.WebsiteURL, &u.LinkedInURL, &u.GitHubURL, &u.InstagramURL,
		&u.XURL, &u.YouTubeURL, &u.Expertise, &u.ExpertiseEN}
}

// avatarArg nilai kolom avatar_media_id: NULL bila 0 (tanpa avatar).
func avatarArg(id int64) any {
	if id > 0 {
		return id
	}
	return nil
}

// UpdateOwnProfile menyimpan profil publik milik user sendiri (nama
// tampil, bio dwibahasa, avatar, tautan, keahlian). Role, status
// aktif, email, username, dan slug TIDAK disentuh query ini, jadi
// author tidak bisa menaikkan role/mengaktifkan diri lewat form
// profil sendiri (kartu #64).
func (s *Store) UpdateOwnProfile(ctx context.Context, u User) error {
	if err := s.requireDB(); err != nil {
		return err
	}
	_, err := s.DB.ExecContext(ctx,
		`UPDATE users SET display_name=?, bio=?, bio_en=?, avatar_media_id=?,
		        website_url=?, linkedin_url=?, github_url=?, instagram_url=?,
		        x_url=?, youtube_url=?, expertise=?, expertise_en=?
		 WHERE id=?`,
		u.DisplayName, u.Bio, u.BioEN, avatarArg(u.AvatarMediaID),
		u.WebsiteURL, u.LinkedInURL, u.GitHubURL, u.InstagramURL,
		u.XURL, u.YouTubeURL, u.Expertise, u.ExpertiseEN, u.ID)
	return err
}

// PublicAuthorSlugs slug author yang punya artikel tampil publik
// pada satu bahasa (untuk sitemap halaman author, kartu #64).
// Author tanpa artikel terbit bahasa itu tidak dimasukkan agar
// sitemap tidak memuat halaman profil tipis.
func (s *Store) PublicAuthorSlugs(ctx context.Context, lang string) ([]string, error) {
	if s.DB == nil {
		return nil, nil
	}
	now := s.now()
	rows, err := s.DB.QueryContext(ctx,
		`SELECT DISTINCT u.slug FROM users u
		 JOIN posts p ON p.author_id = u.id
		 WHERE p.type='post' AND p.language=? AND `+visibleWhere+`
		 ORDER BY u.slug`, NormalizeLanguage(lang), now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var slug string
		if err := rows.Scan(&slug); err != nil {
			return nil, err
		}
		out = append(out, slug)
	}
	return out, rows.Err()
}
