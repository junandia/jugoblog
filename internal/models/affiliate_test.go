package models

import "testing"

// Validasi tautan afiliasi (kartu #68): URL tujuan hanya https
// ber-host publik; skema jahat dan host lokal ditolak.
func TestValidateAffiliateTargetURL(t *testing.T) {
	ok := []string{
		"https://toko.contoh/produk?ref=abc",
		"https://sub.domain.co.id/a/b#frag",
		"https://example.com:443/x",
	}
	for _, u := range ok {
		if err := ValidateAffiliateTargetURL(u); err != nil {
			t.Errorf("URL sah %q ditolak: %v", u, err)
		}
	}
	bad := []string{
		"",
		"javascript:alert(1)",
		"data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==",
		"http://toko.contoh/produk",
		"//toko.contoh/produk",
		"/go/slug/",
		"https://user:pass@toko.contoh/produk",
		"https://localhost/produk",
		"https://server.local/produk",
		"https://127.0.0.1/produk",
		"https://10.0.0.5/produk",
		"https://169.254.169.254/latest/meta-data",
		"https://toko.contoh:8443/produk",
		"https://tanpatitik/produk",
		"https://toko.contoh/pro duk",
		"https://",
		"ftp://toko.contoh/file",
	}
	for _, u := range bad {
		if err := ValidateAffiliateTargetURL(u); err == nil {
			t.Errorf("URL jahat/tidak sah %q diterima", u)
		}
	}
}

func TestValidateAffiliateSlug(t *testing.T) {
	for _, s := range []string{"a", "produk-1", "abc123", "a-b-c"} {
		if err := ValidateAffiliateSlug(s); err != nil {
			t.Errorf("slug sah %q ditolak: %v", s, err)
		}
	}
	for _, s := range []string{"", "-abc", "abc-", "Abc", "a b", "a/b", "a_b", "a.b"} {
		if err := ValidateAffiliateSlug(s); err == nil {
			t.Errorf("slug tidak sah %q diterima", s)
		}
	}
}

func TestAffiliateShortPath(t *testing.T) {
	l := AffiliateLink{Slug: "uji"}
	if l.ShortPath() != "/go/uji/" {
		t.Errorf("ShortPath = %q", l.ShortPath())
	}
}
