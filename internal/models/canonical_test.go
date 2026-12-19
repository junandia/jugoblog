package models

import "testing"

// L4 pentest 19 Des 2026: canonical_url hanya http/https/path relatif.
func TestValidateCanonicalURL(t *testing.T) {
	for _, ok := range []string{
		"", "https://example.com/artikel/", "http://example.com/",
		"/artikel/", "  https://example.com/x  ",
	} {
		if err := ValidateCanonicalURL(ok); err != nil {
			t.Errorf("ValidateCanonicalURL(%q) = %v, mau nil", ok, err)
		}
	}
	for _, bad := range []string{
		"javascript:alert(1)", "data:text/html,x", "//evil.example/x",
		"ftp://example.com/x", "example.com/tanpa-skema",
	} {
		if err := ValidateCanonicalURL(bad); err == nil {
			t.Errorf("ValidateCanonicalURL(%q) = nil, mau error", bad)
		}
	}
}
