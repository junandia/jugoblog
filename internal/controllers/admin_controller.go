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
)

type loginData struct{ Page }

func (a *App) LoginForm(w http.ResponseWriter, r *http.Request) {
	if _, ok := a.currentUser(r); ok {
		http.Redirect(w, r, "/admin/", http.StatusSeeOther)
		return
	}
	a.render(w, "login", loginData{Page: a.page(w, r, "Login Admin — JuGoBlog")}, http.StatusOK)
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
		p := a.page(w, r, "Login Admin — JuGoBlog")
		p.Error = "Username atau password salah."
		a.render(w, "login", loginData{Page: p}, http.StatusUnauthorized)
		return
	}
	a.limiter.reset(r, username)
	sessionID := randomHex(32)
	expires := time.Now().Add(7 * 24 * time.Hour)
	if err := a.Store.CreateSession(r.Context(), sessionID, user.ID, expires); err != nil {
		a.serverError(w, "buat session", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: sessionID, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: isHTTPS(r),
		MaxAge: 7 * 24 * 3600,
	})
	http.Redirect(w, r, "/admin/", http.StatusSeeOther)
}

func (a *App) Logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_ = a.Store.DeleteSession(r.Context(), c.Value)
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
	CategoryCount, TagCount, UserCount                     int
	RecentPosts                                            []models.Post
}

func (a *App) Dashboard(w http.ResponseWriter, r *http.Request) {
	posts, err := a.Store.ListPostsAdmin(r.Context())
	if err != nil {
		a.serverError(w, "dashboard", err)
		return
	}
	cats, _ := a.Store.Categories(r.Context())
	tags, _ := a.Store.Tags(r.Context())
	users, _ := a.Store.Users(r.Context())
	published, draft, scheduled := 0, 0, 0
	now := time.Now().In(models.Jakarta)
	for _, p := range posts {
		if p.VisibleAt(now) {
			published++
		}
		switch p.Status {
		case "draft":
			draft++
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
		CategoryCount: len(cats), TagCount: len(tags), UserCount: len(users),
		RecentPosts: recent,
	}, http.StatusOK)
}

type adminPostsData struct {
	Page
	Posts []models.Post
}

func (a *App) AdminPosts(w http.ResponseWriter, r *http.Request) {
	posts, err := a.Store.ListPostsAdmin(r.Context())
	if err != nil {
		a.serverError(w, "daftar artikel", err)
		return
	}
	page := a.page(w, r, "Artikel — JuGoBlog")
	page.Active = "posts"
	a.render(w, "admin_posts", adminPostsData{
		Page: page, Posts: posts,
	}, http.StatusOK)
}

type postFormData struct {
	Page
	Post             models.Post
	Users            []models.User
	Categories       []models.Category
	Tags             []models.Tag
	SelectedTags     map[int64]bool
	PublishedAtInput string
	Media            []models.Media        // picker featured image
	Revisions        []models.PostRevision // daftar revisi (edit saja)
}

func (a *App) renderPostForm(w http.ResponseWriter, r *http.Request, post models.Post, errMsg string, status int) {
	users, _ := a.Store.Users(r.Context())
	cats, _ := a.Store.Categories(r.Context())
	tags, _ := a.Store.Tags(r.Context())
	media, _ := a.Store.ListMedia(r.Context(), 100)
	var revisions []models.PostRevision
	if post.ID > 0 {
		revisions, _ = a.Store.ListRevisions(r.Context(), post.ID)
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
	}, status)
}

func (a *App) NewPostForm(w http.ResponseWriter, r *http.Request) {
	user, _ := a.currentUser(r)
	a.renderPostForm(w, r, models.Post{
		Type: "post", Status: "draft", AuthorID: user.ID,
	}, "", http.StatusOK)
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
	post.Title = strings.TrimSpace(r.FormValue("title"))
	post.Slug = models.Slugify(r.FormValue("slug"))
	if post.Slug == "" {
		post.Slug = models.Slugify(post.Title)
	}
	post.Excerpt = strings.TrimSpace(r.FormValue("excerpt"))
	post.ContentHTML = r.FormValue("content")
	post.Type = r.FormValue("type")
	post.Status = r.FormValue("status")
	post.AuthorID, _ = strconv.ParseInt(r.FormValue("author_id"), 10, 64)
	post.CategoryID, _ = strconv.ParseInt(r.FormValue("category_id"), 10, 64)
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
	for _, name := range strings.Split(r.FormValue("new_tags"), ",") {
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
		} else if media, err := a.Store.GetMedia(r.Context(), pickerID); err == nil {
			post.FeaturedImageID = media.ID
			post.FeaturedImageURL = media.FilePath
			post.FeaturedImageWebPURL = media.WebPPath
			post.FeaturedImageThumbURL = media.ThumbPath
			if alt := strings.TrimSpace(r.FormValue("featured_alt")); alt != "" {
				post.FeaturedImageAlt = alt
				if alt != media.AltText {
					_ = a.Store.UpdateMediaAlt(r.Context(), media.ID, alt)
				}
			} else {
				post.FeaturedImageAlt = media.AltText
			}
		}
	} else if post.FeaturedImageID > 0 {
		alt := strings.TrimSpace(r.FormValue("featured_alt"))
		if alt != post.FeaturedImageAlt {
			_ = a.Store.UpdateMediaAlt(r.Context(), post.FeaturedImageID, alt)
			post.FeaturedImageAlt = alt
		}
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
	_ = savedID
	http.Redirect(w, r, "/admin/posts?flash=Artikel+tersimpan", http.StatusSeeOther)
}

