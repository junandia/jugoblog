package models

import "testing"

func TestShouldLogNotFound(t *testing.T) {
	cases := []struct {
		method, path string
		want         bool
	}{
		{"GET", "/artikel-hilang/", true},
		{"HEAD", "/en/gone/", true},
		{"GET", "/kategori/tidak-ada/", true},
		{"POST", "/artikel-hilang/", false},
		{"GET", "/admin/posts/999/edit", false},
		{"GET", "/api/v1/posts/hilang", false},
		{"GET", "/static/css/hilang.css", false},
		{"GET", "/uploads/2026/hilang.jpg", false},
		{"GET", "/ads.txt", false},
		{"GET", "/.env", false},
		{"GET", "/wp-login.php", false},
		{"GET", "/wp-admin/install.php", false},
		{"GET", "/backup.sql", false},
		{"GET", "//evil.example/", false},
	}
	for _, c := range cases {
		if got := ShouldLogNotFound(c.method, c.path); got != c.want {
			t.Errorf("ShouldLogNotFound(%s %s) = %v, mau %v", c.method, c.path, got, c.want)
		}
	}
}

func TestSanitizeReferrerBuangQuery(t *testing.T) {
	if got := sanitizeReferrer("https://google.example/search?q=rahasia&token=abc#frag"); got != "https://google.example/search" {
		t.Errorf("referrer = %q, mau tanpa query/fragment", got)
	}
	if got := sanitizeReferrer("javascript:alert(1)"); got != "" {
		t.Errorf("referrer javascript = %q, mau kosong", got)
	}
	if got := sanitizeReferrer(""); got != "" {
		t.Errorf("referrer kosong = %q", got)
	}
}
