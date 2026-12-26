package models_test

import (
	"testing"

	"github.com/junandia/jugoblog/internal/models"
)

func TestSrcsetVarianPlusUtama(t *testing.T) {
	variants := []models.MediaVariant{
		{Width: 640, Height: 427, Path: "/uploads/a-640w.webp"},
		{Width: 320, Height: 213, Path: "/uploads/a-320w.webp"},
		{Width: 1280, Height: 853, Path: "/uploads/a-1280w.webp"},
		{Width: 960, Height: 640, Path: "/uploads/a-960w.webp"},
	}
	got := models.Srcset(variants, "/uploads/a.webp", models.MainWebPWidth(1920))
	want := "/uploads/a-320w.webp 320w, /uploads/a-640w.webp 640w, " +
		"/uploads/a-960w.webp 960w, /uploads/a-1280w.webp 1280w, /uploads/a.webp 1600w"
	if got != want {
		t.Errorf("srcset =\n%s\nmau\n%s", got, want)
	}
}

func TestSrcsetMediaLamaFallback(t *testing.T) {
	// Media lama tanpa varian & tanpa dimensi: srcset kosong,
	// template fallback ke picture/original lama.
	if got := models.Srcset(nil, "/uploads/lama.webp", models.MainWebPWidth(0)); got != "" {
		t.Errorf("srcset media lama = %q, mau kosong", got)
	}
	// Tanpa varian tapi dimensi diketahui: satu kandidat utama.
	if got := models.Srcset(nil, "/uploads/lama.webp", models.MainWebPWidth(800)); got != "/uploads/lama.webp 800w" {
		t.Errorf("srcset satu kandidat = %q", got)
	}
	// Lebar utama tidak menduplikasi varian selebar sama.
	v := []models.MediaVariant{{Width: 800, Path: "/uploads/a-800w.webp"}}
	if got := models.Srcset(v, "/uploads/a.webp", 800); got != "/uploads/a-800w.webp 800w" {
		t.Errorf("srcset duplikat lebar = %q", got)
	}
}

func TestFeaturedPreloadURL(t *testing.T) {
	p := models.Post{
		FeaturedImageURL:     "/uploads/a.jpg",
		FeaturedImageWebPURL: "/uploads/a.webp",
		FeaturedVariants: []models.MediaVariant{
			{Width: 320, Path: "/uploads/a-320w.webp"},
			{Width: 1280, Path: "/uploads/a-1280w.webp"},
			{Width: 640, Path: "/uploads/a-640w.webp"},
		},
	}
	if got := p.FeaturedPreloadURL(); got != "/uploads/a-1280w.webp" {
		t.Errorf("preload = %q, mau varian 1280", got)
	}
	p.FeaturedVariants = nil
	if got := p.FeaturedPreloadURL(); got != "/uploads/a.webp" {
		t.Errorf("preload tanpa varian = %q, mau webp utama", got)
	}
	p.FeaturedImageWebPURL = ""
	if got := p.FeaturedPreloadURL(); got != "/uploads/a.jpg" {
		t.Errorf("preload fallback original = %q", got)
	}
}
