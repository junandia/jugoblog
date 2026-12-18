package controllers

import (
	"html"
	"regexp"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/models"
)

// Daftar Isi (TOC) otomatis dari heading h2/h3 konten artikel.
// Murni pemrosesan string server-side + CSS (scroll-behavior smooth
// dan scroll-margin-top di app.css), tanpa JavaScript.

// tocEntry satu baris daftar isi.
type tocEntry struct {
	Level int    // 2 atau 3
	ID    string // anchor tujuan (#id)
	Text  string // teks heading bersih (template yang meng-escape)
}

var (
	headingRe   = regexp.MustCompile(`(?is)<h([23])(\s[^>]*)?>(.*?)</h[23]\s*>`)
	headingIDRe = regexp.MustCompile(`(?i)\bid\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s>]+))`)
	innerTagRe  = regexp.MustCompile(`(?s)<[^>]*>`)
)

// minTOCHeadings jumlah heading minimum agar kotak Daftar Isi tampil.
const minTOCHeadings = 3

// processTOC memberi anchor id unik ke tiap h2/h3 (id existing
// dihormati; yang kosong dibuat dari slug teks heading, duplikat
// diberi akhiran -2, -3, dst) dan mengembalikan HTML terproses
// beserta daftar entri TOC. Inner HTML heading (tag inline seperti
// <em>/<code>) dipertahankan apa adanya; teks TOC dibersihkan dari
// tag dan entitas. Konten tanpa heading dikembalikan utuh.
func processTOC(content string) (string, []tocEntry) {
	var entries []tocEntry
	used := map[string]bool{}
	out := headingRe.ReplaceAllStringFunc(content, func(m string) string {
		sub := headingRe.FindStringSubmatch(m)
		level, _ := strconv.Atoi(sub[1])
		attrs, inner := sub[2], sub[3]
		text := strings.Join(strings.Fields(
			html.UnescapeString(innerTagRe.ReplaceAllString(inner, " "))), " ")

		id := ""
		if im := headingIDRe.FindStringSubmatch(attrs); im != nil {
			id = im[1] + im[2] + im[3] // salah satu grup terisi
		}
		if id == "" || used[id] {
			base := models.Slugify(text)
			if base == "" {
				base = "bagian"
			}
			id = base
			for n := 2; used[id]; n++ {
				id = base + "-" + strconv.Itoa(n)
			}
			if headingIDRe.MatchString(attrs) {
				// Id existing duplikat: ganti nilainya demi keunikan.
				attrs = headingIDRe.ReplaceAllString(attrs, `id="`+id+`"`)
			} else {
				attrs = ` id="` + id + `"` + attrs
			}
		}
		used[id] = true
		entries = append(entries, tocEntry{Level: level, ID: id, Text: text})
		return "<h" + sub[1] + attrs + ">" + inner + "</h" + sub[1] + ">"
	})
	return out, entries
}
