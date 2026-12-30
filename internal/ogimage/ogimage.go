// Package ogimage membuat gambar Open Graph / featured otomatis
// 1280x720 (kartu #66): template navy-teal dengan badge kategori,
// judul besar yang wrap otomatis, dan nama situs, tanpa wajah dan
// tanpa binary eksternal.
//
// Font ter-embed dari golang.org/x/image/font/gofont (Go Bold +
// Go Regular, BSD-3-Clause, lihat THIRD-PARTY-NOTICES.md) — tidak
// ada file font tambahan di repo dan tidak ada dependensi baru
// (x/image sudah dipakai resize gambar kartu #58).
//
// Hasil deterministik: input yang sama selalu menghasilkan byte PNG
// yang sama (tanpa timestamp/acak), jadi aman di-cache agresif
// dengan ETag = hash input. Judul sangat panjang dipotong rapi
// dengan elipsis; karakter di luar cakupan font Latin (emoji,
// aksara lain, kontrol) dibuang jadi spasi, tidak pernah crash dan
// tidak tampil sebagai kotak tofu.
//
// Gambar ini FALLBACK: hanya dipakai sebagai og:image/twitter:image
// bila artikel tidak punya OG image manual dan tidak punya featured
// image. Ia bukan pengganti gambar utama (mis. desain Canva) —
// featured/OG manual selalu menang.
package ogimage

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Dimensi standar gambar OG (rasio 1.91:1 yang diminta
// Facebook/X/WhatsApp untuk kartu besar).
const (
	Width  = 1280
	Height = 720
)

// TemplateVersion ikut di-hash: naikkan bila desain template
// berubah supaya URL/ETag lama tidak menyajikan gambar basi dari
// cache immutable.
const TemplateVersion = 1

// Input satu gambar OG. Badge adalah label kategori (kosong =
// label bawaan sesuai bahasa); Lang "id"/"en" hanya menentukan
// label bawaan itu.
type Input struct {
	Title    string
	Badge    string
	SiteName string
	Lang     string
}

// Hash sidik jari deterministik input + versi template (hex
// sha256). Dipakai sebagai ETag dan parameter versi URL (?v=)
// supaya perubahan judul/kategori/nama situs otomatis
// menginvalidasi cache gambar lama.
func Hash(in Input) string {
	sum := sha256.Sum256([]byte(fmt.Sprintf("ogimage-v%d\x00%s\x00%s\x00%s\x00%s",
		TemplateVersion, in.Lang, in.Title, in.Badge, in.SiteName)))
	return hex.EncodeToString(sum[:])
}

// Warna template navy-teal (selaras featured image blog:
// navy gelap + aksen teal, teks putih besar).
var (
	navy      = color.RGBA{0x0B, 0x22, 0x39, 0xFF} // #0b2239
	tealDark  = color.RGBA{0x0B, 0x3B, 0x3F, 0xFF}
	teal      = color.RGBA{0x0F, 0x76, 0x6E, 0xFF} // #0f766e
	tealLight = color.RGBA{0x2D, 0xD4, 0xBF, 0xFF} // #2dd4bf
	white     = color.RGBA{0xFF, 0xFF, 0xFF, 0xFF}
	softWhite = color.RGBA{0xD7, 0xE3, 0xEF, 0xFF}
)

var (
	fontOnce   sync.Once
	boldFont   *opentype.Font
	regularFnt *opentype.Font
	fontErr    error
)

func loadFonts() error {
	fontOnce.Do(func() {
		if boldFont, fontErr = opentype.Parse(gobold.TTF); fontErr != nil {
			return
		}
		regularFnt, fontErr = opentype.Parse(goregular.TTF)
	})
	return fontErr
}

func face(f *opentype.Font, size float64) (font.Face, error) {
	return opentype.NewFace(f, &opentype.FaceOptions{
		Size: size, DPI: 72, Hinting: font.HintingFull,
	})
}

// sanitize membuang rune di luar cakupan Go Font Latin (emoji,
// aksara non-Latin, kontrol, combining mark) menjadi spasi lalu
// merapikan spasi beruntun. Huruf Indonesia (Latin dasar +
// diakritik Latin-1/Extended) tetap utuh.
func sanitize(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 0x20 && r <= 0x7E, // ASCII tercetak
			r >= 0xA0 && r <= 0x24F,    // Latin-1 + Latin Extended-A/B
			r >= 0x1E00 && r <= 0x1EFF, // Latin Extended Additional
			r >= 0x2010 && r <= 0x2027, // tanda baca umum (—, “, ”, …)
			r >= 0x2030 && r <= 0x205E, // ‰ ‹ › dll
			r == 0x20AC:                // €
			b.WriteRune(r)
		default:
			b.WriteRune(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// truncateRunes memotong s ke maks n rune dengan elipsis bila
// terpotong (untuk badge/nama situs satu baris).
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	if n < 1 {
		return ""
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

func measure(f font.Face, s string) float64 {
	return float64(font.MeasureString(f, s)) / 64
}

// wrap memecah teks jadi baris-baris selebar maks maxWidth px
// pada face f. Kata yang sendirian lebih lebar dari baris dipecah
// per rune supaya tidak pernah meluber keluar gambar.
func wrap(f font.Face, text string, maxWidth float64) []string {
	var lines []string
	var cur string
	flush := func() {
		if cur != "" {
			lines = append(lines, cur)
			cur = ""
		}
	}
	for _, word := range strings.Fields(text) {
		for measure(f, word) > maxWidth {
			// Kata raksasa: potong sebanyak rune yang muat.
			flush()
			r := []rune(word)
			n := 1
			for n < len(r) && measure(f, string(r[:n+1])) <= maxWidth {
				n++
			}
			lines = append(lines, string(r[:n]))
			word = string(r[n:])
		}
		switch {
		case cur == "":
			cur = word
		case measure(f, cur+" "+word) <= maxWidth:
			cur += " " + word
		default:
			flush()
			cur = word
		}
	}
	flush()
	return lines
}

// fitTitle memilih ukuran font judul terbesar yang muat dalam
// maks maxLines baris; bila tetap tidak muat di ukuran terkecil,
// baris terakhir dipotong rapi dengan elipsis.
func fitTitle(text string, maxWidth float64, maxLines int) (font.Face, []string, error) {
	sizes := []float64{76, 68, 60, 54, 48}
	var lastFace font.Face
	var lastLines []string
	for _, size := range sizes {
		f, err := face(boldFont, size)
		if err != nil {
			return nil, nil, err
		}
		lines := wrap(f, text, maxWidth)
		if len(lines) <= maxLines {
			return f, lines, nil
		}
		lastFace, lastLines = f, lines
	}
	lines := lastLines[:maxLines]
	last := []rune(lines[maxLines-1])
	for len(last) > 0 && measure(lastFace, string(last)+"…") > maxWidth {
		last = last[:len(last)-1]
	}
	lines[maxLines-1] = strings.TrimSpace(string(last)) + "…"
	return lastFace, lines, nil
}

// blend mencampur warna c di atas dst dengan alpha 0..1.
func blend(dst, c color.RGBA, alpha float64) color.RGBA {
	mix := func(a, b uint8) uint8 {
		return uint8(float64(a)*(1-alpha) + float64(b)*alpha + 0.5)
	}
	return color.RGBA{mix(dst.R, c.R), mix(dst.G, c.G), mix(dst.B, c.B), 0xFF}
}

func fillCircle(img *image.RGBA, cx, cy, radius int, c color.RGBA, alpha float64) {
	for y := cy - radius; y <= cy+radius; y++ {
		if y < 0 || y >= Height {
			continue
		}
		for x := cx - radius; x <= cx+radius; x++ {
			if x < 0 || x >= Width {
				continue
			}
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= radius*radius {
				img.SetRGBA(x, y, blend(img.RGBAAt(x, y), c, alpha))
			}
		}
	}
}

// fillRoundRect mengisi persegi sudut membulat (badge kategori).
func fillRoundRect(img *image.RGBA, x0, y0, x1, y1, radius int, c color.RGBA) {
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			// Jarak ke sudut terdekat menentukan di dalam/luar.
			cx := x
			if cx < x0+radius {
				cx = x0 + radius
			} else if cx > x1-1-radius {
				cx = x1 - 1 - radius
			}
			cy := y
			if cy < y0+radius {
				cy = y0 + radius
			} else if cy > y1-1-radius {
				cy = y1 - 1 - radius
			}
			dx, dy := x-cx, y-cy
			if dx*dx+dy*dy <= radius*radius {
				img.SetRGBA(x, y, c)
			}
		}
	}
}

func drawText(img *image.RGBA, f font.Face, c color.RGBA, x, baseline int, s string) {
	d := &font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(c),
		Face: f,
		Dot:  fixed.P(x, baseline),
	}
	d.DrawString(s)
}

// Render membuat PNG 1280x720 dari input. Deterministik: input
// sama = byte sama.
func Render(in Input) ([]byte, error) {
	if err := loadFonts(); err != nil {
		return nil, fmt.Errorf("ogimage: muat font: %w", err)
	}
	lang := "id"
	if in.Lang == "en" {
		lang = "en"
	}
	title := sanitize(in.Title)
	if title == "" {
		if lang == "en" {
			title = "Untitled"
		} else {
			title = "Tanpa Judul"
		}
	}
	badge := strings.ToUpper(sanitize(in.Badge))
	if badge == "" {
		if lang == "en" {
			badge = "ARTICLE"
		} else {
			badge = "ARTIKEL"
		}
	}
	badge = truncateRunes(badge, 30)
	site := truncateRunes(sanitize(in.SiteName), 42)
	if site == "" {
		site = "JuGoBlog"
	}

	img := image.NewRGBA(image.Rect(0, 0, Width, Height))
	// Latar gradasi diagonal navy -> teal gelap.
	for y := 0; y < Height; y++ {
		for x := 0; x < Width; x++ {
			t := float64(x+y) / float64(Width+Height)
			img.SetRGBA(x, y, blend(navy, tealDark, t))
		}
	}
	// Dekorasi lingkaran lembut kanan atas + kiri bawah (tanpa
	// wajah/foto, murni bentuk geometris).
	fillCircle(img, 1180, 60, 300, teal, 0.35)
	fillCircle(img, 1180, 60, 200, tealLight, 0.18)
	fillCircle(img, 60, 700, 180, teal, 0.25)

	const margin = 80
	textWidth := float64(Width - 2*margin)

	// Badge kategori: pil teal, teks putih kapital.
	badgeFace, err := face(boldFont, 28)
	if err != nil {
		return nil, err
	}
	badgeW := int(measure(badgeFace, badge)) + 48
	const badgeY, badgeH = 76, 52
	fillRoundRect(img, margin, badgeY, margin+badgeW, badgeY+badgeH, badgeH/2, teal)
	drawText(img, badgeFace, white, margin+24, badgeY+37, badge)

	// Judul besar putih, wrap otomatis maks 4 baris.
	titleFace, lines, err := fitTitle(title, textWidth, 4)
	if err != nil {
		return nil, err
	}
	metrics := titleFace.Metrics()
	lineHeight := int(float64(metrics.Height)/64*1.12 + 0.5)
	ascent := int(float64(metrics.Ascent)/64 + 0.5)
	// Blok judul diratakan tengah di area antara badge dan footer.
	const areaTop, areaBottom = 176, 584
	blockH := lineHeight*len(lines) - (lineHeight - ascent)
	baseline := areaTop + (areaBottom-areaTop-blockH)/2 + ascent
	for _, line := range lines {
		drawText(img, titleFace, white, margin, baseline, line)
		baseline += lineHeight
	}

	// Footer: garis aksen teal + nama situs.
	for y := 612; y < 619; y++ {
		for x := margin; x < margin+72; x++ {
			img.SetRGBA(x, y, tealLight)
		}
	}
	siteFace, err := face(boldFont, 36)
	if err != nil {
		return nil, err
	}
	drawText(img, siteFace, softWhite, margin, 672, site)
	// Label kecil kanan bawah sesuai bahasa artikel.
	tagFace, err := face(regularFnt, 24)
	if err != nil {
		return nil, err
	}
	tag := "Baca selengkapnya"
	if lang == "en" {
		tag = "Read more"
	}
	tagW := int(measure(tagFace, tag))
	drawText(img, tagFace, softWhite, Width-margin-tagW, 672, tag)

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	if err := enc.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("ogimage: encode PNG: %w", err)
	}
	return buf.Bytes(), nil
}

// IsSupportedRune melaporkan apakah rune tampil apa adanya di
// gambar (untuk test/dokumentasi perilaku sanitasi).
func IsSupportedRune(r rune) bool {
	return sanitize(string(r)) == string(r) && !unicode.IsSpace(r)
}
