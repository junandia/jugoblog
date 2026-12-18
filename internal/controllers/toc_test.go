package controllers

import (
	"strings"
	"testing"
)

func TestProcessTOCAnchorUnikDanIdExisting(t *testing.T) {
	content := `<p>pembuka</p>
<h2>Pengenalan Dasar</h2><p>isi</p>
<h3 class="sub">Langkah <em>Pertama</em></h3><p>isi</p>
<h2 id="sudah-ada">Bagian Khusus</h2><p>isi</p>
<h2>Pengenalan Dasar</h2><p>isi</p>
<h2>Pengenalan Dasar</h2>`
	out, entries := processTOC(content)
	if len(entries) != 5 {
		t.Fatalf("entries=%d, mau 5", len(entries))
	}
	wantIDs := []string{"pengenalan-dasar", "langkah-pertama", "sudah-ada",
		"pengenalan-dasar-2", "pengenalan-dasar-3"}
	for i, want := range wantIDs {
		if entries[i].ID != want {
			t.Errorf("entries[%d].ID=%q, mau %q", i, entries[i].ID, want)
		}
		if !strings.Contains(out, `id="`+want+`"`) {
			t.Errorf("HTML tidak memuat anchor id=%q:\n%s", want, out)
		}
	}
	// Tag inline heading dipertahankan, teks TOC bersih.
	if !strings.Contains(out, "Langkah <em>Pertama</em>") {
		t.Errorf("inner HTML heading rusak:\n%s", out)
	}
	if entries[1].Text != "Langkah Pertama" || entries[1].Level != 3 {
		t.Errorf("entri h3 salah: %+v", entries[1])
	}
	// Atribut lain heading tetap ada.
	if !strings.Contains(out, `class="sub"`) {
		t.Errorf("atribut class hilang:\n%s", out)
	}
}

func TestProcessTOCKurangDariTigaDanTanpaHeading(t *testing.T) {
	_, entries := processTOC(`<h2>Satu</h2><p>x</p><h2>Dua</h2>`)
	if len(entries) != 2 || len(entries) >= minTOCHeadings {
		t.Fatalf("2 heading harus di bawah ambang TOC, dapat %d", len(entries))
	}
	content := `<p>Paragraf saja tanpa heading.</p><p>Paragraf kedua.</p>`
	out, entries := processTOC(content)
	if len(entries) != 0 || out != content {
		t.Fatalf("tanpa heading harus utuh: entries=%d out=%q", len(entries), out)
	}
}

func TestProcessTOCTeksEntitasDanIdDuplikat(t *testing.T) {
	out, entries := processTOC(
		`<h2 id="sama">A &amp; B</h2><h2 id="sama">Kedua</h2><h3>!!!</h3>`)
	if entries[0].Text != "A & B" {
		t.Errorf("teks entitas: %q", entries[0].Text)
	}
	if entries[0].ID != "sama" || entries[1].ID == "sama" {
		t.Errorf("id existing duplikat tidak diunikan: %+v", entries)
	}
	if entries[2].ID != "bagian" {
		t.Errorf("heading tanpa slug: %q", entries[2].ID)
	}
	if strings.Count(out, `id="sama"`) != 1 {
		t.Errorf("id sama muncul !=1 kali:\n%s", out)
	}
}
