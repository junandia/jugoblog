// Package models berisi struktur data dan akses data (Model pada MVC).
// Sprint 3 nanti data dummy di file ini diganti query ke database staging.
package models

import (
	"errors"
	"sort"
	"time"
)

// ErrPostNotFound dikembalikan FindPostBySlug bila slug tidak dikenal.
// Controller mengeceknya dengan errors.Is untuk membalas halaman 404.
var ErrPostNotFound = errors.New("artikel tidak ditemukan")

// Category adalah satu kategori blog.
type Category struct {
	ID          int64
	Slug        string
	Name        string
	Description string
}

// Tag adalah satu tag artikel.
type Tag struct {
	ID   int64
	Slug string
	Name string
}

// Role pengguna JuGoBlog (migration 0010):
//   - admin: penuh, termasuk Sistem, Pengguna & Role, Audit, Monitoring.
//   - editor: artikel/media/kategori/tag semua user, tanpa Sistem/user.
//   - author: hanya artikel sendiri, status draft/menunggu review.
const (
	RoleAdmin  = "admin"
	RoleEditor = "editor"
	RoleAuthor = "author"
)

// ValidRole true bila role dikenal.
func ValidRole(role string) bool {
	switch role {
	case RoleAdmin, RoleEditor, RoleAuthor:
		return true
	}
	return false
}

// NormalizeRole mengembalikan role valid; nilai asing/kosong jadi author
// (paling rendah, aman sebagai default).
func NormalizeRole(role string) string {
	if ValidRole(role) {
		return role
	}
	return RoleAuthor
}

// User adalah pengguna panel admin blog.
type User struct {
	ID           int64
	Username     string
	Email        string
	PasswordHash string
	DisplayName  string
	Slug         string
	Bio          string
	// Profil author kaya / E-E-A-T (migration 0024, kartu #64):
	// semua opsional, kosong = tidak tampil publik. Email tidak
	// pernah bagian profil publik.
	BioEN         string // bio Inggris; kosong = pakai Bio
	AvatarMediaID int64  // media library; 0 = fallback inisial
	AvatarURL     string // URL turunan avatar (thumb/webp/original)
	AvatarAlt     string
	WebsiteURL    string
	LinkedInURL   string
	GitHubURL     string
	InstagramURL  string
	XURL          string
	YouTubeURL    string
	Expertise     string // keahlian/topik pisah koma (Indonesia)
	ExpertiseEN   string // keahlian/topik pisah koma (Inggris)
	Role          string // admin, editor, author
	// IsActive false = tidak bisa login, sesi lama tidak berlaku
	// (migration 0010). Default true untuk user lama.
	IsActive bool
	// LastLoginAt login berhasil terakhir; zero bila belum pernah
	// tercatat (user lama sebelum migration 0010).
	LastLoginAt time.Time
	// PostCount jumlah artikel milik user (daftar Pengguna & Role).
	PostCount int
	// TOTPEnabledAt terisi bila 2FA aktif (migration 0005).
	TOTPEnabledAt time.Time
}

// RoleLabel label role untuk UI admin.
func (u User) RoleLabel() string {
	switch NormalizeRole(u.Role) {
	case RoleAdmin:
		return "Admin"
	case RoleEditor:
		return "Editor"
	default:
		return "Author"
	}
}

// TOTPEnabled true bila user mengaktifkan 2FA.
func (u User) TOTPEnabled() bool { return !u.TOTPEnabledAt.IsZero() }

// Media adalah satu file gambar terupload/terimpor.
type Media struct {
	ID         int64
	FileName   string
	FilePath   string // URL publik (/uploads/... atau URL eksternal hasil impor)
	WebPPath   string // URL turunan WebP (maks lebar 1600), kosong bila tidak ada
	ThumbPath  string // URL thumbnail kecil (maks lebar 400), kosong bila tidak ada
	MimeType   string
	FileSize   int64
	Width      int
	Height     int
	AltText    string
	UploadedBy int64
	CreatedAt  time.Time
	// Variants turunan responsif 320/640/960/1280 (kartu #58);
	// kosong untuk media lama yang belum diregenerasi.
	Variants []MediaVariant
}

