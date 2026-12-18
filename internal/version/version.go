// Package version menampung versi aplikasi JuGoBlog.
//
// Saat release, versi ditanam lewat ldflags:
//
//	go build -ldflags "-X github.com/junandia/jugoblog/internal/version.Version=0.2.0"
//
// Tanpa ldflags, versi dibaca dari file VERSION yang di-embed
// (disinkronkan dengan file VERSION di root repo).
package version

import (
	_ "embed"
	"strings"
)

// Version diisi ldflags saat build release; kosong berarti pakai file VERSION.
var Version string

//go:embed VERSION
var versionFile string

// Current mengembalikan versi aplikasi yang sedang berjalan, tanpa awalan v.
func Current() string {
	if v := strings.TrimSpace(Version); v != "" {
		return strings.TrimPrefix(v, "v")
	}
	if v := strings.TrimSpace(versionFile); v != "" {
		return strings.TrimPrefix(v, "v")
	}
	return "0.0.0"
}
