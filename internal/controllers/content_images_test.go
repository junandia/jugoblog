package controllers

import "testing"

func TestUploadPathOf(t *testing.T) {
	cases := map[string]string{
		"/uploads/2026/12/a.jpg":                  "/uploads/2026/12/a.jpg",
		"https://contoh.id/uploads/2026/12/a.jpg": "/uploads/2026/12/a.jpg",
		"/uploads/a.jpg?v=2":                      "/uploads/a.jpg",
		"https://luar.id/gambar.jpg":              "",
		"data:image/png;base64,AAAA":              "",
		"":                                        "",
		"/static/logo.png":                        "",
	}
	for in, want := range cases {
		if got := uploadPathOf(in); got != want {
			t.Errorf("uploadPathOf(%q) = %q, mau %q", in, got, want)
		}
	}
}

func TestImgAttr(t *testing.T) {
	tag := `<img src="/uploads/a.jpg" alt="Foto &amp; kopi" width="800">`
	if got := contentImgAttr(tag, "src"); got != "/uploads/a.jpg" {
		t.Errorf("src = %q", got)
	}
	if got := contentImgAttr(tag, "width"); got != "800" {
		t.Errorf("width = %q", got)
	}
	if got := contentImgAttr(tag, "srcset"); got != "" {
		t.Errorf("srcset = %q, mau kosong", got)
	}
}