// ThumbURL URL gambar kecil untuk daftar/picker: thumb, lalu WebP,
// lalu original (media impor lama hanya punya original).
func (m Media) ThumbURL() string {
	if m.ThumbPath != "" {
		return m.ThumbPath
	}
	if m.WebPPath != "" {
		return m.WebPPath
	}
	return m.FilePath
}

// SizeKB ukuran file dalam KB (satu desimal lewat template printf).
func (m Media) SizeKB() float64 { return float64(m.FileSize) / 1024 }

// PostRevision adalah snapshot keadaan artikel SEBELUM satu update
// admin (atau sebelum restore). Restore menerapkan snapshot ini dan
// menyimpan keadaan saat restore sebagai revisi baru, jadi restore
// sendiri bisa dibatalkan. Maks 20 revisi terakhir per artikel.
type PostRevision struct {
	ID              int64
	PostID          int64
	AuthorID        int64
	AuthorName      string
	Title           string
	Excerpt         string
	ContentHTML     string
	Status          string
	MetaTitle       string
	MetaDescription string
	FocusKeyword    string
	CanonicalURL    string
	FeaturedImageID int64
	CategoryID      int64
	CreatedAt       time.Time
}

// Categories adalah map slug -> kategori bawaan generik (mode dummy).
// Kategori situs nyata selalu dari tabel categories (installer/impor/admin).
var Categories = map[string]Category{
	"umum": {Slug: "umum", Name: "Umum"},
}

// DummyCategories urutan menu kategori mode dummy (tanpa database).
// Di mode database menu selalu dari tabel categories.
var DummyCategories = []Category{Categories["umum"]}

// CategoryName mengembalikan nama kategori dari slug-nya.
// Slug tak dikenal mengembalikan slug itu sendiri.
func CategoryName(slug string) string {
	if cat, ok := Categories[slug]; ok {
		return cat.Name
	}
	return slug
}

