// Package imaging membuat turunan gambar upload: versi WebP
// (maks lebar 1600) dan thumbnail WebP kecil (maks lebar 400),
// tanpa upscale dan tanpa binary eksternal / cgo.
//
// Encoder WebP: github.com/HugoSmits86/nativewebp (pure Go, MIT).
// Keterbatasan jujur: encoder itu hanya WebP lossless (VP8L), jadi
// untuk foto hasil WebP bisa lebih besar dari JPEG aslinya; resize
// ke maks 1600px membantu, dan frontend tetap menyediakan <img>
// original sebagai fallback lewat <picture>.
// Resize: golang.org/x/image/draw (BSD-3-Clause).
package imaging

import (
	"bytes"
	"fmt"
	"image"
	"image/gif"
	"image/jpeg"
	"image/png"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/draw"
)

// Lebar maksimum turunan.
const (
	MaxWebPWidth  = 1600
	MaxThumbWidth = 400
)

// Hasil adalah turunan satu gambar upload. WebP/Thumb kosong berarti
// turunan tidak dibuat (format tidak bisa didecode / GIF animasi);
// pemanggil menyimpan original saja dan frontend fallback ke original.
type Hasil struct {
	Width  int
	Height int
	WebP   []byte // nil bila tidak dibuat / original sudah WebP
	Thumb  []byte // nil bila tidak dibuat
	// Catatan menjelaskan kenapa turunan kosong (untuk log/dokumen),
	// kosong bila turunan berhasil dibuat.
	Catatan string
}

// ResizeMaxWidth mengecilkan gambar ke maks lebar maxW, proporsional,
// tanpa upscale. Gambar yang sudah lebih kecil dikembalikan apa adanya.
func ResizeMaxWidth(img image.Image, maxW int) image.Image {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= maxW || w == 0 {
		return img
	}
	nh := h * maxW / w
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, maxW, nh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, b, draw.Over, nil)
	return dst
}

// EncodeWebP meng-encode gambar jadi WebP lossless (VP8L).
func EncodeWebP(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, img, nil); err != nil {
		return nil, fmt.Errorf("encode webp: %w", err)
	}
	return buf.Bytes(), nil
}

// MaxPixels batas piksel gambar upload (anti decompression bomb):
// file kecil berdimensi ekstrem ditolak sebelum decode penuh.
const MaxPixels = 40_000_000

func checkPixels(data []byte, mime string) error {
	r := bytes.NewReader(data)
	var cfg image.Config
	var err error
	switch mime {
	case "image/jpeg":
		cfg, err = jpeg.DecodeConfig(r)
	case "image/png":
		cfg, err = png.DecodeConfig(r)
	case "image/gif":
		cfg, err = gif.DecodeConfig(r)
	default:
		return nil // webp: decoder terbatas, dicek sesudah decode
	}
	if err != nil {
		return err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return fmt.Errorf("dimensi gambar %dx%d melewati batas %d piksel", cfg.Width, cfg.Height, MaxPixels)
	}
	return nil
}

// decode mendecode data gambar sesuai mime. GIF animasi (>1 frame)
// dikembalikan sebagai error khusus agar original dipertahankan utuh.
func decode(data []byte, mime string) (image.Image, error) {
	r := bytes.NewReader(data)
	switch mime {
	case "image/jpeg":
		return jpeg.Decode(r)
	case "image/png":
		return png.Decode(r)
	case "image/gif":
		g, err := gif.DecodeAll(r)
		if err != nil {
			return nil, err
		}
		if len(g.Image) > 1 {
			return nil, fmt.Errorf("gif animasi %d frame: turunan dilewati agar animasi utuh", len(g.Image))
		}
		if len(g.Image) == 0 {
			return nil, fmt.Errorf("gif tanpa frame")
		}
		return g.Image[0], nil
	case "image/webp":
		// Decoder x/image/webp (lewat nativewebp) hanya mendukung
		// WebP lossless; WebP lossy dari luar bisa gagal di sini.
		return nativewebp.Decode(r)
	default:
		return nil, fmt.Errorf("mime tidak didukung: %s", mime)
	}
}

// Proses membuat turunan WebP + thumbnail dari data upload.
// Tidak pernah mengembalikan error fatal: kegagalan turunan dicatat
// di Hasil.Catatan dan original tetap disimpan pemanggil.
func Proses(data []byte, mime string) Hasil {
	if err := checkPixels(data, mime); err != nil {
		return Hasil{Catatan: err.Error()}
	}
	img, err := decode(data, mime)
	if err != nil {
		return Hasil{Catatan: err.Error()}
	}
	b := img.Bounds()
	if int64(b.Dx())*int64(b.Dy()) > MaxPixels {
		return Hasil{Catatan: fmt.Sprintf("dimensi gambar %dx%d melewati batas %d piksel", b.Dx(), b.Dy(), MaxPixels)}
	}
	hasil := Hasil{Width: b.Dx(), Height: b.Dy()}
	if mime != "image/webp" {
		webp, err := EncodeWebP(ResizeMaxWidth(img, MaxWebPWidth))
		if err != nil {
			hasil.Catatan = err.Error()
			return hasil
		}
		hasil.WebP = webp
	}
	thumb, err := EncodeWebP(ResizeMaxWidth(img, MaxThumbWidth))
	if err != nil {
		hasil.Catatan = err.Error()
		return hasil
	}
	hasil.Thumb = thumb
	return hasil
}
