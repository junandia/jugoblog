package controllers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/models"
)

// Kartu #64: form profil menolak tautan non-https, menerima https,
// dan view publik tidak membawa email/username/hash.
func TestParseAuthorProfileFormValidasi(t *testing.T) {
	form := url.Values{
		"bio": {"Penulis tutorial."}, "bio_en": {"Tutorial writer."},
		"expertise": {"Android, PHP"}, "website_url": {"http://contoh.com"},
		"avatar_media_id": {"7"},
	}
	req := httptest.NewRequest(http.MethodPost, "/admin/profile", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if err := req.ParseForm(); err != nil {
		t.Fatal(err)
	}
	if _, msg := parseAuthorProfileForm(req, models.User{}); !strings.Contains(msg, "https") {
		t.Fatalf("tautan http harus ditolak https, msg=%q", msg)
	}

	form.Set("website_url", "https://contoh.com")
	form.Set("github_url", "https://github.com/junandia")
	req = httptest.NewRequest(http.MethodPost, "/admin/profile", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	_ = req.ParseForm()
	u, msg := parseAuthorProfileForm(req, models.User{})
	if msg != "" {
		t.Fatalf("form valid ditolak: %q", msg)
	}
	if u.AvatarMediaID != 7 || u.BioEN != "Tutorial writer." || u.GitHubURL == "" {
		t.Fatalf("hasil parse = %+v", u)
	}

	form.Set("avatar_media_id", "bukan-angka")
	req = httptest.NewRequest(http.MethodPost, "/admin/profile", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	_ = req.ParseForm()
	if _, msg := parseAuthorProfileForm(req, models.User{}); msg == "" {
		t.Fatal("avatar_media_id bukan angka harus ditolak")
	}
}

func TestBuildAuthorProfileTanpaEmail(t *testing.T) {
	u := models.User{DisplayName: "Penulis", Slug: "penulis",
		Email: "rahasia@contoh.test", Username: "penulis-login",
		PasswordHash: "hash-rahasia", Bio: "Bio ID.", BioEN: "Bio EN.",
		Expertise: "Android", WebsiteURL: "https://contoh.com"}
	view := buildAuthorProfile(u, "en")
	if view.User.Email != "" || view.User.Username != "" || view.User.PasswordHash != "" {
		t.Fatalf("view publik bocor kredensial: %+v", view.User)
	}
	if view.Bio != "Bio EN." || view.URL != "/en/author/penulis/" {
		t.Fatalf("view en = %+v", view)
	}
	if len(view.Social) != 1 || view.Social[0].Label != "Website" {
		t.Fatalf("social = %+v", view.Social)
	}
}

// Schema Person kartu #64: sameAs/image/description/knowsAbout
// hanya dari profil nyata; profil kosong tidak mengarang sameAs.
func TestAuthorJSONLDPersonSameAs(t *testing.T) {
	app := ldTestApp(false)
	author := models.User{DisplayName: "Penulis", Slug: "penulis",
		Email: "rahasia@contoh.test", Bio: "Bio penulis.",
		AvatarURL: "/uploads/avatar.jpg", Expertise: "Android, PHP",
		WebsiteURL: "https://contoh.com", GitHubURL: "https://github.com/junandia",
		LinkedInURL: "http://linkedin.com/in/x"}
	objs := parseLD(t, app.authorJSONLD(author,
		"https://contoh.test/author/penulis/", "Bio penulis.", "id"))
	page := ldByType(objs, "ProfilePage")
	if page == nil {
		t.Fatalf("ProfilePage tidak ada: %v", objs)
	}
	person, _ := page["mainEntity"].(map[string]any)
	if person == nil || person["@type"] != "Person" {
		t.Fatalf("mainEntity bukan Person: %v", page["mainEntity"])
	}
	if person["image"] != "https://contoh.test/uploads/avatar.jpg" ||
		person["description"] != "Bio penulis." {
		t.Fatalf("person image/description = %v", person)
	}
	sameAs, _ := person["sameAs"].([]any)
	if len(sameAs) != 2 {
		t.Fatalf("sameAs = %v, mau 2 tautan https valid saja", person["sameAs"])
	}
	for _, raw := range sameAs {
		if strings.Contains(raw.(string), "linkedin") {
			t.Fatalf("sameAs memuat tautan http tidak valid: %v", sameAs)
		}
	}
	if knows, _ := person["knowsAbout"].([]any); len(knows) != 2 {
		t.Fatalf("knowsAbout = %v, mau 2", person["knowsAbout"])
	}
	raw := ""
	for _, s := range app.authorJSONLD(author, "https://contoh.test/author/penulis/", "", "id") {
		raw += string(s)
	}
	if strings.Contains(raw, "rahasia@contoh.test") {
		t.Fatal("email author bocor ke JSON-LD")
	}

	empty := models.User{DisplayName: "Kosong", Slug: "kosong"}
	objs = parseLD(t, app.authorJSONLD(empty, "https://contoh.test/en/author/kosong/", "", "en"))
	person, _ = ldByType(objs, "ProfilePage")["mainEntity"].(map[string]any)
	if _, ok := person["sameAs"]; ok {
		t.Fatalf("profil kosong tidak boleh punya sameAs karangan: %v", person)
	}
	if person["url"] != "https://contoh.test/en/author/kosong/" {
		t.Fatalf("person url en = %v", person["url"])
	}
}
