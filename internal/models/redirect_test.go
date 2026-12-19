package models

import (
	"strings"
	"testing"
)

func TestNormalizeRedirectSource(t *testing.T) {
	for _, ok := range []string{"/artikel-lama/", "/lama", "/kategori/lama/", "/2020/01/post-lama/"} {
		if got, err := NormalizeRedirectSource(" " + ok + " "); err != nil || got != ok {
			t.Errorf("sumber %q = %q, %v; mau lolos", ok, got, err)
		}
	}
	for _, bad := range []string{
		"", "artikel-lama/", "//evil.example/x", "/", "/admin/", "/admin/posts",
		"/install/", "/api/posts", "/static/app.css", "/feed/", "/cari/",
		"/ada spasi/", "/lama/?q=1", "/lama/#frag", `\\evil`, "/sitemap.xml",
	} {
		if _, err := NormalizeRedirectSource(bad); err == nil {
			t.Errorf("sumber %q seharusnya ditolak", bad)
		}
	}
}

func TestNormalizeRedirectTarget(t *testing.T) {
	for _, ok := range []string{"/baru/", "/", "/cari/?q=go", "https://example.com/x", "http://example.com"} {
		if _, err := NormalizeRedirectTarget(ok); err != nil {
			t.Errorf("tujuan %q ditolak: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "baru/", "//evil.example/x", "javascript:alert(1)",
		"ftp://example.com", "https://", "/ada spasi/", `\\evil.example`,
	} {
		if _, err := NormalizeRedirectTarget(bad); err == nil {
			t.Errorf("tujuan %q seharusnya ditolak", bad)
		}
	}
}

func TestDetectRedirectLoop(t *testing.T) {
	existing := []Redirect{
		{ID: 1, OldPath: "/a/", NewPath: "/b/", StatusCode: 301},
		{ID: 2, OldPath: "/b/", NewPath: "/c/", StatusCode: 301},
	}
	// Rantai lurus /x/ -> /a/ -> /b/ -> /c/ bukan loop.
	if err := DetectRedirectLoop(
		Redirect{OldPath: "/x/", NewPath: "/a/"}, existing); err != nil {
		t.Errorf("rantai lurus ditolak: %v", err)
	}
	// Menutup rantai jadi loop: /c/ -> /a/ (a->b->c->a).
	err := DetectRedirectLoop(Redirect{OldPath: "/c/", NewPath: "/a/"}, existing)
	if err == nil || !strings.Contains(err.Error(), "loop") {
		t.Errorf("loop A->B->C->A tidak terdeteksi: %v", err)
	}
	// Loop langsung A->A, termasuk varian trailing slash.
	if err := DetectRedirectLoop(
		Redirect{OldPath: "/a/", NewPath: "/a"}, nil); err == nil {
		t.Error("loop A->A tidak terdeteksi")
	}
	// Edit redirect yang sama tidak menabrak dirinya sendiri.
	if err := DetectRedirectLoop(
		Redirect{ID: 1, OldPath: "/a/", NewPath: "/artikel-baru/"}, existing); err != nil {
		t.Errorf("edit redirect sendiri ditolak: %v", err)
	}
	// Tujuan eksternal tidak pernah loop internal.
	if err := DetectRedirectLoop(
		Redirect{OldPath: "/a/", NewPath: "https://example.com/a/"}, existing); err != nil {
		t.Errorf("tujuan eksternal ditolak: %v", err)
	}
	// Loop lama di data existing yang disentuh candidate terdeteksi.
	looped := []Redirect{
		{ID: 1, OldPath: "/a/", NewPath: "/b/"},
		{ID: 2, OldPath: "/b/", NewPath: "/a/"},
	}
	if err := DetectRedirectLoop(
		Redirect{OldPath: "/x/", NewPath: "/a/"}, looped); err == nil {
		t.Error("rantai masuk loop existing tidak terdeteksi")
	}
}
