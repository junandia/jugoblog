package controllers

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/junandia/jugoblog/internal/imaging"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/seocheck"
)

type loginData struct{ Page }

func (a *App) LoginForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.currentUser(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	p := a.page(w, r, "Login Admin — JuGoBlog")
	p.Error = r.URL.Query().Get("error")
	a.render(w, "login", loginData{Page: p}, http.StatusOK)
}

func (a *App) Login(w http.ResponseWriter, r *http.Request) {
	username := strings.TrimSpace(r.FormValue("username"))
	password := r.FormValue("password")
	if a.limiter.blocked(r, username) {
		p := a.page(w, r, "Login Admin — JuGoBlog")
		p.Error = "Terlalu banyak percobaan login gagal. Coba lagi 15 menit lagi."
		a.render(w, "login", loginData{Page: p}, http.StatusTooManyRequests)
		return
	}
	user, err := a.Store.UserByUsername(r.Context(), username)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		a.limiter.recordFail(r, username)
		a.audit(r, models.User{}, username, "login.failed", "user", 0, username, "username/password salah")
		p := a.page(w, r, "Login Admin — JuGoBlog")
		p.Error = "Username atau password salah."
		a.render(w, "login", loginData{Page: p}, http.StatusUnauthorized)
		return
	}
	if !user.IsActive {
		// Pesan sama seperti password salah: status nonaktif tidak
		// dibocorkan ke penyerang yang menebak username.
		a.limiter.recordFail(r, username)
		a.audit(r, user, "", "login.failed", "user", user.ID, username, "akun nonaktif")
		p := a.page(w, r, "Login Admin — JuGoBlog")
		p.Error = "Username atau password salah."
		a.render(w, "login", loginData{Page: p}, http.StatusUnauthorized)
		return
	}
	if user.TOTPEnabled() {
		// Sesi penuh belum dibuat: lanjut verifikasi kode 2FA.
		// Limiter tidak di-reset supaya kegagalan kode tetap terhitung.
		a.startLoginChallenge(w, r, user)
		return
	}
	a.limiter.reset(r, username)
	if err := a.createSession(w, r, user); err != nil {
		a.serverError(w, "buat session", err)
		return
	}
	a.audit(r, user, "", "login.success", "user", user.ID, user.Username, "login password (tanpa 2FA)")
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (a *App) Logout(w http.ResponseWriter, r *http.Request) {
	a.auditCurrent(r, "logout", "user", 0, "", "")
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = a.Store.DeleteSession(r.Context(), TokenHash(c.Value))
		_ = a.Store.DeleteSession(r.Context(), c.Value) // sesi lama plaintext
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
	})
	http.Redirect(w, r, "/admin/login", http.StatusSeeOther)
}

type dashboardData struct {
	Page
	TotalPosts, PublishedCount, DraftCount, ScheduledCount int
	PendingCount, ApprovedCount                            int
	CategoryCount, TagCount, UserCount                     int
	RecentPosts                                            []models.Post
}

func (a *App) Dashboard(w http.ResponseWriter, r *http.Request) {
	user, _ := a.currentUser(r)
	posts, err := a.Store.ListPostsAdmin(r.Context())
	if err == nil && !canManageContent(user) {
		own := posts[:0]
		for _, p := range posts {
			if p.AuthorID == user.ID {
				own = append(own, p)
			}
		}
		posts = own
	}
	if err != nil {
		a.serverError(w, "dashboard", err)
		return
	}
	cats, _ := a.Store.Categories(r.Context())
	tags, _ := a.Store.Tags(r.Context())
	users, _ := a.Store.Users(r.Context())
	if !canManageContent(user) {
		users = []models.User{user}
	}
	published, draft, scheduled, pending, approved := 0, 0, 0, 0, 0
	now := time.Now().In(models.Jakarta)
	for _, p := range posts {
		if p.VisibleAt(now) {
			published++
		}
		switch p.Status {
		case "draft":
			draft++
		case "pending":
			pending++
		case "approved":
			approved++
		case "scheduled":
			if !p.VisibleAt(now) {
				scheduled++
			}
		}
	}
	recent := posts
	if len(recent) > 8 {
		recent = recent[:8]
	}
	page := a.page(w, r, "Dashboard — JuGoBlog")
	page.Active = "dashboard"
	a.render(w, "admin_dashboard", dashboardData{
		Page:       page,
		TotalPosts: len(posts), PublishedCount: published,
		DraftCount: draft, ScheduledCount: scheduled,
		PendingCount: pending, ApprovedCount: approved,
		CategoryCount: len(cats), TagCount: len(tags), UserCount: len(users),
		RecentPosts: recent,
	}, http.StatusOK)
}

