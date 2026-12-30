package models

import (
	"strings"
	"testing"
)

// Normalisasi + penyaring sensitif wawasan pencarian (kartu #67):
// kata kunci wajar ternormalisasi; email/URL/token/nomor panjang/
// query terlalu panjang dibuang, tidak pernah dicatat.
func TestNormalizeSearchKeyword(t *testing.T) {
	good := map[string]string{
		"Cara Install WordPress": "cara install wordpress",
		"  hp   lemot\tkenapa  ": "hp lemot kenapa",
		"windows 11":             "windows 11",
		"error 404":              "error 404",
		"harga token pln 2026":   "harga token pln 2026",
		"how to reset password":  "how to reset password",
	}
	for in, want := range good {
		got, ok := NormalizeSearchKeyword(in)
		if !ok || got != want {
			t.Errorf("NormalizeSearchKeyword(%q) = %q,%v mau %q,true", in, got, ok, want)
		}
	}
	bad := []string{
		"", " ", "a", "!!!",
		"nama.saya@gmail.com",        // mirip email
		"https://contoh.com/rahasia", // URL
		"www.contoh.com",             // URL tanpa skema
		"081234567890",               // nomor HP
		"kode otp 1234567",           // deretan angka panjang
		"4111 1111 1111 1111",        // mirip nomor kartu
		"a1b2c3d4e5f6g7h8i9j0k1l2",   // token acak panjang
		"token " + strings.Repeat("x", 40),
		strings.Repeat("kata ", 30), // query terlalu panjang
	}
	for _, in := range bad {
		if got, ok := NormalizeSearchKeyword(in); ok {
			t.Errorf("NormalizeSearchKeyword(%q) = %q,true mau dibuang", in, got)
		}
	}
}

func TestSearchInsightAvgResults(t *testing.T) {
	if got := (SearchInsight{Searches: 4, TotalResults: 10}).AvgResults(); got != 2.5 {
		t.Errorf("AvgResults = %v mau 2.5", got)
	}
	if got := (SearchInsight{}).AvgResults(); got != 0 {
		t.Errorf("AvgResults kosong = %v mau 0", got)
	}
}
