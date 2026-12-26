package controllers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/junandia/jugoblog/internal/models"
)

func TestValidateFormAnswers(t *testing.T) {
	fields := []models.FormField{
		{Name: "nama", Label: "Nama", FieldType: "text", Required: true},
		{Name: "email", Label: "Email", FieldType: "email", Required: true},
		{Name: "paket", Label: "Paket", FieldType: "select", Required: true, Options: "Basic\nPro"},
		{Name: "situs", Label: "Situs", FieldType: "url"},
		{Name: "jumlah", Label: "Jumlah", FieldType: "number"},
		{Name: "setuju", Label: "Setuju syarat", FieldType: "checkbox", Required: true},
		{Name: "pesan", Label: "Pesan", FieldType: "textarea", Required: true},
	}
	ok, errs := validateFormAnswers(fields, map[string]string{
		"nama": "Budi", "email": "budi@example.com", "paket": "Pro",
		"situs": "https://example.com", "jumlah": "2,5", "setuju": "1",
		"pesan": "Halo",
	})
	if len(errs) != 0 {
		t.Fatalf("kiriman valid ditolak: %v", errs)
	}
	if len(ok) != len(fields) || ok[5].Value != "Ya" {
		t.Fatalf("jawaban tidak terurut/checkbox salah: %+v", ok)
	}

	_, errs = validateFormAnswers(fields, map[string]string{
		"nama": "", "email": "bukan-email", "paket": "Enterprise",
		"situs": "javascript:alert(1)", "jumlah": "banyak", "setuju": "",
		"pesan": strings.Repeat("x", 5001),
	})
	if len(errs) != 7 {
		t.Fatalf("harap 7 error validasi, dapat %d: %v", len(errs), errs)
	}
}

func TestSlugifyForm(t *testing.T) {
	cases := map[string]string{
		"Pendaftaran Kelas Baru!": "pendaftaran-kelas-baru",
		"  Halo   Dunia  ":        "halo-dunia",
		"Form #59 (uji)":          "form-59-uji",
		"":                        "",
	}
	for in, want := range cases {
		if got := slugifyForm(in); got != want {
			t.Errorf("slugifyForm(%q) = %q, mau %q", in, got, want)
		}
	}
	if formNameRe.MatchString("9nama") || !formNameRe.MatchString("nomor_wa2") {
		t.Error("formNameRe salah menilai nama field")
	}
}

func TestVerifyTurnstile(t *testing.T) {
	old := turnstileVerifyURL
	defer func() { turnstileVerifyURL = old }()
	if err := verifyTurnstile(context.Background(), "secret", "", ""); err == nil {
		t.Fatal("token kosong harus ditolak tanpa memanggil layanan")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.FormValue("secret") == "secret" && r.FormValue("response") == "token-ok" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false}`))
	}))
	defer srv.Close()
	turnstileVerifyURL = srv.URL
	if err := verifyTurnstile(context.Background(), "secret", "token-ok", ""); err != nil {
		t.Fatalf("token valid ditolak: %v", err)
	}
	if err := verifyTurnstile(context.Background(), "secret", "token-jelek", ""); err == nil {
		t.Fatal("token tidak valid harus ditolak")
	}
}