type adminPostsData struct {
	Page
	Posts []models.Post
	Lang  string // filter bahasa aktif: "", id, en
}

func (a *App) AdminPosts(w http.ResponseWriter, r *http.Request) {
	lang := r.URL.Query().Get("lang")
	if lang != "id" && lang != "en" {
		lang = ""
	}
	posts, err := a.Store.ListPostsAdminLang(r.Context(), lang)
	if err == nil {
		if user, ok := a.currentUser(r); ok && !canManageContent(user) {
			own := posts[:0]
			for _, p := range posts {
				if p.AuthorID == user.ID {
					own = append(own, p)
				}
			}
			posts = own
		}
	}
	if err != nil {
		a.serverError(w, "daftar artikel", err)
		return
	}
	page := a.page(w, r, "Artikel — JuGoBlog")
	page.Active = "posts"
	a.render(w, "admin_posts", adminPostsData{
		Page: page, Posts: posts, Lang: lang,
	}, http.StatusOK)
}

type postFormData struct {
	Page
	Post               models.Post
	Users              []models.User
	Categories         []models.Category
	Tags               []models.Tag
	SelectedTags       map[int64]bool
	PublishedAtInput   string
	Media              []models.Media        // picker featured image
	Revisions          []models.PostRevision // daftar revisi (edit saja)
	SEO                seocheck.Result       // skor awal panel SEO checker
	SiteHost           string                // host situs sendiri untuk checker JS
	TranslationOptions []models.Post         // kandidat pasangan terjemahan
	TranslationOfID    int64                 // pasangan saat ini, -1 = belum ada
	// Workflow editorial (kartu #61): komentar internal + pilihan
	// reviewer hanya untuk artikel tersimpan.
	EditorialComments []models.EditorialComment
	Reviewers         []models.User
	CanManage         bool
	SeriesOptions     []models.Series // pilihan seri artikel (kartu #63)
	// Tautan afiliasi (kartu #68): picker sisip hanya untuk
	// admin/editor (author tidak mengelola afiliasi); kosong
	// untuk author. AffiliateEnabled untuk peringatan panel:
	// selama fitur mati tautan tersisip tidak tampil publik.
	AffiliateLinks   []models.AffiliateLink
	AffiliateEnabled bool
}

func (a *App) renderPostForm(w http.ResponseWriter, r *http.Request, post models.Post, errMsg string, status int) {
	current, _ := a.currentUser(r)
	users, _ := a.Store.Users(r.Context())
	reviewerOptions := reviewers(users)
	if !canManageContent(current) {
		users = []models.User{current}
	}
	cats, _ := a.Store.Categories(r.Context())
	tags, _ := a.Store.Tags(r.Context())
	seriesOptions, _ := a.Store.ListSeries(r.Context(), "")
	var affiliateLinks []models.AffiliateLink
	if canManageContent(current) {
		affiliateLinks, _ = a.Store.ListAffiliateLinks(r.Context())
	}
	media, _ := a.Store.ListMedia(r.Context(), 100)
	if !canManageContent(current) {
		own := media[:0]
		for _, m := range media {
			if m.UploadedBy == current.ID {
				own = append(own, m)
			}
		}
		media = own
	}
	var revisions []models.PostRevision
	var editorialComments []models.EditorialComment
	if post.ID > 0 {
		revisions, _ = a.Store.ListRevisions(r.Context(), post.ID)
		editorialComments, _ = a.Store.ListEditorialComments(r.Context(), post.ID)
	}
	// Kandidat pasangan: semua artikel lain; server memvalidasi
	// bahasa harus berbeda saat simpan.
	allPosts, _ := a.Store.ListPostsAdmin(r.Context())
	var translationOptions []models.Post
	for _, op := range allPosts {
		if op.ID != post.ID && canAccessPost(current, op) {
			translationOptions = append(translationOptions, op)
		}
	}
	translationOfID := int64(-1)
	if post.TranslationOfID > 0 {
		translationOfID = post.TranslationOfID
	} else if counterpart, ok := a.Store.TranslationCounterpartAdmin(r.Context(), post); ok {
		translationOfID = counterpart.ID
	}
	if post.Language == "" {
		post.Language = "id"
	}
	selected := map[int64]bool{}
	for _, t := range post.Tags {
		selected[t.ID] = true
	}
	p := a.page(w, r, "Artikel — JuGoBlog")
	p.Active = "posts"
	p.Error = errMsg
	input := ""
	if !post.PublishedAt.IsZero() {
		input = post.PublishedAt.In(models.Jakarta).Format("2006-01-02T15:04")
	}
	a.render(w, "admin_post_form", postFormData{
		Page: p, Post: post, Users: users, Categories: cats, Tags: tags,
		SelectedTags: selected, PublishedAtInput: input,
		Media: media, Revisions: revisions,
		SEO: seocheck.Analyze(a.seoInputFromPost(post)), SiteHost: a.siteHost(),
		TranslationOptions: translationOptions, TranslationOfID: translationOfID,
		EditorialComments: editorialComments, Reviewers: reviewerOptions,
		CanManage: canManageContent(current), SeriesOptions: seriesOptions,
		AffiliateLinks: affiliateLinks, AffiliateEnabled: a.affiliateEnabled(r.Context()),
	}, status)
}

