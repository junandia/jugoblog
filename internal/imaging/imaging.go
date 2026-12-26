// Package imaging membuat turunan gambar upload (kartu #58
// Optimasi Gambar v2): WebP utama (maks lebar 1600), varian
// responsif 320/640/960/1280 untuk srcset, dan thumbnail,
// tanpa upscale dan tanpa binary eksternal / cgo.
//
// Encoder WebP lossy (VP8): github.com/deepteams/webp (pure Go,
// MIT, nol dependensi). Encoder WebP lossless (VP8L):
// github.com/HugoSmits86/nativewebp (pure Go, MIT).
//
// Pengukuran pada foto nyata 1920x1280 (JPEG asli 430.853 byte),
// lebar 1280: lossy q80 = 220.366 byte PSNR 36,2 dB; JPEG q82 =
// 251.403 byte PSNR 33,9 dB; lossless = 1.425.508 byte. Jadi
// untuk foto, lossless ~6,5x lebih besar dari lossy — strategi
// cerdasnya: encode lossy q80 selalu jadi kandidat, lossless
// ikut jadi kandidat untuk PNG/GIF/WebP/alpha (screenshot &
// grafis sering lebih kecil lossless dan teksnya tetap tajam),
// lalu kandidat terkecil yang dipakai. Format terpilih dicatat
// per varian ("webp-lossy" / "webp-lossless") — tidak ada klaim
// lossy untuk file yang sebenarnya lossless, dan sebaliknya.
// Setiap hasil encode diverifikasi decode-ulang (dimensi harus
// sama) sebelum diterima; kandidat yang gagal dibuang.
//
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
	deepwebp "github.com/deepteams/webp"
	"golang.org/x/image/draw"
)

// Lebar maksimum turunan utama dan thumbnail.
const (
	MaxWebPWidth  = 1600
	MaxThumbWidth = 400
)

// VariantWidths adalah lebar varian responsif srcset (kartu #58).
// Varian hanya dibuat bila lebih kecil dari lebar asli (tanpa
// upscale); gambar 1000px mendapat 320/640/960 + WebP utama
// 1000px sebagai kandidat terbesar srcset.
var VariantWidths = []int{320, 640, 960, 1280}

// LossyQuality kualitas WebP lossy turunan. q80 dipilih dari
// pengukuran di komentar package: lebih kecil dari JPEG q82
// sekaligus PSNR lebih tinggi pada foto nyata.
const LossyQuality = 80

// Format turunan yang dicatat di metadata varian.
const (
	FormatLossy    = "webp-lossy"
	FormatLossless = "webp-lossless"
)

// Varian adalah satu turunan responsif siap tulis ke disk.
type Varian struct {
	Width  int
	Height int
	Data   []byte
	Format string // FormatLossy / FormatLossless
}

// Hasil adalah turunan satu gambar upload. WebP/Thumb/Variants
// kosong berarti turunan tidak dibuat (format tidak bisa
// didecode / GIF animasi); pemanggil menyimpan original saja dan
// frontend fallback ke original (kompatibel media lama).
type Hasil struct {
	Width    int
	Height   int
	WebP     []byte // nil bila tidak dibuat / original sudah WebP
	Thumb    []byte // nil bila tidak dibuat
	Variants []Varian
	// Catatan menjelaskan kenapa turunan kosong (untuk log),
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
		return nil, fmt.Errorf("encode webp lossless: %w", err)
	}
	return buf.Bytes(), nil
}

// EncodeWebPLossy meng-encode gambar jadi WebP lossy (VP8)
// kualitas LossyQuality.
func EncodeWebPLossy(img image.Image) ([]byte, error) {
	var buf bytes.Buffer
	if err := deepwebp.Encode(&buf, img, &deepwebp.EncoderOptions{Quality: LossyQuality}); err != nil {
		return nil, fmt.Errorf("encode webp lossy: %w", err)
	}
	return buf.Bytes(), nil
}

// verifyWebP memastikan data WebP bisa didecode ulang dengan
// dimensi yang sama seperti gambar sumbernya.
func verifyWebP(data []byte, want image.Rectangle) bool {
	img, err := deepwebp.Decode(bytes.NewReader(data))
	if err != nil {
		img, err = nativewebp.Decode(bytes.NewReader(data))
		if err != nil {
			return false
		}
	}
	b := img.Bounds()
	return b.Dx() == want.Dx() && b.Dy() == want.Dy()
}

