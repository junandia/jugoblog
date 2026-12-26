package controllers

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/junandia/jugoblog/internal/imaging"
	"github.com/junandia/jugoblog/internal/models"
)

// derivativeResult hasil menulis turunan satu media ke disk
// (kartu #58): WebP utama, thumbnail, varian responsif.
type derivativeResult struct {
	WebPPath  string
	ThumbPath string
	Variants  []models.MediaVariant
	// MainSize ukuran WebP utama (yang dimuat hero/featured),
	// CardSize ukuran varian 640 (yang dimuat kartu; 0 bila
	// tidak ada) — bahan laporan penghematan regenerasi.
	MainSize int64
	CardSize int64
}

// writeFileAtomic menulis file lewat temp + rename di folder
// yang sama: pembaca tidak pernah melihat file setengah jadi,
// dan regenerasi yang gagal di tengah tidak merusak turunan lama.
func writeFileAtomic(absPath string, data []byte) error {
	tmp := absPath + ".tmp-" + randomHex(4)
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, absPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// writeDerivatives menulis turunan hasil imaging.Proses ke
// absDir dengan nama turunan dari base (tanpa ekstensi):
// <base>.webp, <base>-thumb.webp, <base>-320w.webp dst.
// Original tidak disentuh. Kegagalan tulis satu file dicatat di
// log dan file itu dilewati (frontend fallback), bukan fatal.
func (a *App) writeDerivatives(absDir, relDir, base, mime, origURL string, origSize int64, hasil imaging.Hasil) derivativeResult {
	res := derivativeResult{}
	urlOf := func(name string) string {
		return "/uploads/" + filepath.ToSlash(filepath.Join(relDir, name))
	}
	if mime == "image/webp" {
		res.WebPPath = origURL // original sudah WebP
		res.MainSize = origSize
	} else if len(hasil.WebP) > 0 {
		name := base + ".webp"
		if err := writeFileAtomic(filepath.Join(absDir, name), hasil.WebP); err == nil {
			res.WebPPath = urlOf(name)
			res.MainSize = int64(len(hasil.WebP))
		} else {
			log.Printf("turunan %s: tulis webp gagal: %v", base, err)
		}
	}
	if len(hasil.Thumb) > 0 {
		name := base + "-thumb.webp"
		if err := writeFileAtomic(filepath.Join(absDir, name), hasil.Thumb); err == nil {
			res.ThumbPath = urlOf(name)
		} else {
			log.Printf("turunan %s: tulis thumb gagal: %v", base, err)
		}
	}
	for _, v := range hasil.Variants {
		name := fmt.Sprintf("%s-%dw.webp", base, v.Width)
		if err := writeFileAtomic(filepath.Join(absDir, name), v.Data); err != nil {
			log.Printf("turunan %s: tulis varian %d gagal: %v", base, v.Width, err)
			continue
		}
		res.Variants = append(res.Variants, models.MediaVariant{
			Width: v.Width, Height: v.Height, Path: urlOf(name),
			Size: int64(len(v.Data)), Format: v.Format,
		})
		if v.Width == 640 {
			res.CardSize = int64(len(v.Data))
		}
	}
	return res
}

// Tipe laporan regenerasi ada di models (MediaRegenReport)
// supaya template admin media bisa diuji dari package views.
type regenItem = models.MediaRegenItem
type regenReport = models.MediaRegenReport

// regenerateOne membuat ulang turunan satu media lama dari file
// originalnya. Aman & idempoten: original hanya dibaca, turunan
// ditulis atomik dengan nama yang sama, baris varian diganti
// dalam transaksi. Media eksternal (impor WordPress) dan yang
// filenya hilang dilewati dengan alasan, bukan error fatal.
func (a *App) regenerateOne(ctx context.Context, m models.Media) regenItem {
	item := regenItem{MediaID: m.ID, FileName: m.FileName, OriginalSize: m.FileSize}
	if !strings.HasPrefix(m.FilePath, "/uploads/") {
		item.Skipped = "media eksternal (impor), file tidak ada di server ini"
		return item
	}
	rel := strings.TrimPrefix(m.FilePath, "/uploads/")
	abs := filepath.Join(a.Cfg.UploadDir, filepath.FromSlash(rel))
	root := filepath.Clean(a.Cfg.UploadDir)
	if abs != root && !strings.HasPrefix(abs, root+string(os.PathSeparator)) {
		item.Skipped = "path di luar folder upload"
		return item
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		item.Skipped = "file original tidak ditemukan di disk"
		return item
	}
	item.OriginalSize = int64(len(data))
	mime := http.DetectContentType(data)
	if _, ok := allowedImageTypes[mime]; !ok {
		if len(data) > 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
			mime = "image/webp"
		} else {
			item.Skipped = "tipe file tidak didukung (" + mime + ")"
			return item
		}
	}
	hasil := imaging.Proses(data, mime)
	if hasil.Catatan != "" && len(hasil.Variants) == 0 && len(hasil.WebP) == 0 && len(hasil.Thumb) == 0 {
		item.Skipped = hasil.Catatan
		return item
	}
	relDir := filepath.Dir(rel)
	base := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
	deriv := a.writeDerivatives(filepath.Dir(abs), relDir, base, mime,
		m.FilePath, int64(len(data)), hasil)
	if deriv.WebPPath == "" && len(deriv.Variants) == 0 {
		item.Skipped = "turunan gagal ditulis"
		return item
	}
	if err := a.Store.UpdateMediaDerivatives(ctx, m.ID, deriv.WebPPath,
		deriv.ThumbPath, hasil.Width, hasil.Height, deriv.Variants); err != nil {
		item.Skipped = "gagal simpan metadata: " + err.Error()
		return item
	}
	item.MainSize = deriv.MainSize
	item.CardSize = deriv.CardSize
	item.VariantCount = len(deriv.Variants)
	return item
}