func (a *App) NewPostForm(w http.ResponseWriter, r *http.Request) {
	user, _ := a.currentUser(r)
	post := models.Post{
		Type: "post", Status: "draft", AuthorID: user.ID,
		Language: models.NormalizeLanguage(r.URL.Query().Get("lang")),
	}
	// Prefill terjemahan: ?lang=en&translation_of=<id artikel id>
	if tid, err := strconv.ParseInt(r.URL.Query().Get("translation_of"), 10, 64); err == nil && tid > 0 {
		if src, err := a.Store.GetPostAdmin(r.Context(), tid); err == nil && canAccessPost(user, src) {
			post.TranslationOfID = tid
			post.CategoryID = src.CategoryID
			post.FeaturedImageID = src.FeaturedImageID
			post.FeaturedImageURL = src.FeaturedImageURL
			post.FeaturedImageAlt = src.FeaturedImageAlt
			if r.URL.Query().Get("lang") == "" {
				if src.Lang() == "id" {
					post.Language = "en"
				} else {
					post.Language = "id"
				}
			}
		}
	}
	a.renderPostForm(w, r, post, "", http.StatusOK)
}

func (a *App) EditPostForm(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	post, err := a.Store.GetPostAdmin(r.Context(), id)
	if errors.Is(err, models.ErrPostNotFound) {
		a.NotFound(w, r)
		return
	}
	if err != nil {
		a.serverError(w, "edit artikel", err)
		return
	}
	if user, ok := a.currentUser(r); !ok || !canAccessPost(user, post) {
		forbid(w)
		return
	}
	a.renderPostForm(w, r, post, "", http.StatusOK)
}

