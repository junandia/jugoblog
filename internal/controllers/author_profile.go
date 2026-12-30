package controllers

// Kotak author + profil author kaya / E-E-A-T (kartu #64):
//   - kotak author di bawah artikel (avatar/inisial, bio, keahlian,
//     tautan profil, artikel lain author yang sama),
//   - halaman /author/{slug}/ + /en/author/{slug}/ kaya (bio,
//     sosial, keahlian, daftar artikel),
//   - schema Person + sameAs hanya dari tautan https yang benar-
//     benar diisi admin/author (structured_data.go),
//   - edit profil di Pengguna & Role (admin) dan Profil Saya
//     (semua role, hanya profil sendiri; role/email/status tidak
//     bisa diubah dari form profil sendiri).
// Email author tidak pernah ditampilkan publik: salinan user untuk
// template publik dibersihkan dari email/username/hash.

import (
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/junandia/jugoblog/internal/models"
)

// authorProfileView data profil author siap template publik.
type authorProfileView struct {
	User      models.User // salinan bersih (tanpa email/username/hash)
	Bio       string
	Expertise []string
	Social    []models.SocialLink
	URL       string // path halaman author sesuai bahasa
}

// authorBox kotak author di bawah artikel + artikel lain author.
type authorBox struct {
	Profile authorProfileView
	Posts   []models.Post // artikel lain author, bahasa sama, maks 3
}

// buildAuthorProfile menyusun tampilan profil satu bahasa.
func buildAuthorProfile(u models.User, lang string) authorProfileView {
	lang = models.NormalizeLanguage(lang)
	clean := u
	clean.Email = ""
	clean.Username = ""
	clean.PasswordHash = ""
	return authorProfileView{
		User:      clean,
		Bio:       u.BioFor(lang),
		Expertise: u.ExpertiseFor(lang),
		Social:    u.SocialLinks(),
		URL:       langPrefix(lang) + "/author/" + u.Slug + "/",
	}
}

// loadAuthorProfile memuat profil author artikel dari database.
// Mode dummy / user tidak ditemukan: fallback nama+slug artikel
// (avatar inisial, tanpa bio) agar kotak tetap rapi.
func (a *App) loadAuthorProfile(r *http.Request, post models.Post) models.User {
	if post.AuthorSlug != "" {
		if u, err := a.Store.UserBySlug(r.Context(), post.AuthorSlug); err == nil {
			return u
		}
	}
	return models.User{ID: post.AuthorID, DisplayName: post.AuthorName,
		Slug: post.AuthorSlug, AvatarURL: post.AuthorAvatarURL,
		AvatarAlt: post.AuthorAvatarAlt}
}

// buildAuthorBox kotak author untuk halaman artikel (type post
// saja; halaman statis tidak memakai kotak author). Artikel lain:
// bahasa sama, tampil publik, lolos isolasi multi-site, tanpa
// artikel ini, maks 3 + tautan ke halaman author untuk semua.
func (a *App) buildAuthorBox(r *http.Request, post models.Post, author models.User) *authorBox {
	if post.Type != "post" || post.AuthorName == "" || post.AuthorSlug == "" {
		return nil
	}
	box := &authorBox{Profile: buildAuthorProfile(author, post.Lang())}
	if _, posts, err := a.Store.ArchiveLang(r.Context(), "author", post.AuthorSlug, post.Lang()); err == nil {
		for _, p := range a.filterPostsForSite(r, posts) {
			if p.ID == post.ID {
				continue
			}
			box.Posts = append(box.Posts, p)
			if len(box.Posts) >= 3 {
				break
			}
		}
	}
	return box
}

// authorProfileFormData isian partial form profil author admin
// (admin_layout "author_profile_fields"): user target + pilihan
// avatar dari media library.
type authorProfileFormData struct {
	User  models.User
	Media []models.Media
}

// avatarMediaOptions pilihan avatar untuk form: media library
// (admin/editor semua; author hanya miliknya) + avatar saat ini
// bila belum termasuk dan boleh dilihat actor.
func (a *App) avatarMediaOptions(r *http.Request, actor, target models.User) []models.Media {
	media, _ := a.Store.ListMedia(r.Context(), 100)
	var out []models.Media
	seen := map[int64]bool{}
	for _, m := range media {
		// Author hanya melihat media miliknya di picker (media user
		// lain tidak bocor nama/thumbnail-nya). Avatar terpasang dari
		// media admin tetap dipertahankan bila form tidak memilih
		// avatar baru (field absen = tidak diubah).
		if !canManageContent(actor) && m.UploadedBy != actor.ID {
			continue
		}
		out = append(out, m)
		seen[m.ID] = true
	}
	if target.AvatarMediaID > 0 && !seen[target.AvatarMediaID] {
		if m, err := a.Store.GetMedia(r.Context(), target.AvatarMediaID); err == nil &&
			(canManageContent(actor) || m.UploadedBy == actor.ID) {
			out = append([]models.Media{m}, out...)
		}
	}
	return out
}

