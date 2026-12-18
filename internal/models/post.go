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

// User adalah author/admin blog.
type User struct {
	ID           int64
	Username     string
	Email        string
	PasswordHash string
	DisplayName  string
	Slug         string
	Bio          string
	Role         string // admin, author
	// TOTPEnabledAt terisi bila 2FA aktif (migration 0005).
	TOTPEnabledAt time.Time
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
	CategoryID            int64
	CategorySlug          string
	CategoryName          string
	Type                  string // post, page
	Title                 string
	Slug                  string
	Excerpt               string
	Content               []string // paragraf dummy (mode tanpa database)
	ContentHTML           string   // isi HTML bersih dari database/editor
	Status                string   // draft, scheduled, published
	PublishedAt           time.Time
	FeaturedImageID       int64
	FeaturedImageURL      string
	FeaturedImageWebPURL  string // turunan WebP featured image, kosong bila tidak ada
	FeaturedImageThumbURL string // thumbnail featured image, kosong bila tidak ada
	FeaturedImageAlt      string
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
		Status:       "published",
		PublishedAt:  time.Date(2026, 12, 17, 20, 0, 0, 0, time.Local),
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

// PublishedPosts mengembalikan artikel terbit, urut terbaru dulu.
// Draft dan terjadwal tidak ikut tampil.
func PublishedPosts() []Post {
	var published []Post
	for _, post := range dummyPosts {
		if post.Status == "published" {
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
	for _, post := range dummyPosts {
		if post.Slug == slug && post.Status == "published" {
			return post, nil
		}
	}
	return Post{}, ErrPostNotFound
}