// SavePost menangani buat/edit artikel termasuk upload featured image.
func (a *App) SavePost(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(6 << 20); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		http.Error(w, "form tidak valid", http.StatusBadRequest)
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	post := models.Post{ID: id}
	if id > 0 {
		existing, err := a.Store.GetPostAdmin(r.Context(), id)
		if err != nil {
			a.NotFound(w, r)
			return
		}
		post = existing
	}
	current, _ := a.currentUser(r)
	if id > 0 && !canAccessPost(current, post) {
		forbid(w)
		return
	}
	prevStatus := post.Status
	post.Title = strings.TrimSpace(r.FormValue("title"))
	post.Slug = models.Slugify(r.FormValue("slug"))
	if post.Slug == "" {
		post.Slug = models.Slugify(post.Title)
	}
	post.Excerpt = strings.TrimSpace(r.FormValue("excerpt"))
	post.ContentHTML = r.FormValue("content")
	post.Type = r.FormValue("type")
	post.Language = models.NormalizeLanguage(r.FormValue("language"))
	post.TranslationOfID, _ = strconv.ParseInt(r.FormValue("translation_of"), 10, 64)
	post.AuthorID, _ = strconv.ParseInt(r.FormValue("author_id"), 10, 64)
	// Workflow editorial: author hanya draft/pending (permintaan
	// approved/scheduled/published dipaksa draft, tidak bisa
	// melewati review); editor/admin semua status valid.
	status, statusOK := normalizeStatusForRole(current, r.FormValue("status"), prevStatus)
	if !statusOK {
		post.Status = statusDraft
		a.renderPostForm(w, r, post, "Status tidak dikenal; pilih Draft, Menunggu Review, Disetujui, Terjadwal, atau Terbit.", http.StatusUnprocessableEntity)
		return
	}
	post.Status = status
	if !canManageContent(current) {
		// Author: artikel selalu milik sendiri, tipe post, pasangan
		// terjemahan hanya artikel sendiri. Tanggal terbit yang diisi
		// author adalah tanggal rencana untuk kalender editorial;
		// status draft/pending tidak pernah tampil publik.
		post.AuthorID = current.ID
		post.Type = "post"
		post.PublishedAt = time.Time{}
		if post.TranslationOfID > 0 {
			if src, err := a.Store.GetPostAdmin(r.Context(), post.TranslationOfID); err != nil || !canAccessPost(current, src) {
				post.TranslationOfID = 0
			}
		}
	}
	post.CategoryID, _ = strconv.ParseInt(r.FormValue("category_id"), 10, 64)
	// Seri artikel (kartu #63): editor selalu menerapkan pilihan
	// form (0 = tanpa seri). Bahasa seri divalidasi SavePost sama
	// dengan bahasa artikel; author boleh menetapkan seri yang
	// sudah ada, membuat seri baru khusus admin/editor.
	post.SeriesSet = true
	post.SeriesID, _ = strconv.ParseInt(r.FormValue("series_id"), 10, 64)
	post.SeriesOrder, _ = strconv.Atoi(strings.TrimSpace(r.FormValue("series_order")))
	post.MetaTitle = strings.TrimSpace(r.FormValue("meta_title"))
	post.MetaDescription = strings.TrimSpace(r.FormValue("meta_description"))
	post.FocusKeyword = strings.TrimSpace(r.FormValue("focus_keyword"))
	post.CanonicalURL = strings.TrimSpace(r.FormValue("canonical_url"))
	if v := r.FormValue("published_at"); v != "" {
		if t, err := time.ParseInLocation("2006-01-02T15:04", v, models.Jakarta); err == nil {
			post.PublishedAt = t
		}
	} else if post.Status == "published" && post.PublishedAt.IsZero() {
		post.PublishedAt = time.Now().In(models.Jakarta)
	}
	if post.Status == "scheduled" && post.PublishedAt.IsZero() {
		a.renderPostForm(w, r, post, "Artikel terjadwal wajib isi tanggal/jam terbit.", http.StatusUnprocessableEntity)
		return
	}
	// Tag terpilih + tag baru.
	post.Tags = nil
	for _, v := range r.Form["tag_ids"] {
		if tid, err := strconv.ParseInt(v, 10, 64); err == nil {
			post.Tags = append(post.Tags, models.Tag{ID: tid})
		}
	}
	newTags := r.FormValue("new_tags")
	if !canManageContent(current) {
		newTags = ""
	}
	for _, name := range strings.Split(newTags, ",") {
		if name = strings.TrimSpace(name); name != "" {
			if t, err := a.Store.EnsureTag(r.Context(), name); err == nil {
				post.Tags = append(post.Tags, t)
			}
		}
	}
	// Featured image: upload baru menang atas picker media library.
	// Picker featured_media_id: "" = tidak diubah, "0" = hapus
	// featured, id lain = pakai media itu.
	if file, header, err := r.FormFile("featured_image"); err == nil && header.Size > 0 {
		defer file.Close()
		mediaID, url, err := a.saveUpload(r, file, header.Filename, header.Size,
			strings.TrimSpace(r.FormValue("featured_alt")))
		if err != nil {
			a.renderPostForm(w, r, post, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		post.FeaturedImageID = mediaID
		post.FeaturedImageURL = url
		post.FeaturedImageAlt = strings.TrimSpace(r.FormValue("featured_alt"))
	} else if picker := strings.TrimSpace(r.FormValue("featured_media_id")); picker != "" {
		pickerID, _ := strconv.ParseInt(picker, 10, 64)
		if pickerID == 0 {
			post.FeaturedImageID = 0
			post.FeaturedImageURL = ""
			post.FeaturedImageWebPURL = ""
			post.FeaturedImageThumbURL = ""
			post.FeaturedImageAlt = ""
		} else if media, err := a.Store.GetMedia(r.Context(), pickerID); err == nil && canAccessMedia(current, media) {
			post.FeaturedImageID = media.ID
			post.FeaturedImageURL = media.FilePath
			post.FeaturedImageWebPURL = media.WebPPath
			post.FeaturedImageThumbURL = media.ThumbPath
			if alt := strings.TrimSpace(r.FormValue("featured_alt")); alt != "" {
				post.FeaturedImageAlt = alt
				if alt != media.AltText {
					_ = a.Store.UpdateMediaAlt(r.Context(), media.ID, alt)
					a.auditCurrent(r, "media.alt_update", "media", media.ID, media.FileName, "alt: "+alt)
				}
			} else {
				post.FeaturedImageAlt = media.AltText
			}
		}
	} else if post.FeaturedImageID > 0 {
		alt := strings.TrimSpace(r.FormValue("featured_alt"))
		if media, err := a.Store.GetMedia(r.Context(), post.FeaturedImageID); err == nil && !canAccessMedia(current, media) {
			// Media orang lain yang sudah terpasang: author tidak
			// boleh mengubah alt-nya; pertahankan apa adanya.
			alt = post.FeaturedImageAlt
		}
		if alt != post.FeaturedImageAlt {
			_ = a.Store.UpdateMediaAlt(r.Context(), post.FeaturedImageID, alt)
			a.auditCurrent(r, "media.alt_update", "media", post.FeaturedImageID, post.Title, "alt: "+alt)
			post.FeaturedImageAlt = alt
		}
	}
	// OG image manual (kartu #66): picker og_media_id sama pola
	// featured — "" tidak diubah, "0" hapus OG manual (fallback
	// featured/gambar otomatis lagi), id lain pakai media itu.
	// OG manual menang atas featured + gambar OG otomatis.
	if picker := strings.TrimSpace(r.FormValue("og_media_id")); picker != "" {
		pickerID, _ := strconv.ParseInt(picker, 10, 64)
		if pickerID == 0 {
			post.OGImageID = 0
			post.OGImageURL = ""
		} else if media, err := a.Store.GetMedia(r.Context(), pickerID); err == nil && canAccessMedia(current, media) {
			post.OGImageID = media.ID
			post.OGImageURL = media.FilePath
		}
	}
	// Checklist pra-terbit wajib (kartu #61): approved/scheduled/
	// published dari status belum terbit harus lolos SEO checker
	// tanpa cek "fail". Ditolak = artikel tidak berubah di database
	// (upload featured/tag baru yang terlanjur dibuat tetap ada di
	// media library/daftar tag dan bisa dipakai ulang).
	if err := a.checkPrePublishSEO(prevStatus, post); err != nil {
		a.renderPostForm(w, r, post, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	// Revisi: update lewat admin menyimpan snapshot sebelum perubahan.
	if user, ok := a.currentUser(r); ok {
		post.RevisionAuthorID = user.ID
	}
	savedID, err := a.Store.SavePost(r.Context(), post)
	if err != nil {
		msg := "Gagal simpan: " + err.Error()
		if strings.Contains(err.Error(), "Duplicate") {
			msg = "Slug sudah dipakai artikel lain, ganti slug-nya."
		}
		a.renderPostForm(w, r, post, msg, http.StatusUnprocessableEntity)
		return
	}
	a.InvalidatePageCache()
	if id == 0 {
		a.auditCurrent(r, "post.create", "post", savedID, post.Title, "status: "+post.Status+", slug: "+post.Slug)
	} else {
		a.auditCurrent(r, "post.update", "post", savedID, post.Title,
			"status: "+prevStatus+" -> "+post.Status+", slug: "+post.Slug)
	}
	post.ID = savedID
	// Audit transisi workflow (submit review/approve/minta revisi/
	// jadwal/terbit) di samping post.create/post.update di atas.
	a.auditWorkflowRequest(r, current, post, prevStatus)
	a.EmitWebhook(r.Context(), "post.updated", post)
	if post.Status == "published" && prevStatus != "published" {
		a.EmitWebhook(r.Context(), "post.published", post)
	}
	http.Redirect(w, r, "/admin/posts?flash=Artikel+tersimpan", http.StatusSeeOther)
}

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png",
	"image/webp": ".webp", "image/gif": ".gif",
}

// saveUpload memvalidasi dan menyimpan gambar ke UploadDir/yyyy/mm/.
func (a *App) saveUpload(r *http.Request, file io.Reader, name string, size int64, alt string) (int64, string, error) {
	user, _ := a.currentUser(r)
	return a.saveUploadAs(r, user, file, name, size, alt)
}

// saveUploadAs sama dengan saveUpload tetapi pemilik upload eksplisit
// (dipakai MCP: user pemilik token, bukan sesi cookie).
func (a *App) saveUploadAs(r *http.Request, user models.User, file io.Reader, name string, size int64, alt string) (int64, string, error) {
	const maxSize = 5 << 20
	data, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return 0, "", err
	}
	if int64(len(data)) > maxSize {
		return 0, "", fmt.Errorf("gambar terlalu besar, maks 5 MB")
	}
	mime := http.DetectContentType(data)
	ext, ok := allowedImageTypes[mime]
	if !ok {
		// WebP kadang terdeteksi octet-stream; cek magic bytes RIFF/WEBP.
		if len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			mime, ext, ok = "image/webp", ".webp", true
		}
	}
	if !ok {
		return 0, "", fmt.Errorf("tipe file tidak didukung (%s), pakai jpg/png/webp/gif", mime)
	}
	now := time.Now().In(models.Jakarta)
	relDir := filepath.Join(now.Format("2006"), now.Format("01"))
	sum := sha256.Sum256(data)
	fileName := hex.EncodeToString(sum[:8]) + "-" + models.Slugify(strings.TrimSuffix(name, filepath.Ext(name))) + ext
	absDir := filepath.Join(a.Cfg.UploadDir, relDir)
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return 0, "", err
	}
	if err := os.WriteFile(filepath.Join(absDir, fileName), data, 0o644); err != nil {
		return 0, "", err
	}
	url := "/uploads/" + filepath.ToSlash(filepath.Join(relDir, fileName))
	// Turunan WebP utama (maks 1600) + varian responsif
	// 320/640/960/1280 + thumbnail (kartu #58). Gagal turunan
	// (mis. GIF animasi) bukan fatal: original tetap tersimpan,
	// frontend fallback ke original.
	hasil := imaging.Proses(data, mime)
	if hasil.Catatan != "" {
		log.Printf("upload %s: turunan webp/thumb dilewati: %s", fileName, hasil.Catatan)
	}
	base := strings.TrimSuffix(fileName, ext)
	deriv := a.writeDerivatives(absDir, relDir, base, mime, url, int64(len(data)), hasil)
	mediaID, err := a.Store.CreateMedia(r.Context(), models.Media{
		FileName: fileName, FilePath: url, WebPPath: deriv.WebPPath,
		ThumbPath: deriv.ThumbPath, Variants: deriv.Variants,
		MimeType: mime, FileSize: int64(len(data)),
		Width: hasil.Width, Height: hasil.Height, AltText: alt,
	}, user.ID)
	if err == nil {
		a.audit(r, user, "", "media.upload", "media", mediaID, fileName,
			mime+", "+strconv.FormatInt(int64(len(data)), 10)+" byte")
	}
	return mediaID, url, err
}

