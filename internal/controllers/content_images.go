package controllers

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

// Pengayaan gambar isi artikel (kartu #58): <img> yang src-nya
// menunjuk media library lokal diberi srcset/sizes/width/height
// + loading lazy, supaya browser memilih varian sekecil kebutuhan
// dan layout tidak melompat (anti-CLS). Gambar eksternal, yang
// sudah punya srcset, atau yang tidak dikenal dibiarkan apa
// adanya. Atribut hasil pengayaan lolos sanitasi render
// (htmlsanitize mengizinkan srcset/sizes/width/height/loading).

var imgTagRe = regexp.MustCompile(`(?is)<img\b[^>]*>`)
var imgAttrRe = regexp.MustCompile(`(?is)\b(src|srcset|width|height|loading)\s*=\s*("[^"]*"|'[^']*')`)

// contentImageSizes lebar tampil gambar isi: kolom utama maks
// ~800px di desktop, selebar layar di mobile.
const contentImageSizes = "(max-width: 980px) 100vw, 800px"

// enrichContentImages memperkaya <img> isi artikel dari media
// library. Kegagalan lookup tidak fatal: isi dikembalikan utuh.
func (a *App) enrichContentImages(ctx context.Context, content string) string {
	if !strings.Contains(content, "<img") || a.Store.DB == nil {
		return content
	}
	var paths []string
	for _, tag := range imgTagRe.FindAllString(content, -1) {
		if src := contentImgAttr(tag, "src"); src != "" {
			if p := uploadPathOf(src); p != "" {
				paths = append(paths, p)
			}
		}
	}
	if len(paths) == 0 {
		return content
	}
	byPath, err := a.Store.MediaByPaths(ctx, paths)
	if err != nil || len(byPath) == 0 {
		return content
	}
	return imgTagRe.ReplaceAllStringFunc(content, func(tag string) string {
		if contentImgAttr(tag, "srcset") != "" {
			return tag // sudah responsif, jangan ditimpa
		}
		media, ok := byPath[uploadPathOf(contentImgAttr(tag, "src"))]
		if !ok {
			return tag
		}
		srcset := media.Srcset()
		if srcset == "" && media.Width <= 0 {
			return tag
		}
		var add strings.Builder
		if srcset != "" {
			fmt.Fprintf(&add, ` srcset="%s" sizes="%s"`,
				html.EscapeString(srcset), contentImageSizes)
		}
		if contentImgAttr(tag, "width") == "" && media.Width > 0 {
			fmt.Fprintf(&add, ` width="%d"`, media.Width)
		}
		if contentImgAttr(tag, "height") == "" && media.Height > 0 {
			fmt.Fprintf(&add, ` height="%d"`, media.Height)
		}
		if contentImgAttr(tag, "loading") == "" {
			add.WriteString(` loading="lazy" decoding="async"`)
		}
		if strings.HasSuffix(tag, "/>") {
			return strings.TrimSuffix(tag, "/>") + add.String() + " />"
		}
		return strings.TrimSuffix(tag, ">") + add.String() + ">"
	})
}

// imgAttr mengambil nilai satu atribut <img> (tanpa kutip).
func contentImgAttr(tag, name string) string {
	for _, m := range imgAttrRe.FindAllStringSubmatch(tag, -1) {
		if strings.EqualFold(m[1], name) {
			return html.UnescapeString(strings.Trim(m[2], `"'`))
		}
	}
	return ""
}

// uploadPathOf menormalkan src gambar ke path /uploads/... lokal
// (relatif atau absolut satu host), "" untuk eksternal/data URI.
func uploadPathOf(src string) string {
	src = strings.TrimSpace(src)
	if src == "" || strings.HasPrefix(src, "data:") {
		return ""
	}
	if u, err := url.Parse(src); err == nil && u.Path != "" {
		src = u.Path
	}
	if strings.HasPrefix(src, "/uploads/") {
		return src
	}
	return ""
}
