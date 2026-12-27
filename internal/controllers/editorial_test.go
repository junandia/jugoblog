package controllers

import (
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
)

// artikelSEOSehat artikel yang lolos checklist pra-terbit: frasa
// kunci di judul/slug/meta/awal, meta 120-160, ±800 kata, heading
// rapi + FAQ, featured image ber-alt, 2 internal link.
func artikelSEOSehat(status string) models.Post {
	sentence := "Langkah ini membantu pembaca memahami proses dengan aman dan cepat. "
	para := "<p>" + strings.Repeat(sentence, 5) + "</p>"
	var b strings.Builder
	b.WriteString("<p>Cara reset HP yang aman bisa dilakukan sendiri di rumah. " +
		strings.Repeat(sentence, 4) + "</p>")
	b.WriteString("<h2>Persiapan Sebelum Reset</h2>")
	for i := 0; i < 5; i++ {
		b.WriteString(para)
	}
	b.WriteString(`<p>Baca juga <a href="/cara-backup-data/">panduan backup data</a> dan ` +
		`<a href="/tips-android/">tips Android</a> kami. ` +
		`Sumber resmi ada di <a href="https://support.google.com/">pusat bantuan Google</a>.</p>`)
	b.WriteString(`<img src="/uploads/reset.jpg" alt="Ilustrasi cara reset HP">`)
	b.WriteString("<h2>Langkah Reset</h2><h3>Reset Lewat Pengaturan</h3>")
	for i := 0; i < 6; i++ {
		b.WriteString(para)
	}
	b.WriteString("<h2>FAQ</h2>")
	b.WriteString("<p>Apakah data hilang? Ya, jadi backup dulu sebelum reset.</p>")
	for i := 0; i < 4; i++ {
		b.WriteString(para)
	}
	return models.Post{
		Type: "post", Status: status,
		Title:           "Cara Reset HP yang Aman Tanpa Kehilangan Data",
		Slug:            "cara-reset-hp",
		MetaDescription: "Cara reset HP yang aman tanpa kehilangan data penting. Ikuti langkah persiapan, backup, dan reset pabrik berikut ini dengan mudah.",
		FocusKeyword:    "cara reset HP",
		ContentHTML:     b.String(),
		FeaturedImageID: 1, FeaturedImageURL: "/uploads/reset.jpg",
		FeaturedImageAlt: "Thumbnail cara reset HP",
	}
}

func TestNormalizeStatusForRoleWorkflow(t *testing.T) {
	author := models.User{Role: models.RoleAuthor}
	editor := models.User{Role: models.RoleEditor}
	admin := models.User{Role: models.RoleAdmin}
	cases := []struct {
		user      models.User
		requested string
		prev      string
		want      string
		ok        bool
	}{
		// Author: hanya draft/pending yang dihormati.
		{author, "draft", "", "draft", true},
		{author, "pending", "draft", "pending", true},
		{author, "approved", "pending", "draft", true},
		{author, "scheduled", "draft", "draft", true},
		{author, "published", "draft", "draft", true},
		{author, "ngawur", "draft", "draft", true},
		// Author tanpa status: pending dipertahankan, approved turun draft.
		{author, "", "pending", "pending", true},
		{author, "", "approved", "draft", true},
		{author, "", "published", "draft", true},
		// Editor/admin: semua status valid.
		{editor, "pending", "draft", "pending", true},
		{editor, "approved", "pending", "approved", true},
		{editor, "scheduled", "approved", "scheduled", true},
		{admin, "published", "approved", "published", true},
		{editor, "draft", "pending", "draft", true},
		{editor, "", "approved", "approved", true},
		{editor, "ngawur", "draft", "", false},
	}
	for _, tc := range cases {
		got, ok := normalizeStatusForRole(tc.user, tc.requested, tc.prev)
		if got != tc.want || ok != tc.ok {
			t.Errorf("role=%s requested=%q prev=%q = %q/%v, mau %q/%v",
				tc.user.Role, tc.requested, tc.prev, got, ok, tc.want, tc.ok)
		}
	}
}