type deleteData struct {
	Page
	Post models.Post
}

func (a *App) DeletePostForm(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	post, err := a.Store.GetPostAdmin(r.Context(), id)
	if err != nil {
		a.NotFound(w, r)
		return
	}
	if user, ok := a.currentUser(r); !ok || !canAccessPost(user, post) {
		forbid(w)
		return
	}
	page := a.page(w, r, "Hapus Artikel — JuGoBlog")
	page.Active = "posts"
	a.render(w, "admin_post_delete", deleteData{
		Page: page, Post: post,
	}, http.StatusOK)
}

func (a *App) DeletePost(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	existing, err := a.Store.GetPostAdmin(r.Context(), id)
	if err != nil {
		a.NotFound(w, r)
		return
	}
	if user, ok := a.currentUser(r); !ok || !canAccessPost(user, existing) {
		forbid(w)
		return
	}
	if err := a.Store.DeletePost(r.Context(), id); err != nil {
		a.serverError(w, "hapus artikel", err)
		return
	}
	a.InvalidatePageCache()
	a.EmitWebhook(r.Context(), "post.deleted", existing)
	a.auditCurrent(r, "post.delete", "post", id, existing.Title, "slug: "+existing.Slug)
	http.Redirect(w, r, "/admin/posts?flash=Artikel+dihapus", http.StatusSeeOther)
}