// encodeSmart memilih kandidat WebP terkecil yang terverifikasi:
// lossy selalu, lossless hanya bila allowLossless (PNG/GIF/WebP/
// alpha — untuk foto JPEG lossless terbukti ~6,5x lebih besar,
// jadi tidak membuang waktu encode-nya).
func encodeSmart(img image.Image, allowLossless bool) ([]byte, string, error) {
	lossy, lossyErr := EncodeWebPLossy(img)
	if lossyErr == nil && !verifyWebP(lossy, img.Bounds()) {
		lossy, lossyErr = nil, fmt.Errorf("webp lossy gagal verifikasi decode-ulang")
	}
	if !allowLossless {
		return lossy, FormatLossy, lossyErr
	}
	lossless, losslessErr := EncodeWebP(img)
	if losslessErr == nil && !verifyWebP(lossless, img.Bounds()) {
		lossless, losslessErr = nil, fmt.Errorf("webp lossless gagal verifikasi decode-ulang")
	}
	switch {
	case lossyErr != nil && losslessErr != nil:
		return nil, "", lossyErr
	case lossyErr != nil:
		return lossless, FormatLossless, nil
	case losslessErr != nil:
		return lossy, FormatLossy, nil
	case len(lossless) < len(lossy):
		return lossless, FormatLossless, nil
	default:
		return lossy, FormatLossy, nil
	}
}

// hasAlpha melaporkan apakah ada piksel tidak opak. Sampling
// langkah tetap agar gambar 40 MP tidak dipindai penuh.
func hasAlpha(img image.Image) bool {
	b := img.Bounds()
	step := 1
	if n := b.Dx() * b.Dy(); n > 1_000_000 {
		step = 4
	}
	for y := b.Min.Y; y < b.Max.Y; y += step {
		for x := b.Min.X; x < b.Max.X; x += step {
			if _, _, _, a := img.At(x, y).RGBA(); a != 0xffff {
				return true
			}
		}
	}
	return false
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
		return nil // webp: dicek sesudah decode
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
		// deepteams/webp mendecode lossy (VP8) maupun lossless
		// (VP8L); upload WebP lossy dari luar kini ikut dibuatkan
		// varian (sebelumnya hanya lossless yang terbaca).
		img, err := deepwebp.Decode(r)
		if err != nil {
			return nativewebp.Decode(bytes.NewReader(data))
		}
		return img, nil
	default:
		return nil, fmt.Errorf("mime tidak didukung: %s", mime)
	}
}

// Proses membuat turunan WebP utama + varian responsif +
// thumbnail dari data upload. Tidak pernah mengembalikan error
// fatal: kegagalan turunan dicatat di Hasil.Catatan dan original
// tetap disimpan pemanggil.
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
	allowLossless := mime != "image/jpeg" || hasAlpha(img)

	for _, w := range VariantWidths {
		if w >= b.Dx() {
			continue
		}
		resized := ResizeMaxWidth(img, w)
		enc, format, err := encodeSmart(resized, allowLossless)
		if err != nil {
			hasil.Catatan = err.Error()
			return hasil
		}
		rb := resized.Bounds()
		hasil.Variants = append(hasil.Variants, Varian{
			Width: rb.Dx(), Height: rb.Dy(), Data: enc, Format: format,
		})
	}

	if mime != "image/webp" {
		webp, _, err := encodeSmart(ResizeMaxWidth(img, MaxWebPWidth), allowLossless)
		if err != nil {
			hasil.Catatan = err.Error()
			return hasil
		}
		hasil.WebP = webp
	}
	if len(hasil.Variants) > 0 {
		hasil.Thumb = hasil.Variants[0].Data
	} else {
		thumb, _, err := encodeSmart(ResizeMaxWidth(img, MaxThumbWidth), allowLossless)
		if err != nil {
			hasil.Catatan = err.Error()
			return hasil
		}
		hasil.Thumb = thumb
	}
	return hasil
}
