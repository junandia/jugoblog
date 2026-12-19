package routes

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Temuan pentest L1 19 Des 2026: /uploads/ tidak boleh directory
// listing; hanya file biasa yang disajikan, traversal ditolak.
func TestUploadsHandlerTanpaListing(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "2026", "12"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "2026", "12", "foto.jpg"),
		[]byte("jpeg-palsu"), 0o644); err != nil {
		t.Fatal(err)
	}
	h := uploadsHandler(root)
	for path, want := range map[string]int{
		"/":                      http.StatusNotFound,
		"/2026/":                 http.StatusNotFound,
		"/2026/12/":              http.StatusNotFound,
		"/2026/12/foto.jpg":      http.StatusOK,
		"/2026/12/tidak-ada.jpg": http.StatusNotFound,
		"/../rahasia.txt":        http.StatusNotFound,
		"/2026/../../rahasia":    http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("GET %s status %d, mau %d", path, rec.Code, want)
		}
		if strings.Contains(rec.Body.String(), "foto.jpg</a>") {
			t.Errorf("GET %s membocorkan listing direktori", path)
		}
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/2026/12/foto.jpg", nil))
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Errorf("file upload harus ber-CSP sandbox, dapat %q", csp)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/2026/12/foto.jpg", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST uploads status %d, mau 405", rec.Code)
	}
}