// RegenerateMedia regenerasi turunan semua media yang boleh
// diakses user (admin/editor: semua; author: miliknya saja),
// maks 200 media per klik, lalu tampilkan laporan penghematan.
// POST + CSRF lewat middleware admin.
func (a *App) RegenerateMedia(w http.ResponseWriter, r *http.Request) {
	user, _ := a.currentUser(r)
	media, err := a.Store.ListMedia(r.Context(), 200)
	if err != nil {
		a.serverError(w, "regenerasi media", err)
		return
	}
	report := regenReport{}
	for _, m := range media {
		if !canAccessMedia(user, m) {
			continue
		}
		item := a.regenerateOne(r.Context(), m)
		report.Items = append(report.Items, item)
		if item.Skipped != "" {
			report.Skipped++
			continue
		}
		report.Processed++
		report.OriginalBytes += item.OriginalSize
		report.MainBytes += item.MainSize
		if item.CardSize > 0 {
			report.CardBytes += item.CardSize
			report.CardOriginal += item.OriginalSize
		}
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "media.regenerate", "media", 0, "regenerasi varian",
		fmt.Sprintf("%d diproses, %d dilewati, hemat %.1f%%",
			report.Processed, report.Skipped, report.SavedPct()))
	a.renderMediaLibrary(w, r, &report, "")
}

// RegenerateOneMedia regenerasi satu media dari tombol per item.
func (a *App) RegenerateOneMedia(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	media, err := a.Store.GetMedia(r.Context(), id)
	if err != nil {
		a.NotFound(w, r)
		return
	}
	if user, ok := a.currentUser(r); !ok || !canAccessMedia(user, media) {
		forbid(w)
		return
	}
	item := a.regenerateOne(r.Context(), media)
	report := regenReport{Items: []regenItem{item}}
	if item.Skipped != "" {
		report.Skipped = 1
	} else {
		report.Processed = 1
		report.OriginalBytes = item.OriginalSize
		report.MainBytes = item.MainSize
		if item.CardSize > 0 {
			report.CardBytes = item.CardSize
			report.CardOriginal = item.OriginalSize
		}
	}
	a.InvalidatePageCache()
	a.auditCurrent(r, "media.regenerate", "media", id, media.FileName,
		fmt.Sprintf("varian %d, hemat %.1f%%", item.VariantCount, item.SavedPct()))
	a.renderMediaLibrary(w, r, &report, "")
}