var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg", "image/png": ".png",
	"image/webp": ".webp", "image/gif": ".gif",
}

// saveUpload memvalidasi dan menyimpan gambar ke UploadDir/yyyy/mm/.
func (a *App) saveUpload(r *http.Request, file io.Reader, name string, size int64, alt string) (int64, string, error) {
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
	// Turunan WebP (maks lebar 1600) + thumbnail (maks lebar 400).
	// Gagal turunan (mis. GIF animasi, WebP lossy tak terdecode)
	// bukan fatal: original tetap tersimpan, frontend fallback.
	hasil := imaging.Proses(data, mime)
	if hasil.Catatan != "" {
		log.Printf("upload %s: turunan webp/thumb dilewati: %s", fileName, hasil.Catatan)
	}
	base := strings.TrimSuffix(fileName, ext)
	webpURL, thumbURL := "", ""
	if mime == "image/webp" {
		webpURL = url // original sudah WebP
	} else if len(hasil.WebP) > 0 {
		webpName := base + ".webp"
		if err := os.WriteFile(filepath.Join(absDir, webpName), hasil.WebP, 0o644); err == nil {
			webpURL = "/uploads/" + filepath.ToSlash(filepath.Join(relDir, webpName))
		} else {
			log.Printf("upload %s: tulis webp gagal: %v", fileName, err)
		}
	}
	if len(hasil.Thumb) > 0 {
		thumbName := base + "-thumb.webp"
		if err := os.WriteFile(filepath.Join(absDir, thumbName), hasil.Thumb, 0o644); err == nil {
			thumbURL = "/uploads/" + filepath.ToSlash(filepath.Join(relDir, thumbName))
		} else {
			log.Printf("upload %s: tulis thumb gagal: %v", fileName, err)
		}
	}
	user, _ := a.currentUser(r)
	mediaID, err := a.Store.CreateMedia(r.Context(), models.Media{
		FileName: fileName, FilePath: url, WebPPath: webpURL, ThumbPath: thumbURL,
		MimeType: mime, FileSize: int64(len(data)),
		Width: hasil.Width, Height: hasil.Height, AltText: alt,
	}, user.ID)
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
	page := a.page(w, r, "Hapus Artikel — JuGoBlog")
	page.Active = "posts"
	a.render(w, "admin_post_delete", deleteData{
		Page: page, Post: post,
	}, http.StatusOK)
}

func (a *App) DeletePost(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := a.Store.DeletePost(r.Context(), id); err != nil {
		a.serverError(w, "hapus artikel", err)
		return
	}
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
	err := a.Store.SaveCategory(r.Context(), models.Category{
		Name:        strings.TrimSpace(r.FormValue("name")),
		Slug:        models.Slugify(r.FormValue("slug")),
		Description: strings.TrimSpace(r.FormValue("description")),
	})
	if err != nil {
		http.Error(w, "gagal tambah kategori: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	http.Redirect(w, r, "/admin/taxonomy?flash=Kategori+ditambah", http.StatusSeeOther)
}

func (a *App) DeleteCategory(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = a.Store.DeleteCategory(r.Context(), id)
	http.Redirect(w, r, "/admin/taxonomy?flash=Kategori+dihapus", http.StatusSeeOther)
}

func (a *App) CreateTag(w http.ResponseWriter, r *http.Request) {
	err := a.Store.SaveTag(r.Context(), models.Tag{
		Name: strings.TrimSpace(r.FormValue("name")),
		Slug: models.Slugify(r.FormValue("slug")),
	})
	if err != nil {
		http.Error(w, "gagal tambah tag: "+err.Error(), http.StatusUnprocessableEntity)
		return
	}
	http.Redirect(w, r, "/admin/taxonomy?flash=Tag+ditambah", http.StatusSeeOther)
}

func (a *App) DeleteTag(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = a.Store.DeleteTag(r.Context(), id)
	http.Redirect(w, r, "/admin/taxonomy?flash=Tag+dihapus", http.StatusSeeOther)
}
