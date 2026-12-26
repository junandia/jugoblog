package imaging_test

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/junandia/jugoblog/internal/imaging"
)

func gambarUji(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{uint8(x % 256), uint8(y % 256), 128, 255})
		}
	}
	return img
}

func TestResizeMaxWidthTanpaUpscale(t *testing.T) {
	besar := imaging.ResizeMaxWidth(gambarUji(3200, 1600), 1600)
	if got := besar.Bounds(); got.Dx() != 1600 || got.Dy() != 800 {
		t.Errorf("resize 3200x1600 -> %dx%d, mau 1600x800", got.Dx(), got.Dy())
	}
	kecil := imaging.ResizeMaxWidth(gambarUji(300, 200), 400)
	if got := kecil.Bounds(); got.Dx() != 300 || got.Dy() != 200 {
		t.Errorf("gambar kecil ikut ter-upscale: %dx%d", got.Dx(), got.Dy())
	}
}

func cekMagicWebP(t *testing.T, nama string, data []byte) {
	t.Helper()
	if len(data) < 12 || string(data[:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		t.Errorf("%s bukan WebP valid (magic RIFF/WEBP tidak ada, %d byte)", nama, len(data))
	}
}

func TestProsesPNGJadiWebPDanThumb(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, gambarUji(2000, 1000)); err != nil {
		t.Fatal(err)
	}
	hasil := imaging.Proses(buf.Bytes(), "image/png")
	if hasil.Width != 2000 || hasil.Height != 1000 {
		t.Errorf("dimensi = %dx%d, mau 2000x1000", hasil.Width, hasil.Height)
	}
	cekMagicWebP(t, "webp", hasil.WebP)
	cekMagicWebP(t, "thumb", hasil.Thumb)
	if hasil.Catatan != "" {
		t.Errorf("catatan tidak kosong: %s", hasil.Catatan)
	}
}

func TestProsesJPGJadiWebP(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, gambarUji(800, 600), &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	hasil := imaging.Proses(buf.Bytes(), "image/jpeg")
	cekMagicWebP(t, "webp", hasil.WebP)
	cekMagicWebP(t, "thumb", hasil.Thumb)
}

func TestProsesGIFAnimasiDilewati(t *testing.T) {
	g := &gif.GIF{
		Image: []*image.Paletted{
			image.NewPaletted(image.Rect(0, 0, 10, 10), color.Palette{color.Black, color.White}),
			image.NewPaletted(image.Rect(0, 0, 10, 10), color.Palette{color.Black, color.White}),
		},
		Delay: []int{10, 10},
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	hasil := imaging.Proses(buf.Bytes(), "image/gif")
	if hasil.WebP != nil || hasil.Thumb != nil {
		t.Error("GIF animasi seharusnya tidak dibuatkan turunan")
	}
	if hasil.Catatan == "" {
		t.Error("GIF animasi seharusnya ada catatan keterbatasan")
	}
}

// fotoUji gambar mirip foto (gradien + noise deterministik)
// agar encoder lossy/lossless berperilaku seperti foto nyata.
func fotoUji(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	seed := uint32(12345)
	rnd := func() uint8 {
		seed = seed*1664525 + 1013904223
		return uint8(seed >> 24)
	}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{
				uint8((x*255/w + int(rnd())/4) % 256),
				uint8((y*255/h + int(rnd())/4) % 256),
				uint8(((x+y)*255/(w+h) + int(rnd())/4) % 256), 255})
		}
	}
	return img
}

