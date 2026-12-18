package controllers

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/config"
	"github.com/junandia/jugoblog/internal/models"
	"github.com/junandia/jugoblog/internal/views"
)

func TestValidasiFormInstaller(t *testing.T) {
	bad := &wizardState{DBHost: "host;DROP", DBPort: "3306", DBName: "db", DBUser: "u"}
	if validateDBForm(bad) == "" {
		t.Fatal("host berbahaya harus ditolak")
	}
	bad = &wizardState{DBHost: "127.0.0.1", DBPort: "99999", DBName: "db", DBUser: "u"}
	if validateDBForm(bad) == "" {
		t.Fatal("port di luar rentang harus ditolak")
	}
	bad = &wizardState{DBHost: "127.0.0.1", DBPort: "3306", DBName: "db`;DROP TABLE users;--", DBUser: "u"}
	if validateDBForm(bad) == "" {
		t.Fatal("nama database injeksi harus ditolak")
	}
	good := &wizardState{DBHost: "db-container", DBPort: "3306", DBName: "jugoblog_2", DBUser: "jugo.user-1"}
	if msg := validateDBForm(good); msg != "" {
		t.Fatalf("form valid ditolak: %s", msg)
	}
	site := &wizardState{SiteTitle: "Blog", SiteURL: "ftp://x", Timezone: "Asia/Jakarta", Language: "id"}
	if validateSiteForm(site) == "" {
		t.Fatal("URL non-http harus ditolak")
	}
	site.SiteURL = "https://contoh.com"
	site.Timezone = "Bukan/Zona"
	if validateSiteForm(site) == "" {
		t.Fatal("timezone ngawur harus ditolak")
	}
	admin := &wizardState{Username: "Admin!", Email: "a@b.co", Display: "A", Password: "password-kuat-123"}
	if validateAdminForm(admin, admin.Password) == "" {
		t.Fatal("username tidak valid harus ditolak")
	}
	admin.Username = "nenden"
	admin.Password = "pendek"
	if validateAdminForm(admin, "pendek") == "" {
		t.Fatal("password pendek harus ditolak")
	}
	admin.Password = "Password-Kuat-123!"
	if msg := validateAdminForm(admin, "beda"); msg == "" {
		t.Fatal("konfirmasi beda harus ditolak")
	}
	if msg := validateAdminForm(admin, admin.Password); msg != "" {
		t.Fatalf("admin valid ditolak: %s", msg)
	}
	if passwordStrength("abc") >= passwordStrength("Password-Kuat-123!") {
		t.Fatal("skor kekuatan password tidak masuk akal")
	}
}

func testApp(t *testing.T, installed bool) *App {
	t.Helper()
	v, err := views.New()
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{SiteTitle: "Tes", SiteURL: "http://localhost", UploadDir: t.TempDir(), DataDir: t.TempDir()}
	cfg.ConfigFile = cfg.DataDir + "/config.env"
	app := NewApp(v, models.NewStore(nil), cfg)
	app.SetInstalled(installed)
	return app
}

func TestInstallerTerkunciSetelahTerinstall(t *testing.T) {
	app := testApp(t, true)
	rec := httptest.NewRecorder()
	app.InstallForm(rec, httptest.NewRequest("GET", "/install/", nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/" {
		t.Fatalf("GET /install/ terinstall = %d %q, mau redirect /", rec.Code, rec.Header().Get("Location"))
	}
	form := url.Values{"action": {"install"}}
	req := httptest.NewRequest("POST", "/install/", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec = httptest.NewRecorder()
	app.InstallPost(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("POST install ulang = %d, mau 403", rec.Code)
	}
}

func TestWizardLangkahSatuTampil(t *testing.T) {
	app := testApp(t, false)
	rec := httptest.NewRecorder()
	app.InstallForm(rec, httptest.NewRequest("GET", "/install/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /install/ = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"Selamat Datang", "Cek Kebutuhan", "Mulai Instalasi"} {
		if !strings.Contains(body, want) {
			t.Fatalf("wizard tidak memuat %q", want)
		}
	}
}

func TestFriendlyDBErrorTidakBocor(t *testing.T) {
	msg := friendlyDBError(errString("Error 1045: Access denied for user 'x'@'%' (using password: YES)"))
	if strings.Contains(msg, "1045") || !strings.Contains(msg, "password") {
		t.Fatalf("pesan error tidak ramah: %q", msg)
	}
}

type errString string

func (e errString) Error() string { return string(e) }
