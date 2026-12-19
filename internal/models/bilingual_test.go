package models_test

import (
	"testing"

	"github.com/junandia/jugoblog/internal/models"
)

func TestPostLanguageURLPath(t *testing.T) {
	id := models.Post{Slug: "halo"}
	if id.Lang() != "id" || id.URLPath() != "/halo/" {
		t.Errorf("default bahasa salah: %s %s", id.Lang(), id.URLPath())
	}
	en := models.Post{Slug: "halo", Language: "en", CategorySlug: "umum"}
	if en.URLPath() != "/en/halo/" || en.CategoryURLPath() != "/en/category/umum/" {
		t.Errorf("path en salah: %s %s", en.URLPath(), en.CategoryURLPath())
	}
	if models.NormalizeLanguage("fr") != "id" {
		t.Error("bahasa tak dikenal harus jatuh ke id")
	}
}

func TestDummyBilingualPair(t *testing.T) {
	idPosts := models.PublishedPostsLang("id")
	for _, p := range idPosts {
		if p.Lang() != "id" {
			t.Errorf("PublishedPostsLang(id) memuat %s (%s)", p.Slug, p.Lang())
		}
	}
	enPosts := models.PublishedPostsLang("en")
	if len(enPosts) != 1 || enPosts[0].Slug != "hello-from-jugoblog" {
		t.Fatalf("artikel en dummy salah: %+v", enPosts)
	}
	pair := models.DummyTranslations(enPosts[0])
	if len(pair) != 2 {
		t.Fatalf("pasangan dummy %d, mau 2", len(pair))
	}
}
