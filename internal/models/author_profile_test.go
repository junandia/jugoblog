package models

import "testing"

// Kartu #64: validasi URL profil https, bio/keahlian dwibahasa
// dengan fallback, dan sameAs hanya dari tautan valid terisi.
func TestValidProfileURL(t *testing.T) {
	valid := []string{
		"https://contoh.com/nama",
		"https://www.linkedin.com/in/nama",
		"https://github.com/junandia",
	}
	for _, raw := range valid {
		if !ValidProfileURL(raw) {
			t.Errorf("ValidProfileURL(%q) = false, mau true", raw)
		}
	}
	invalid := []string{
		"", "http://contoh.com/nama", "javascript:alert(1)",
		"//contoh.com/nama", "https://localhost/nama",
		"https://user:pass@contoh.com/", "https://contoh .com/",
		"contoh.com/nama", "https://.contoh.com/",
	}
	for _, raw := range invalid {
		if ValidProfileURL(raw) {
			t.Errorf("ValidProfileURL(%q) = true, mau false", raw)
		}
	}
}

func TestAuthorProfileBioExpertiseFallback(t *testing.T) {
	u := User{Bio: "Bio Indonesia.", Expertise: "Android, Keamanan akun, android, , PHP"}
	if got := u.BioFor("en"); got != "Bio Indonesia." {
		t.Errorf("BioFor(en) fallback = %q", got)
	}
	if got := u.ExpertiseFor("en"); len(got) != 3 || got[0] != "Android" || got[2] != "PHP" {
		t.Errorf("ExpertiseFor(en) fallback = %v, mau 3 topik dedupe", got)
	}
	u.BioEN = "English bio."
	u.ExpertiseEN = "Android tutorials; Account security"
	if got := u.BioFor("en"); got != "English bio." {
		t.Errorf("BioFor(en) = %q", got)
	}
	if got := u.BioFor("id"); got != "Bio Indonesia." {
		t.Errorf("BioFor(id) = %q", got)
	}
	if got := u.ExpertiseFor("en"); len(got) != 2 {
		t.Errorf("ExpertiseFor(en) = %v, mau 2", got)
	}
	empty := User{}
	if empty.BioFor("id") != "" || len(empty.ExpertiseFor("en")) != 0 {
		t.Error("profil kosong harus tetap kosong (fallback rapi)")
	}
}

func TestAuthorProfileSocialLinksSameAs(t *testing.T) {
	u := User{
		WebsiteURL:   "https://contoh.com",
		LinkedInURL:  "http://linkedin.com/in/x", // http: dibuang
		GitHubURL:    "https://github.com/junandia",
		InstagramURL: "https://contoh.com",  // duplikat website: dedupe
		XURL:         "javascript:alert(1)", // dibuang
	}
	links := u.SocialLinks()
	if len(links) != 2 || links[0].Label != "Website" || links[1].Label != "GitHub" {
		t.Fatalf("SocialLinks = %+v, mau Website+GitHub saja", links)
	}
	sameAs := u.SameAsURLs()
	if len(sameAs) != 2 || sameAs[1] != "https://github.com/junandia" {
		t.Fatalf("SameAsURLs = %v", sameAs)
	}
	if got := (User{}).SameAsURLs(); got != nil {
		t.Errorf("sameAs profil kosong = %v, mau nil (tidak dikarang)", got)
	}
}
