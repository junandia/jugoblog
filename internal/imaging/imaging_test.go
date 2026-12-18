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
