package ogimage

import (
	"bytes"
	"image/png"
	"strings"
	"testing"
)

func decode(t *testing.T, data []byte) (int, int) {
	t.Helper()
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("PNG tidak valid: %v", err)
	}
	return cfg.Width, cfg.Height
}

func TestRenderDimensiDanDeterministik(t *testing.T) {
	in := Input{
		Title:    "Cara Membuat Blog dengan Golang untuk Pemula",
		Badge:    "Pemrograman",
		SiteName: "Junandia",
		Lang:     "id",
	}
	a, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := decode(t, a); w != Width || h != Height {
		t.Fatalf("dimensi = %dx%d, mau %dx%d", w, h, Width, Height)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("render tidak deterministik: byte berbeda untuk input sama")
	}
	if len(a) < 5000 {
		t.Fatalf("PNG mencurigakan kecil: %d byte", len(a))
	}
	// Judul berubah = gambar + hash berubah (invalidasi cache).
	in2 := in
	in2.Title = "Judul Lain Sama Sekali"
	c, err := Render(in2)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, c) {
		t.Fatal("judul berbeda menghasilkan gambar sama")
	}
	if Hash(in) == Hash(in2) {
		t.Fatal("judul berbeda menghasilkan hash sama")
	}
	in3 := in
	in3.Badge = "Aplikasi"
	if Hash(in) == Hash(in3) {
		t.Fatal("kategori berbeda menghasilkan hash sama")
	}
}

func TestRenderJudulSangatPanjang(t *testing.T) {
	long := strings.Repeat("Tutorial lengkap langkah demi langkah untuk pemula ", 12)
	data, err := Render(Input{Title: long, Badge: "Tutorial HP/Laptop", SiteName: "Junandia", Lang: "id"})
	if err != nil {
		t.Fatal(err)
	}
	if w, h := decode(t, data); w != Width || h != Height {
		t.Fatalf("dimensi judul panjang = %dx%d", w, h)
	}
	// Satu kata raksasa tanpa spasi juga tidak boleh meluber/crash.
	data, err = Render(Input{Title: strings.Repeat("a", 400), SiteName: "Junandia"})
	if err != nil {
		t.Fatal(err)
	}
	decode(t, data)
}

func TestRenderEmojiDanKarakterIndonesia(t *testing.T) {
	// Emoji/aksara lain dibuang, diakritik Latin tetap; tidak crash.
	data, err := Render(Input{
		Title:    "Resep Sederhana 🍜 untuk Keluarga — Café, naïve, façade! 你好",
		Badge:    "Parenting 👶",
		SiteName: "Junandia",
		Lang:     "id",
	})
	if err != nil {
		t.Fatal(err)
	}
	decode(t, data)
	if got := sanitize("Halo 🍜 dunia"); got != "Halo dunia" {
		t.Fatalf("sanitize emoji = %q", got)
	}
	if got := sanitize("Café — “kutip” …"); got != "Café — “kutip” …" {
		t.Fatalf("sanitize Latin = %q", got)
	}
	// Judul hanya emoji/kosong -> label bawaan dwibahasa.
	for _, in := range []Input{
		{Title: "🍜🍜🍜", Lang: "id"},
		{Title: "", Lang: "en"},
		{},
	} {
		data, err := Render(in)
		if err != nil {
			t.Fatalf("render %+v: %v", in, err)
		}
		decode(t, data)
	}
}

func TestWrapDanPotong(t *testing.T) {
	if err := loadFonts(); err != nil {
		t.Fatal(err)
	}
	f, err := face(boldFont, 48)
	if err != nil {
		t.Fatal(err)
	}
	lines := wrap(f, "satu dua tiga empat lima enam tujuh delapan sembilan sepuluh", 400)
	if len(lines) < 2 {
		t.Fatalf("wrap tidak memecah baris: %v", lines)
	}
	for _, line := range lines {
		if measure(f, line) > 400 {
			t.Fatalf("baris %q lebih lebar dari batas", line)
		}
	}
	if got := truncateRunes("Kategori Sangat Panjang Sekali Melebihi Batas", 10); len([]rune(got)) > 10 || !strings.HasSuffix(got, "…") {
		t.Fatalf("truncateRunes = %q", got)
	}
}