type taxonomyData struct {
	Page
	Categories []models.Category
	Tags       []models.Tag
	Users      []models.User
}

func (a *App) Taxonomy(w http.ResponseWriter, r *http.Request) {
	cats, _ := a.Store.Categories(r.Context())
	tags, _ := a.Store.Tags(r.Context())
	users, _ := a.Store.Users(r.Context())
	page := a.page(w, r, "Kategori/Tag/Author — JuGoBlog")
	page.Active = "taxonomy"
	a.render(w, "admin_taxonomy", taxonomyData{
		Page:       page,
		Categories: cats, Tags: tags, Users: users,
	}, http.StatusOK)
}

func (a *App) CreateCategory(w http.ResponseWriter, r *http.Request) {
	cat := models.Category{
		Name:        strings.TrimSpace(r.FormValue("name")),
		Slug:        models.Slugify(r.FormValue("slug")),
		Description: strings.TrimSpace(r.FormValue("description")),
	}
	if cat.Slug == "" {
		cat.Slug = models.Slugify(cat.Name)
	}
	if err := a.Store.SaveCategory(r.Context(), cat); err != nil {
		http.Error(w, "gagal tambah kategori: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	var catID int64
	if cats, err := a.Store.Categories(r.Context()); err == nil {
		for _, c := range cats {
			if c.Slug == cat.Slug {
				catID = c.ID
			}
		}
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "category.create", "category", catID, cat.Name, "slug: "+cat.Slug)
	http.Redirect(w, r, "/admin/taxonomy?flash=Kategori+ditambah", http.StatusSeeOther)
}

func (a *App) DeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	label := ""
	if cats, err := a.Store.Categories(r.Context()); err == nil {
		for _, c := range cats {
			if c.ID == id {
				label = c.Name
			}
		}
	}
	if err := a.Store.DeleteCategory(r.Context(), id); err != nil {
		a.serverError(w, "hapus kategori", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "category.delete", "category", id, label, "")
	http.Redirect(w, r, "/admin/taxonomy?flash=Kategori+dihapus", http.StatusSeeOther)
}

func (a *App) CreateTag(w http.ResponseWriter, r *http.Request) {
	tag := models.Tag{
		Name: strings.TrimSpace(r.FormValue("name")),
		Slug: models.Slugify(r.FormValue("slug")),
	}
	if tag.Slug == "" {
		tag.Slug = models.Slugify(tag.Name)
	}
	if err := a.Store.SaveTag(r.Context(), tag); err != nil {
		http.Error(w, "gagal tambah tag: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	var tagID int64
	if tags, err := a.Store.Tags(r.Context()); err == nil {
		for _, t := range tags {
			if t.Slug == tag.Slug {
				tagID = t.ID
			}
		}
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "tag.create", "tag", tagID, tag.Name, "slug: "+tag.Slug)
	http.Redirect(w, r, "/admin/taxonomy?flash=Tag+ditambah", http.StatusSeeOther)
}

func (a *App) DeleteTag(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	label := ""
	if tags, err := a.Store.Tags(r.Context()); err == nil {
		for _, t := range tags {
			if t.ID == id {
				label = t.Name
			}
		}
	}
	if err := a.Store.DeleteTag(r.Context(), id); err != nil {
		a.serverError(w, "hapus tag", err)
		return
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "tag.delete", "tag", id, label, "")
	http.Redirect(w, r, "/admin/taxonomy?flash=Tag+dihapus", http.StatusSeeOther)
}