func TestWorkflowAuditAction(t *testing.T) {
	cases := []struct {
		prev, target string
		manager      bool
		want         string
	}{
		{"draft", "pending", false, "post.submit_review"},
		{"draft", "pending", true, "post.submit_review"},
		{"pending", "approved", true, "post.approve"},
		{"pending", "draft", true, "post.request_revision"},
		{"approved", "draft", true, "post.request_revision"},
		{"pending", "draft", false, "post.withdraw_review"},
		{"approved", "scheduled", true, "post.schedule"},
		{"approved", "published", true, "post.publish"},
		{"draft", "published", true, "post.publish"},
		{"published", "published", true, ""},
		{"draft", "draft", false, ""},
		{"published", "draft", true, ""},
		{"", "pending", false, "post.submit_review"},
		{"", "draft", false, ""},
	}
	for _, tc := range cases {
		if got := workflowAuditAction(tc.prev, tc.target, tc.manager); got != tc.want {
			t.Errorf("%s -> %s manager=%v = %q, mau %q",
				tc.prev, tc.target, tc.manager, got, tc.want)
		}
	}
}

func TestGerbangPraTerbitSEO(t *testing.T) {
	app := &App{Cfg: config.Config{SiteURL: "https://junandia.my.id"}}
	// Artikel sehat lolos approve/jadwal/terbit.
	for _, status := range []string{"approved", "scheduled", "published"} {
		if err := app.checkPrePublishSEO("pending", artikelSEOSehat(status)); err != nil {
			t.Errorf("artikel sehat ke %s ditolak: %v", status, err)
		}
	}
	// Artikel seadanya ditolak, pesan menyebut item yang gagal.
	buruk := models.Post{Type: "post", Status: "approved",
		Title: "X", Slug: "x", ContentHTML: "<p>isi</p>"}
	err := app.checkPrePublishSEO("pending", buruk)
	if err == nil {
		t.Fatal("artikel buruk lolos gerbang approve")
	}
	for _, want := range []string{"checklist pra-terbit", "Frasa kunci", "Featured image"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("pesan gerbang tidak menyebut %q: %v", want, err)
		}
	}
	buruk.Status = "published"
	if err := app.checkPrePublishSEO("draft", buruk); err == nil {
		t.Error("artikel buruk lolos gerbang publish langsung")
	}
	// Draft/pending tidak digerbang (author boleh kirim review).
	buruk.Status = "pending"
	if err := app.checkPrePublishSEO("draft", buruk); err != nil {
		t.Errorf("kirim review ikut digerbang: %v", err)
	}
	// Sudah terbit tetap terbit: tidak diblokir retroaktif.
	buruk.Status = "published"
	if err := app.checkPrePublishSEO("published", buruk); err != nil {
		t.Errorf("edit artikel terbit diblokir retroaktif: %v", err)
	}
	// Halaman statis dikecualikan dari standar SEO artikel.
	buruk.Type = "page"
	if err := app.checkPrePublishSEO("draft", buruk); err != nil {
		t.Errorf("halaman ikut digerbang SEO artikel: %v", err)
	}
	// Hanya cek "warn" (tanpa FAQ/tautan keluar) tetap lolos.
	warnSaja := artikelSEOSehat("approved")
	warnSaja.ContentHTML = strings.Replace(warnSaja.ContentHTML,
		"<h2>FAQ</h2>", "<h2>Penutup</h2>", 1)
	warnSaja.ContentHTML = strings.Replace(warnSaja.ContentHTML,
		`Sumber resmi ada di <a href="https://support.google.com/">pusat bantuan Google</a>.`, "", 1)
	if err := app.checkPrePublishSEO("pending", warnSaja); err != nil {
		t.Errorf("artikel hanya warn ditolak: %v", err)
	}
}

func TestReviewersHanyaEditorAdminAktif(t *testing.T) {
	users := []models.User{
		{ID: 1, Role: models.RoleAdmin, IsActive: true},
		{ID: 2, Role: models.RoleEditor, IsActive: true},
		{ID: 3, Role: models.RoleAuthor, IsActive: true},
		{ID: 4, Role: models.RoleEditor, IsActive: false},
	}
	got := reviewers(users)
	if len(got) != 2 || got[0].ID != 1 || got[1].ID != 2 {
		t.Errorf("reviewers = %+v, mau admin+editor aktif saja", got)
	}
}
