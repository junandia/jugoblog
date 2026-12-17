// JuGoBlog admin — JS kecil di atas AdminLTE: editor toolbar, hitung kata,
// auto-slug, counter SEO, preview featured image, filter tabel, konfirmasi.
(function () {
  "use strict";

  // Konfirmasi untuk form data-confirm (hapus kategori/tag).
  document.querySelectorAll("form[data-confirm]").forEach(function (f) {
    f.addEventListener("submit", function (e) {
      if (!window.confirm(f.getAttribute("data-confirm"))) e.preventDefault();
    });
  });

  // Filter baris tabel daftar artikel.
  var filter = document.getElementById("filter-posts");
  var table = document.getElementById("table-posts");
  if (filter && table) {
    filter.addEventListener("input", function () {
      var q = filter.value.toLowerCase();
      table.querySelectorAll("tbody tr").forEach(function (row) {
        row.style.display = row.textContent.toLowerCase().indexOf(q) >= 0 ? "" : "none";
      });
    });
  }

  // Auto-slug dari judul selama slug belum diedit manual / masih kosong.
  var title = document.getElementById("title");
  var slug = document.getElementById("slug");
  if (title && slug) {
    slug.addEventListener("input", function () { slug.dataset.touched = "1"; });
    title.addEventListener("input", function () {
      if (!slug.dataset.touched && !slug.value) {
        slug.value = title.value.toLowerCase().trim()
          .replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
      }
    });
  }

  // Counter karakter SEO.
  document.querySelectorAll("[data-counter-for]").forEach(function (badge) {
    var input = document.getElementById(badge.getAttribute("data-counter-for"));
    if (!input) return;
    var update = function () { badge.textContent = input.value.length + " karakter"; };
    input.addEventListener("input", update); update();
  });

  // Preview featured image sebelum upload.
  var file = document.getElementById("featured_image");
  var preview = document.getElementById("featured-preview");
  if (file && preview) {
    file.addEventListener("change", function () {
      if (file.files && file.files[0]) {
        preview.src = URL.createObjectURL(file.files[0]);
        preview.classList.remove("d-none");
      }
    });
  }

  // Editor HTML: toolbar bungkus tag + hitung kata.
  var ta = document.getElementById("content");
  if (!ta) return;
  var wc = document.getElementById("wordcount");
  function count() {
    if (!wc) return;
    var t = ta.value.replace(/<[^>]*>/g, " ").trim();
    wc.textContent = (t ? t.split(/\s+/).length : 0) + " kata";
  }
  ta.addEventListener("input", count); count();

  document.querySelectorAll("[data-wrap]").forEach(function (b) {
    b.addEventListener("click", function () {
      var tag = b.getAttribute("data-wrap");
      var s = ta.selectionStart, e = ta.selectionEnd;
      var sel = ta.value.slice(s, e) || "teks";
      ta.setRangeText("<" + tag + ">" + sel + "</" + tag + ">", s, e, "end");
      ta.focus(); count();
    });
  });
  var linkBtn = document.getElementById("btn-link");
  if (linkBtn) linkBtn.addEventListener("click", function () {
    var url = window.prompt("URL link:", "https://");
    if (!url) return;
    var s = ta.selectionStart, e = ta.selectionEnd;
    var sel = ta.value.slice(s, e) || "link";
    ta.setRangeText('<a href="' + url + '">' + sel + "</a>", s, e, "end");
    ta.focus(); count();
  });
  var ulBtn = document.getElementById("btn-ul");
  if (ulBtn) ulBtn.addEventListener("click", function () {
    var s = ta.selectionStart;
    ta.setRangeText("\n<ul>\n<li>item</li>\n</ul>\n", s, s, "end");
    ta.focus(); count();
  });
  var pBtn = document.getElementById("btn-p");
  if (pBtn) pBtn.addEventListener("click", function () {
    var s = ta.selectionStart, e = ta.selectionEnd;
    var sel = ta.value.slice(s, e) || "Paragraf baru.";
    ta.setRangeText("<p>" + sel + "</p>", s, e, "end");
    ta.focus(); count();
  });
})();
