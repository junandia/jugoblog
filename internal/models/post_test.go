package models

import (
	"errors"
	"testing"
	"time"
)

func TestPublishedPostsHanyaTerbit(t *testing.T) {
	posts := PublishedPosts()
	if len(posts) != 3 {
		t.Fatalf("PublishedPosts() = %d artikel, mau 3", len(posts))
	}
	for _, post := range posts {
		if post.Status != "published" {
			t.Errorf("artikel %q status %q ikut tampil", post.Slug, post.Status)
		}
	}
	if !posts[0].PublishedAt.After(posts[1].PublishedAt) {
		t.Error("PublishedPosts() tidak urut terbaru dulu")
	}
}

func TestFindPostBySlug(t *testing.T) {
	post, err := FindPostBySlug("halo-dari-jugoblog")
	if err != nil {
		t.Fatalf("FindPostBySlug(valid) error: %v", err)
	}
	if post.Title != "Halo dari JuGoBlog" {
		t.Errorf("judul = %q", post.Title)
	}

	for _, slug := range []string{"tidak-ada", "draft-yang-belum-terbit"} {
		if _, err := FindPostBySlug(slug); !errors.Is(err, ErrPostNotFound) {
			t.Errorf("FindPostBySlug(%q) error = %v, mau ErrPostNotFound", slug, err)
		}
	}
}

func TestCategoryNameDariMap(t *testing.T) {
	if got := CategoryName("pemrograman"); got != "Pemrograman" {
		t.Errorf("CategoryName(pemrograman) = %q", got)
	}
	if got := CategoryName("aneh"); got != "aneh" {
		t.Errorf("CategoryName(aneh) = %q, mau slug itu sendiri", got)
	}
}

func TestVisibleAtPenjadwalan(t *testing.T) {
	now := time.Date(2026, 12, 18, 8, 0, 0, 0, Jakarta)
	cases := []struct {
		status string
		at     time.Time
		want   bool
	}{
		{"published", now.Add(-time.Hour), true},
		{"published", now.Add(time.Hour), false},
		{"scheduled", now.Add(-time.Minute), true},
		{"scheduled", now.Add(time.Hour), false},
		{"scheduled", time.Time{}, false},
		{"draft", now.Add(-time.Hour), false},
	}
	for _, c := range cases {
		p := Post{Status: c.status, PublishedAt: c.at}
		if got := p.VisibleAt(now); got != c.want {
			t.Errorf("VisibleAt(%s, %v) = %v, mau %v", c.status, c.at, got, c.want)
		}
	}
}

func TestSlugify(t *testing.T) {
	if got := Slugify("Cara Reset HP Android! 2026"); got != "cara-reset-hp-android-2026" {
		t.Errorf("Slugify = %q", got)
	}
}