// Post adalah satu artikel blog. Field mengikuti tabel posts di skema awal.
type Post struct {
	ID                    int64
	AuthorID              int64
	AuthorName            string
	AuthorSlug            string
	AuthorAvatarURL       string // avatar author (kartu #64), kosong = inisial
	AuthorAvatarAlt       string
	ReviewerID            int64  // editor/admin penugasan review (kartu #61); 0 = belum ditugaskan
	ReviewerName          string // nama tampil reviewer, kosong bila belum ditugaskan
	CategoryID            int64
	CategorySlug          string
	CategoryName          string
	Type                  string // post, page
	Language              string // id (utama) atau en (prefix /en/)
	TranslationGroupID    int64  // pasangan terjemahan berbagi group yang sama; 0 = tanpa pasangan
	TranslationOfID       int64  // transient input admin/API: >0 tautkan ke artikel itu, -1 lepas tautan, 0 tidak diubah
	Title                 string
	Slug                  string
	Excerpt               string
	Content               []string // paragraf dummy (mode tanpa database)
	ContentHTML           string   // isi HTML bersih dari database/editor
	Status                string   // draft, pending, approved, scheduled, published
	PublishedAt           time.Time
	FeaturedImageID       int64
	FeaturedImageURL      string
	FeaturedImageWebPURL  string // turunan WebP featured image, kosong bila tidak ada
	FeaturedImageThumbURL string // thumbnail featured image, kosong bila tidak ada
	FeaturedImageAlt      string
	FeaturedImageWidth    int // lebar asli featured image (anti-CLS), 0 bila tak diketahui
	FeaturedImageHeight   int
	FeaturedVariants      []MediaVariant // varian responsif featured (kartu #58)
	// RevisionAuthorID: bila >0 dan SavePost meng-update artikel yang
	// sudah ada, keadaan sebelum update disimpan sebagai revisi atas
	// nama user ini (diisi controller admin; API create tidak mengisi).
	RevisionAuthorID int64
	MetaTitle        string
	MetaDescription  string
	FocusKeyword     string
	CanonicalURL     string
	OGImageID        int64
	OGImageURL       string
	Tags             []Tag
	// Seri artikel (kartu #63): terisi dari post_series+series bila
	// artikel bagian dari seri; SeriesID 0 = tanpa seri.
	SeriesID    int64
	SeriesSlug  string
	SeriesTitle string
	SeriesOrder int // nomor bagian dalam seri
	// SeriesSet transient input: true = SavePost menerapkan
	// penetapan seri (SeriesID 0 berarti lepas dari seri). False
	// (default jalur workflow/translate/impor) = relasi seri lama
	// dipertahankan, tidak tertimpa.
	SeriesSet bool
	// Snippet potongan hasil pencarian: HTML aman (teks ter-escape +
	// <mark> kata cocok), hanya terisi pada hasil SearchPostsPage.
	Snippet   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// VisibleAt melaporkan apakah artikel tampil publik pada waktu now:
// published yang tanggalnya sudah lewat, atau scheduled yang jamnya
// sudah tiba (penjadwalan Asia/Jakarta; published_at disimpan sebagai
// wall-clock Jakarta). Draft tidak pernah tampil.
func (p Post) VisibleAt(now time.Time) bool {
	switch p.Status {
	case "published":
		return p.PublishedAt.IsZero() || !p.PublishedAt.After(now)
	case "scheduled":
		return !p.PublishedAt.IsZero() && !p.PublishedAt.After(now)
	default:
		return false
	}
}

// NormalizeLanguage hanya menerima id/en; selain itu id.
func NormalizeLanguage(lang string) string {
	if lang == "en" {
		return "en"
	}
	return "id"
}

// Lang bahasa artikel ternormalisasi (kosong = id, artikel lama).
func (p Post) Lang() string { return NormalizeLanguage(p.Language) }

// URLPath path publik artikel sesuai bahasanya.
func (p Post) URLPath() string {
	if p.Lang() == "en" {
		return "/en/" + p.Slug + "/"
	}
	return "/" + p.Slug + "/"
}

// CategoryURLPath path arsip kategori sesuai bahasa artikel.
func (p Post) CategoryURLPath() string {
	if p.Lang() == "en" {
		return "/en/category/" + p.CategorySlug + "/"
	}
	return "/kategori/" + p.CategorySlug + "/"
}

// dummyPosts adalah artikel contoh selama database belum tersambung.
// TODO (Sprint 3): ganti dengan repository yang query tabel posts.
var dummyPosts = []Post{
	{
		ID:      1,
		Title:   "Halo dari JuGoBlog",
		Slug:    "halo-dari-jugoblog",
		Excerpt: "Artikel dummy pertama dari struktur MVC JuGoBlog.",
		Content: []string{
			"Ini artikel dummy pertama JuGoBlog, CMS bikinan Junandia dari Golang.",
			"Strukturnya MVC: routes menerima URL, controller mengambil data dari models, lalu views me-render template HTML.",
		},
		CategorySlug: "umum",
		Language:     "id", TranslationGroupID: 1,
		Status:      "published",
		PublishedAt: time.Date(2026, 12, 17, 20, 0, 0, 0, time.Local),
	},
	{
		ID:      5,
		Title:   "Hello from JuGoBlog",
		Slug:    "hello-from-jugoblog",
		Excerpt: "The first post on this site, created automatically by the JuGoBlog installer.",
		Content: []string{
			"Welcome to JuGoBlog, a CMS built by Junandia in Go.",
			"Sign in to the admin panel to write your first real post, then edit or delete this sample.",
		},
		CategorySlug: "umum",
		Language:     "en", TranslationGroupID: 1,
		Status:      "published",
		PublishedAt: time.Date(2026, 12, 17, 20, 0, 0, 0, time.Local),
	},
	{
		ID:      2,
		Title:   "Routing Slug di Go Tanpa Framework",
		Slug:    "routing-slug-di-go-tanpa-framework",
		Excerpt: "Route /{slug}/ menangkap slug artikel, slug tak dikenal membalas 404.",
		Content: []string{
			"Sejak Go 1.22, net/http ServeMux bisa menangkap segmen URL dengan pola seperti GET /{slug}/{$}.",
			"Slug yang ditangkap dibaca controller lewat r.PathValue, lalu dicari ke models. Tidak ketemu berarti halaman 404.",
		},
		CategorySlug: "umum",
		Status:       "published",
		PublishedAt:  time.Date(2026, 12, 17, 20, 30, 0, 0, time.Local),
	},
	{
		ID:      3,
		Title:   "Template HTML dengan Layout Bersama",
		Slug:    "template-html-layout-bersama",
		Excerpt: "Satu layout header/footer dipakai semua halaman, isi halaman tinggal mengisi blok content.",
		Content: []string{
			"html/template mendukung define dan template, jadi layout bersama cukup ditulis sekali.",
			"Template di-embed ke binary dengan go:embed, sehingga deploy JuGoBlog cukup satu file executable.",
		},
		CategorySlug: "umum",
		Status:       "published",
		PublishedAt:  time.Date(2026, 12, 17, 21, 0, 0, 0, time.Local),
	},
	{
		ID:           4,
		Title:        "Draft yang Belum Terbit",
		Slug:         "draft-yang-belum-terbit",
		Excerpt:      "Artikel draft tidak boleh tampil di homepage maupun halaman artikel.",
		Content:      []string{"Draft ini hanya untuk membuktikan filter status published bekerja."},
		CategorySlug: "umum",
		Status:       "draft",
		PublishedAt:  time.Date(2026, 12, 17, 21, 30, 0, 0, time.Local),
	},
}

// PublishedPosts artikel dummy terbit bahasa utama (id).
func PublishedPosts() []Post { return PublishedPostsLang("id") }

// PublishedPostsLang mengembalikan artikel dummy terbit satu bahasa,
// urut terbaru dulu. Draft dan terjadwal tidak ikut tampil.
func PublishedPostsLang(lang string) []Post {
	lang = NormalizeLanguage(lang)
	var published []Post
	for _, post := range dummyPosts {
		if post.Status == "published" && post.Lang() == lang {
			post.CategoryName = CategoryName(post.CategorySlug)
			post.AuthorName = "Admin"
			post.AuthorSlug = "admin"
			if post.Type == "" {
				post.Type = "post"
			}
			published = append(published, post)
		}
	}
	sort.Slice(published, func(i, j int) bool {
		return published[i].PublishedAt.After(published[j].PublishedAt)
	})
	return published
}

// FindPostBySlug mencari artikel terbit berdasarkan slug-nya.
// Pola (hasil, error) ini idiom Go untuk operasi yang bisa gagal;
// pemanggil wajib mengecek error-nya, beda dengan PHP yang sering
// mengembalikan null/false diam-diam.
func FindPostBySlug(slug string) (Post, error) {
	return FindPostBySlugLang(slug, "id")
}

// FindPostBySlugLang mencari artikel dummy terbit by slug + bahasa.
func FindPostBySlugLang(slug, lang string) (Post, error) {
	lang = NormalizeLanguage(lang)
	for _, post := range dummyPosts {
		if post.Slug == slug && post.Status == "published" && post.Lang() == lang {
			return post, nil
		}
	}
	return Post{}, ErrPostNotFound
}

// DummyTranslations pasangan dummy yang tampil publik (termasuk diri).
func DummyTranslations(post Post) []Post {
	if post.TranslationGroupID == 0 {
		return nil
	}
	var out []Post
	for _, p := range dummyPosts {
		if p.TranslationGroupID == post.TranslationGroupID && p.Status == "published" {
			p.CategoryName = CategoryName(p.CategorySlug)
			p.AuthorName = "Admin"
			p.AuthorSlug = "junandia"
			if p.Type == "" {
				p.Type = "post"
			}
			out = append(out, p)
		}
	}
	return out
}
