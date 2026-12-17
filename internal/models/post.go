// Package models berisi struktur data dan akses data (Model pada MVC).
// Sprint 3 nanti DummyPosts diganti query ke database staging.
package models

import "time"

// Post adalah satu artikel blog. Field mengikuti tabel posts di skema awal.
type Post struct {
	ID          int64
	Title       string
	Slug        string
	Excerpt     string
	Content     string
	Status      string // draft, scheduled, published
	PublishedAt time.Time
}

// DummyPosts mengembalikan artikel contoh untuk halaman depan sementara.
// TODO (Sprint 3): ganti dengan repository yang query tabel posts.
func DummyPosts() []Post {
	return []Post{
		{
			ID:          1,
			Title:       "Halo dari JuGoBlog",
			Slug:        "halo-dari-jugoblog",
			Excerpt:     "Artikel dummy pertama dari struktur MVC JuGoBlog.",
			Status:      "published",
			PublishedAt: time.Now(),
		},
	}
}
