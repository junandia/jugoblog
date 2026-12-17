package models

import (
	"errors"
	"testing"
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
