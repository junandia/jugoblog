package upgrade

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssetNamePlatform(t *testing.T) {
	cases := []struct {
		goos, goarch, want string
		ok                 bool
	}{
		{"linux", "amd64", "jugoblog-linux-amd64", true},
		{"windows", "amd64", "jugoblog-windows-amd64.exe", true},
		{"linux", "arm64", "", false},
		{"darwin", "arm64", "", false},
		{"windows", "386", "", false},
	}
	for _, c := range cases {
		got, ok := AssetName(c.goos, c.goarch)
		if got != c.want || ok != c.ok {
			t.Errorf("AssetName(%s,%s)=%q,%v mau %q,%v", c.goos, c.goarch, got, ok, c.want, c.ok)
		}
	}
}

func TestParseChecksums(t *testing.T) {
	h1 := strings.Repeat("a", 64)
	h2 := strings.Repeat("B", 64)
	text := h1 + "  jugoblog-linux-amd64\n" +
		h2 + " *jugoblog-windows-amd64.exe\n" +
		"# komentar\n\nbaris-rusak\n" +
		strings.Repeat("c", 64) + "  dist/checksums.txt\n"
	got := ParseChecksums(text)
	if got["jugoblog-linux-amd64"] != h1 {
		t.Errorf("linux: %q", got["jugoblog-linux-amd64"])
	}
	if got["jugoblog-windows-amd64.exe"] != strings.ToLower(h2) {
		t.Errorf("windows: %q", got["jugoblog-windows-amd64.exe"])
	}
	if got["checksums.txt"] == "" {
		t.Error("basename path tidak diambil")
	}
	if len(got) != 3 {
		t.Errorf("jumlah entri %d mau 3: %v", len(got), got)
	}
}

func TestValidateAssetURLProduksi(t *testing.T) {
	repo := "junandia/jugoblog"
	good := "https://github.com/junandia/jugoblog/releases/download/v0.2.0/jugoblog-linux-amd64"
	for _, api := range []string{"", "https://api.github.com", "https://api.github.com/"} {
		if err := ValidateAssetURL(good, repo, api); err != nil {
			t.Errorf("api %q: URL resmi ditolak: %v", api, err)
		}
	}
	bad := []string{
		"http://github.com/junandia/jugoblog/releases/download/v0.2.0/jugoblog-linux-amd64",    // bukan https
		"https://evil.example/junandia/jugoblog/releases/download/v0.2.0/jugoblog-linux-amd64", // host lain
		"https://github.com/oranglain/jugoblog/releases/download/v0.2.0/jugoblog-linux-amd64",  // repo lain
		"https://github.com/junandia/jugoblog/releases/v0.2.0",                                 // bukan download
		"https://api.github.com/repos/junandia/jugoblog/releases/assets/1",                     // API asset URL
	}
	for _, u := range bad {
		if err := ValidateAssetURL(u, repo, ""); err == nil {
			t.Errorf("URL %q seharusnya ditolak", u)
		}
	}
}

func TestValidateAssetURLMock(t *testing.T) {
	repo := "junandia/jugoblog"
	api := "http://mock:9000"
	good := "http://mock:9000/junandia/jugoblog/releases/download/v0.2.0/jugoblog-linux-amd64"
	if err := ValidateAssetURL(good, repo, api); err != nil {
		t.Errorf("URL mock ditolak: %v", err)
	}
	// Host lain tetap ditolak walau API dioverride.
	if err := ValidateAssetURL("http://evil:9000/junandia/jugoblog/releases/download/v0.2.0/x", repo, api); err == nil {
		t.Error("host di luar mock seharusnya ditolak")
	}
	// Path repo lain tetap ditolak.
	if err := ValidateAssetURL("http://mock:9000/lain/repo/releases/download/v0.2.0/x", repo, api); err == nil {
		t.Error("path repo lain seharusnya ditolak")
	}
	// Redirect mock keluar host ditolak; redirect GitHub ke
	// githubusercontent diterima, ke host lain ditolak.
	if err := validateRedirectURL("http://evil/x", repo, api); err == nil {
		t.Error("redirect mock keluar host seharusnya ditolak")
	}
	if err := validateRedirectURL("https://objects.githubusercontent.com/github-production-release-asset/x", repo, ""); err != nil {
		t.Errorf("redirect githubusercontent ditolak: %v", err)
	}
	if err := validateRedirectURL("https://evil.example/x", repo, ""); err == nil {
		t.Error("redirect produksi ke host lain seharusnya ditolak")
	}
}

func TestPendingRoundTrip(t *testing.T) {
	dir := t.TempDir()
	if _, ok, err := ReadPending(dir); ok || err != nil {
		t.Fatalf("pending kosong: ok=%v err=%v", ok, err)
	}
	p := Pending{FromVersion: "0.1.0", ToVersion: "0.2.0",
		BackupBinary: filepath.Join(dir, "backups", "jugoblog-0.1.0"),
		Username:     "admin", StartedAt: time.Now().UTC().Truncate(time.Second), Attempts: 1}
	if err := WritePending(dir, p); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(PendingPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("izin penanda %v mau 600", info.Mode().Perm())
	}
	got, ok, err := ReadPending(dir)
	if err != nil || !ok {
		t.Fatalf("baca pending: ok=%v err=%v", ok, err)
	}
	if got.FromVersion != "0.1.0" || got.ToVersion != "0.2.0" || got.Attempts != 1 || got.Username != "admin" {
		t.Errorf("pending salah: %+v", got)
	}
	if err := RemovePending(dir); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ReadPending(dir); ok {
		t.Error("pending masih ada setelah dihapus")
	}
}

func TestReplaceDanRestoreBinary(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "jugoblog")
	if err := os.WriteFile(exe, []byte("binary-lama"), 0o755); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "backup-lama")
	if err := CopyFile(exe, backup, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := ReplaceBinary(exe, []byte("binary-baru")); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(exe)
	if string(raw) != "binary-baru" {
		t.Errorf("isi setelah replace: %q", raw)
	}
	info, _ := os.Stat(exe)
	if info.Mode().Perm()&0o100 == 0 {
		t.Error("binary baru tidak executable")
	}
	if err := RestoreBinary(exe, backup); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(exe)
	if string(raw) != "binary-lama" {
		t.Errorf("isi setelah restore: %q", raw)
	}
	// Tidak ada file temp tertinggal.
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".jugoblog-new-") {
			t.Errorf("temp tertinggal: %s", e.Name())
		}
	}
}

func TestResultRoundTrip(t *testing.T) {
	dir := t.TempDir()
	r := Result{Action: "system.upgrade_rollback", FromVersion: "0.2.0",
		ToVersion: "0.3.0", Username: "admin", Reason: "health gagal", At: time.Now().UTC()}
	if err := WriteResult(dir, r); err != nil {
		t.Fatal(err)
	}
	got, ok, err := ReadResult(dir)
	if err != nil || !ok || got.Action != r.Action || got.Reason != r.Reason {
		t.Errorf("result salah: %+v ok=%v err=%v", got, ok, err)
	}
	if err := RemoveResult(dir); err != nil {
		t.Fatal(err)
	}
}
