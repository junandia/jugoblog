package controllers

import (
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/junandia/jugoblog/internal/models"
)

type productsData struct {
	Page
	Products []models.Product
}

func (a *App) ProductsPage(w http.ResponseWriter, r *http.Request) {
	products, _ := a.Store.ListProducts(r.Context(), true)
	p := a.page(w, r, "Produk — "+a.Cfg.SiteTitle)
	a.render(w, "products", productsData{Page: p, Products: products}, http.StatusOK)
}

// ProductBuy mencatat klik lalu redirect ke tautan beli (mis. Lynk.id).
func (a *App) ProductBuy(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	product, err := a.Store.ProductByID(r.Context(), id)
	if err != nil || !product.Active {
		a.NotFound(w, r)
		return
	}
	salt := time.Now().In(models.Jakarta).Format("2006-01-02")
	a.Store.RecordProductClick(r.Context(), id, models.VisitorHash(clientIP(r), r.UserAgent(), salt))
	http.Redirect(w, r, product.BuyURL, http.StatusFound)
}

type donationData struct {
	Page
	DonationURL string
	QRISImage   string
	Text        string
	Amounts     []int64
}

func (a *App) DonationPage(w http.ResponseWriter, r *http.Request) {
	p := a.page(w, r, "Donasi — "+a.Cfg.SiteTitle)
	donationURL := a.settingOrEnv(r.Context(), "donation_url", "DONATION_URL")
	qris, _ := a.Store.GetSetting(r.Context(), "donation_qris_image")
	text, _ := a.Store.GetSetting(r.Context(), "donation_text")
	a.render(w, "donation", donationData{
		Page: p, DonationURL: donationURL, QRISImage: qris, Text: text,
		Amounts: []int64{10000, 25000, 50000, 100000},
	}, http.StatusOK)
}

type adminProductsData struct {
	Page
	Products    []models.Product
	DonationURL string
	QRISImage   string
	Text        string
	TotalClicks int
}

func (a *App) AdminProducts(w http.ResponseWriter, r *http.Request) {
	products, _ := a.Store.ListProducts(r.Context(), false)
	total := 0
	for _, p := range products {
		total += p.Clicks
	}
	donationURL, _ := a.Store.GetSetting(r.Context(), "donation_url")
	qris, _ := a.Store.GetSetting(r.Context(), "donation_qris_image")
	text, _ := a.Store.GetSetting(r.Context(), "donation_text")
	p := a.page(w, r, "Produk & Donasi — JuGoBlog")
	p.Active = "products"
	a.render(w, "admin_products", adminProductsData{
		Page: p, Products: products, DonationURL: donationURL, QRISImage: qris, Text: text, TotalClicks: total,
	}, http.StatusOK)
}
func (a *App) AdminSaveProduct(w http.ResponseWriter, r *http.Request) {
	buyURL := strings.TrimSpace(r.FormValue("buy_url"))
	if u, err := url.Parse(buyURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		http.Error(w, "tautan beli harus URL http/https valid (mis. halaman Lynk.id produkmu)", http.StatusUnprocessableEntity)
		return
	}
	id, _ := strconv.ParseInt(r.FormValue("id"), 10, 64)
	price, _ := strconv.ParseInt(r.FormValue("price"), 10, 64)
	productID, err := a.Store.SaveProduct(r.Context(), models.Product{
		ID: id, Name: strings.TrimSpace(r.FormValue("name")), Description: strings.TrimSpace(r.FormValue("description")),
		Price: price, ImageURL: strings.TrimSpace(r.FormValue("image_url")), BuyURL: buyURL,
		Active: r.FormValue("active") == "1",
	})
	if err != nil {
		a.serverError(w, "simpan produk", err)
		return
	}
	a.auditCurrent(r, "product.save", "product", productID, r.FormValue("name"), "")
	http.Redirect(w, r, "/admin/products?flash=Produk+tersimpan", http.StatusSeeOther)
}
func (a *App) AdminDeleteProduct(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	_ = a.Store.DeleteProduct(r.Context(), id)
	http.Redirect(w, r, "/admin/products?flash=Produk+dihapus", http.StatusSeeOther)
}
func (a *App) AdminDonationSettings(w http.ResponseWriter, r *http.Request) {
	err := a.Store.SetSettings(r.Context(), map[string]string{
		"donation_url":        strings.TrimSpace(r.FormValue("donation_url")),
		"donation_qris_image": strings.TrimSpace(r.FormValue("donation_qris_image")),
		"donation_text":       strings.TrimSpace(r.FormValue("donation_text")),
	})
	if err != nil {
		a.serverError(w, "pengaturan donasi", err)
		return
	}
	_ = os.Getenv // env DONATION_URL tetap bisa menimpa pengaturan
	http.Redirect(w, r, "/admin/products?flash=Pengaturan+donasi+tersimpan", http.StatusSeeOther)
}
