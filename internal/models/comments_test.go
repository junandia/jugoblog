package models

import "testing"

func TestSpamScore(t *testing.T) {
	if s := SpamScore("Budi", "budi@example.com", "Artikelnya membantu, terima kasih."); s != 0 {
		t.Fatalf("komentar bersih skor %d", s)
	}
	if s := SpamScore("Promo", "x@example.com", "casino judi https://a.example https://b.example www.c.example"); s < 6 {
		t.Fatalf("spam skor %d, mau >=6", s)
	}
}