// parseAuthorProfileForm membaca field profil author dari form ke
// salinan base. Mengembalikan pesan error validasi ("" = valid).
// Tautan wajib https bila diisi; bio maks 1000 karakter; keahlian
// maks 500 karakter mentah (daftar bersih maks 12 topik).
func parseAuthorProfileForm(r *http.Request, base models.User) (models.User, string) {
	u := base
	u.Bio = strings.TrimSpace(r.FormValue("bio"))
	u.BioEN = strings.TrimSpace(r.FormValue("bio_en"))
	u.Expertise = strings.TrimSpace(r.FormValue("expertise"))
	u.ExpertiseEN = strings.TrimSpace(r.FormValue("expertise_en"))
	u.WebsiteURL = strings.TrimSpace(r.FormValue("website_url"))
	u.LinkedInURL = strings.TrimSpace(r.FormValue("linkedin_url"))
	u.GitHubURL = strings.TrimSpace(r.FormValue("github_url"))
	u.InstagramURL = strings.TrimSpace(r.FormValue("instagram_url"))
	u.XURL = strings.TrimSpace(r.FormValue("x_url"))
	u.YouTubeURL = strings.TrimSpace(r.FormValue("youtube_url"))
	if raw := strings.TrimSpace(r.FormValue("avatar_media_id")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id < 0 {
			return u, "Pilihan avatar tidak valid."
		}
		u.AvatarMediaID = id
	}
	if utf8.RuneCountInString(u.Bio) > 1000 || utf8.RuneCountInString(u.BioEN) > 1000 {
		return u, "Bio maks 1000 karakter per bahasa."
	}
	if utf8.RuneCountInString(u.Expertise) > 500 || utf8.RuneCountInString(u.ExpertiseEN) > 500 {
		return u, "Keahlian maks 500 karakter per bahasa (pisah koma)."
	}
	for _, link := range []struct{ label, value string }{
		{"Website", u.WebsiteURL}, {"LinkedIn", u.LinkedInURL},
		{"GitHub", u.GitHubURL}, {"Instagram", u.InstagramURL},
		{"X", u.XURL}, {"YouTube", u.YouTubeURL},
	} {
		if link.value != "" && !models.ValidProfileURL(link.value) {
			return u, "Tautan " + link.label + " harus URL https yang valid (mis. https://contoh.com/nama), atau kosongkan."
		}
	}
	return u, ""
}

// validateAvatarChoice memastikan avatar pilihan ada dan boleh
// dipakai actor: admin/editor media apa pun; author hanya media
// miliknya sendiri atau avatar yang sudah terpasang padanya.
func (a *App) validateAvatarChoice(r *http.Request, actor, target models.User, avatarID int64) string {
	if avatarID <= 0 {
		return ""
	}
	media, err := a.Store.GetMedia(r.Context(), avatarID)
	if err != nil {
		return "Avatar pilihan tidak ditemukan di media library."
	}
	if canManageContent(actor) || media.UploadedBy == actor.ID || avatarID == target.AvatarMediaID {
		return ""
	}
	return "Author hanya bisa memakai avatar dari media miliknya sendiri. Upload dulu lewat Media Library."
}

// UpdateOwnProfile menyimpan profil publik user yang sedang login
// (POST /admin/profile). Hanya nama tampil + profil author; field
// role/email/is_active dari form diabaikan total dan query store
// tidak menyentuh kolom itu, jadi tidak ada jalur naik role.
func (a *App) UpdateOwnProfile(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.currentUser(r)
	if !ok {
		http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
		return
	}
	// Muat segar dari DB: profil saat ini + role/status asli.
	current, err := a.Store.UserByID(r.Context(), actor.ID)
	if err != nil {
		a.serverError(w, "muat profil sendiri", err)
		return
	}
	updated, msg := parseAuthorProfileForm(r, current)
	updated.DisplayName = strings.TrimSpace(r.FormValue("display_name"))
	if updated.DisplayName == "" || len(updated.DisplayName) > 100 {
		msg = "Nama tampil wajib diisi (maks 100 karakter)."
	}
	if msg == "" {
		msg = a.validateAvatarChoice(r, current, current, updated.AvatarMediaID)
	}
	if msg != "" {
		// Pertahankan isian form yang gagal agar tidak hilang.
		updated.Email, updated.Username, updated.Role = current.Email, current.Username, current.Role
		if updated.AvatarMediaID != current.AvatarMediaID {
			updated.AvatarURL, updated.AvatarAlt = "", ""
		}
		a.renderProfile(w, r, updated, "", msg, nil, http.StatusUnprocessableEntity)
		return
	}
	if err := a.Store.UpdateOwnProfile(r.Context(), updated); err != nil {
		a.serverError(w, "simpan profil sendiri", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "user.profile_update", "user", current.ID, current.Username,
		"profil author publik diperbarui sendiri")
	http.Redirect(w, r, "/admin/profile?flash=Profil+author+tersimpan", http.StatusSeeOther)
}