func TestProsesFotoVarianResponsifLossy(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, fotoUji(1920, 1280), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	hasil := imaging.Proses(buf.Bytes(), "image/jpeg")
	if hasil.Catatan != "" {
		t.Fatalf("catatan: %s", hasil.Catatan)
	}
	want := []int{320, 640, 960, 1280}
	if len(hasil.Variants) != len(want) {
		t.Fatalf("varian = %d, mau %d", len(hasil.Variants), len(want))
	}
	for i, v := range hasil.Variants {
		if v.Width != want[i] {
			t.Errorf("varian[%d] lebar %d, mau %d", i, v.Width, want[i])
		}
		if v.Height != 1280*want[i]/1920 {
			t.Errorf("varian %dw tinggi %d, mau %d", v.Width, v.Height, 1280*want[i]/1920)
		}
		cekMagicWebP(t, "varian", v.Data)
		if v.Format != imaging.FormatLossy {
			t.Errorf("varian foto format %q, mau lossy (jujur, bukan lossless)", v.Format)
		}
		// Chunk VP8 (lossy) ada di byte 12..16, bukan VP8L.
		if string(v.Data[12:16]) != "VP8 " {
			t.Errorf("varian %dw chunk %q, mau 'VP8 ' lossy", v.Width, v.Data[12:16])
		}
	}
	// Lossy jauh lebih kecil dari lossless untuk foto.
	lossless, err := imaging.EncodeWebP(imaging.ResizeMaxWidth(fotoUji(1920, 1280), 1280))
	if err != nil {
		t.Fatal(err)
	}
	if len(hasil.Variants[3].Data)*2 > len(lossless) {
		t.Errorf("varian 1280 lossy %d byte tidak jauh lebih kecil dari lossless %d",
			len(hasil.Variants[3].Data), len(lossless))
	}
	cekMagicWebP(t, "webp utama", hasil.WebP)
	cekMagicWebP(t, "thumb", hasil.Thumb)
}

func TestProsesTanpaUpscaleVarian(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, fotoUji(1000, 500), &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	hasil := imaging.Proses(buf.Bytes(), "image/jpeg")
	if len(hasil.Variants) != 3 {
		t.Fatalf("gambar 1000px varian = %d, mau 3 (320/640/960)", len(hasil.Variants))
	}
	for _, v := range hasil.Variants {
		if v.Width >= 1000 {
			t.Errorf("varian %d meng-upscale gambar 1000px", v.Width)
		}
	}
	var kecil bytes.Buffer
	if err := jpeg.Encode(&kecil, fotoUji(200, 100), &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	hasilKecil := imaging.Proses(kecil.Bytes(), "image/jpeg")
	if len(hasilKecil.Variants) != 0 {
		t.Errorf("gambar 200px seharusnya tanpa varian, dapat %d", len(hasilKecil.Variants))
	}
	cekMagicWebP(t, "webp kecil", hasilKecil.WebP)
	cekMagicWebP(t, "thumb kecil", hasilKecil.Thumb)
}

func TestProsesPNGAlphaPilihTerkecil(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.NRGBA{200, 100, 50, uint8(x * 255 / 800)})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	hasil := imaging.Proses(buf.Bytes(), "image/png")
	if hasil.Catatan != "" {
		t.Fatalf("catatan: %s", hasil.Catatan)
	}
	if len(hasil.Variants) != 2 { // 320, 640
		t.Fatalf("varian PNG alpha = %d, mau 2", len(hasil.Variants))
	}
	for _, v := range hasil.Variants {
		cekMagicWebP(t, "varian alpha", v.Data)
		if v.Format != imaging.FormatLossy && v.Format != imaging.FormatLossless {
			t.Errorf("format varian tidak dikenal: %q", v.Format)
		}
	}
}

func TestProsesWebPLossyUploadDapatVarian(t *testing.T) {
	lossy, err := imaging.EncodeWebPLossy(fotoUji(1280, 720))
	if err != nil {
		t.Fatal(err)
	}
	hasil := imaging.Proses(lossy, "image/webp")
	if hasil.Width != 1280 || hasil.Height != 720 {
		t.Fatalf("dimensi webp lossy = %dx%d, mau 1280x720", hasil.Width, hasil.Height)
	}
	if len(hasil.Variants) != 3 { // 320, 640, 960
		t.Errorf("varian dari webp lossy = %d, mau 3", len(hasil.Variants))
	}
	if hasil.WebP != nil {
		t.Error("original webp: WebP utama seharusnya nil (original dipakai)")
	}
}
