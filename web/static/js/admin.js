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

  // Pratinjau gambar OG otomatis (kartu #66): mengikuti judul,
  // kategori, dan bahasa di form editor (termasuk draft belum
  // tersimpan). Endpoint pratinjau wajib login + no-store.
  var ogPreview = document.getElementById("og-preview");
  if (ogPreview) {
    var ogTimer = null;
    var ogUpdate = function () {
      var t = document.getElementById("title");
      var cat = document.getElementById("category_id");
      var lang = document.getElementById("language");
      var catName = "";
      if (cat && cat.selectedIndex >= 0 && cat.value !== "0") {
        catName = cat.options[cat.selectedIndex].textContent.trim();
      }
      ogPreview.src = "/admin/og-preview.png?title=" +
        encodeURIComponent(t ? t.value : "") +
        "&category=" + encodeURIComponent(catName) +
        "&lang=" + encodeURIComponent(lang ? lang.value : "id");
    };
    var ogSchedule = function () {
      window.clearTimeout(ogTimer);
      ogTimer = window.setTimeout(ogUpdate, 450);
    };
    ["title", "category_id", "language"].forEach(function (id) {
      var el = document.getElementById(id);
      if (el) {
        el.addEventListener("input", ogSchedule);
        el.addEventListener("change", ogSchedule);
      }
    });
    ogUpdate();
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

  // Blok tutorial (kartu #60): tombol toolbar menyisipkan template
  // markup jb-* siap edit di posisi kursor. Teks terblok dipakai
  // sebagai isi awal bila cocok. Semua tetap melewati sanitizer
  // server saat simpan — template ini bukan jalur pintas keamanan.
  var escHtmlText = function (t) {
    return t.replace(/&/g, "&amp;").replace(/</g, "&lt;")
      .replace(/>/g, "&gt;").replace(/"/g, "&quot;");
  };
  var insertBlock = function (html) {
    var s = ta.selectionStart, e = ta.selectionEnd;
    var before = ta.value.slice(0, s), after = ta.value.slice(e);
    var prefix = before && !/\n\s*$/.test(before) ? "\n" : "";
    var suffix = after && !/^\s*\n/.test(after) ? "\n" : "";
    ta.setRangeText(prefix + html + suffix, s, e, "end");
    ta.focus();
    ta.dispatchEvent(new Event("input", { bubbles: true }));
  };
  var youtubeIDFrom = function (raw) {
    var v = (raw || "").trim();
    if (/^[A-Za-z0-9_-]{11}$/.test(v)) return v;
    var m = v.match(/(?:youtube\.com\/(?:watch\?[^#]*v=|embed\/|shorts\/|live\/)|youtu\.be\/)([A-Za-z0-9_-]{11})(?:[?&#/]|$)/);
    return m ? m[1] : "";
  };
  var calloutTemplate = function (kind, title, sel) {
    var role = kind === "bahaya" ? "alert" : "note";
    return '<aside class="jb-callout jb-callout-' + kind + '" role="' + role + '">\n' +
      '<p class="jb-callout-title">' + title + "</p>\n" +
      "<p>" + (sel || "Tulis isi " + title.toLowerCase() + " di sini.") + "</p>\n</aside>";
  };
  var blockTemplates = {
    code: function (sel) {
      var lang = (window.prompt("Bahasa kode (go, php, javascript, python, bash, html, css, sql, text):", "go") || "").trim().toLowerCase();
      if (!lang) return "";
      if (!/^[a-z0-9+#.-]{1,20}$/.test(lang)) {
        window.alert("Nama bahasa tidak valid.");
        return "";
      }
      var label = { go: "Go", php: "PHP", javascript: "JavaScript", js: "JavaScript",
        python: "Python", bash: "Bash", html: "HTML", css: "CSS", sql: "SQL",
        text: "Teks" }[lang] || lang;
      var body = sel ? escHtmlText(sel) : "// tulis kode di sini";
      return '<figure class="jb-code" data-lang="' + lang + '">\n' +
        '<figcaption class="jb-code-head"><span class="jb-code-lang">' + label +
        '</span><button type="button" class="jb-copy" data-jb-copy>Salin</button></figcaption>\n' +
        '<pre><code class="language-' + lang + '">' + body + "</code></pre>\n</figure>";
    },
    info: function (sel) { return calloutTemplate("info", "Info", sel); },
    peringatan: function (sel) { return calloutTemplate("peringatan", "Peringatan", sel); },
    bahaya: function (sel) { return calloutTemplate("bahaya", "Bahaya", sel); },
    tips: function (sel) { return calloutTemplate("tips", "Tips", sel); },
    steps: function (sel) {
      var first = sel || "Langkah pertama: jelaskan yang harus dilakukan.";
      return '<ol class="jb-steps">\n<li><strong>' + first + "</strong></li>\n" +
        "<li><strong>Langkah kedua.</strong> Tambahkan detailnya di sini.</li>\n" +
        "<li><strong>Langkah ketiga.</strong> Selesai — verifikasi hasilnya.</li>\n</ol>";
    },
    table: function () {
      return '<div class="jb-table-wrap" tabindex="0" role="region" aria-label="Tabel">\n' +
        '<table class="jb-table">\n<caption>Judul tabel</caption>\n' +
        "<thead><tr><th scope=\"col\">Kolom 1</th><th scope=\"col\">Kolom 2</th><th scope=\"col\">Kolom 3</th></tr></thead>\n" +
        "<tbody>\n<tr><td>Isi</td><td>Isi</td><td>Isi</td></tr>\n" +
        "<tr><td>Isi</td><td>Isi</td><td>Isi</td></tr>\n</tbody>\n</table>\n</div>";
    },
    checklist: function (sel) {
      var first = sel || "Item pertama yang harus disiapkan";
      return '<ul class="jb-checklist">\n' +
        '<li><input type="checkbox" disabled> <span class="jb-check-text">' + first + "</span></li>\n" +
        '<li><input type="checkbox" disabled> <span class="jb-check-text">Item kedua</span></li>\n' +
        '<li><input type="checkbox" disabled checked> <span class="jb-check-text">Item yang sudah selesai (contoh)</span></li>\n</ul>';
    },
    cta: function (sel) {
      var url = (window.prompt("URL tombol CTA (https://… atau /path-internal/):", "https://") || "").trim();
      if (!url) return "";
      if (!/^(https?:\/\/[^\s"'<>]+|\/(?!\/)[^\s"'<>]*|#[^\s"'<>]*)$/i.test(url)) {
        window.alert("URL CTA harus http/https atau path internal yang diawali satu garis miring.");
        return "";
      }
      var text = sel || window.prompt("Teks tombol:", "Mulai Sekarang") || "Mulai Sekarang";
      return '<p class="jb-cta-wrap"><a class="jb-cta" href="' + escHtmlText(url) + '">' +
        escHtmlText(text) + "</a></p>";
    },
    youtube: function () {
      var raw = window.prompt("URL atau ID video YouTube:", "https://www.youtube.com/watch?v=");
      if (!raw) return "";
      var id = youtubeIDFrom(raw);
      if (!id) {
        window.alert("ID video YouTube tidak valid (harus 11 karakter dari URL watch/youtu.be/embed/shorts).");
        return "";
      }
      var caption = window.prompt("Keterangan video (boleh kosong):", "") || "";
      return '<figure class="jb-youtube" data-youtube-id="' + id + '">\n' +
        '<button type="button" class="jb-yt-play" data-jb-youtube="' + id +
        '" aria-label="Putar video YouTube">' +
        '<img class="jb-yt-thumb" src="https://i.ytimg.com/vi/' + id +
        '/hqdefault.jpg" alt="" loading="lazy" width="480" height="360">' +
        '<span class="jb-yt-icon" aria-hidden="true"></span></button>' +
        (caption ? "\n<figcaption>" + escHtmlText(caption) + "</figcaption>" : "") +
        "\n</figure>";
    }
  };
  document.querySelectorAll("[data-jb-block]").forEach(function (b) {
    b.addEventListener("click", function () {
      var make = blockTemplates[b.getAttribute("data-jb-block")];
      if (!make) return;
      var sel = ta.value.slice(ta.selectionStart, ta.selectionEnd).trim();
      var html = make(sel);
      if (html) insertBlock(html);
    });
  });

  // Sisip tautan afiliasi (kartu #68): anchor shortlink
  // /go/{slug}/ ber-rel sponsored nofollow noopener di posisi
  // kursor; teks terblok jadi teks tautan, kosong = label.
  // Selama fitur mati tautan ini tidak tampil publik (server
  // menyembunyikannya saat render) — panel editor memperingatkan.
  var affiliateBtn = document.getElementById("btn-affiliate-insert");
  var affiliateSelect = document.getElementById("affiliate-select");
  if (affiliateBtn && affiliateSelect) affiliateBtn.addEventListener("click", function () {
    var opt = affiliateSelect.options[affiliateSelect.selectedIndex];
    if (!opt || opt.disabled) return;
    var slug = opt.value;
    if (!/^[a-z0-9][a-z0-9-]*$/.test(slug)) return;
    var s = ta.selectionStart, e = ta.selectionEnd;
    var sel = ta.value.slice(s, e).trim();
    var text = sel || opt.getAttribute("data-label") || slug;
    ta.setRangeText('<a href="/go/' + slug + '/" target="_blank" rel="sponsored nofollow noopener">' +
      escHtmlText(text) + "</a>", s, e, "end");
    ta.focus(); count();
  });

  // Pratinjau blok: render isi editor dengan blocks.css per tema.
  // HTML penulis dibersihkan dulu di klien (tag/atribut berbahaya
  // dibuang) sebelum masuk DOM admin; sanitizer server tetap
  // penentu akhir saat simpan.
  var previewBtn = document.getElementById("btn-jb-preview");
  var previewBox = document.getElementById("jb-preview");
  var previewTheme = document.getElementById("jb-preview-theme");
  if (previewBtn && previewBox) {
    var renderPreview = function () {
      var doc = new DOMParser().parseFromString(ta.value, "text/html");
      doc.querySelectorAll("script, style, iframe, object, embed, form, link, meta, base, title, noscript, template, svg, math, video, audio, source, canvas, select, textarea")
        .forEach(function (el) { el.remove(); });
      doc.body.querySelectorAll("*").forEach(function (el) {
        Array.prototype.slice.call(el.attributes).forEach(function (attr) {
          var name = attr.name.toLowerCase();
          var val = attr.value.trim().toLowerCase();
          if (name.indexOf("on") === 0 || name === "style" || name === "srcdoc" ||
              ((name === "href" || name === "src" || name === "xlink:href") &&
               (val.indexOf("javascript:") === 0 || val.indexOf("vbscript:") === 0 ||
                val.indexOf("data:text/html") === 0))) {
            el.removeAttribute(attr.name);
          }
        });
        if (el.tagName === "BUTTON") el.type = "button";
        if (el.tagName === "INPUT" && el.type !== "checkbox") el.remove();
      });
      previewBox.textContent = "";
      Array.prototype.slice.call(doc.body.childNodes).forEach(function (node) {
        previewBox.appendChild(document.importNode(node, true));
      });
      if (!previewBox.textContent.trim()) {
        previewBox.textContent = "Pratinjau kosong — sisipkan blok tutorial atau tulis isi artikel dulu.";
      }
    };
    var previewTimer = null;
    ta.addEventListener("input", function () {
      if (previewBox.classList.contains("d-none")) return;
      if (previewTimer) clearTimeout(previewTimer);
      previewTimer = setTimeout(renderPreview, 350);
    });
    previewBtn.addEventListener("click", function () {
      var show = previewBox.classList.toggle("d-none") === false;
      previewBtn.setAttribute("aria-expanded", show ? "true" : "false");
      if (show) renderPreview();
    });
    if (previewTheme) previewTheme.addEventListener("change", function () {
      previewBox.className = "jb-preview theme-" + previewTheme.value +
        (previewBox.classList.contains("d-none") ? " d-none" : "");
    });
  }

  // SEO checker live + saran internal link (kartu #43). Aturan dan
  // bobot identik dengan internal/seocheck (server menghitung ulang
  // lewat POST /admin/seo-check saat memuat saran). Skor hanya
  // saran, tidak pernah memblokir simpan.
  var seoPanel = document.getElementById("seo-panel");
  if (seoPanel) {
    var val = function (id) {
      var el = document.getElementById(id);
      return el ? el.value : "";
    };
    var plainText = function (htmlStr) {
      var t = document.createElement("textarea");
      t.innerHTML = htmlStr.replace(/<[^>]*>/g, " ");
      return t.value.replace(/\s+/g, " ").trim();
    };
    var wordsOf = function (s) { return s ? s.split(/\s+/).filter(Boolean) : []; };
    var slugify = function (s) {
      return s.toLowerCase().trim().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "");
    };
    var normalize = function (s) { return s.toLowerCase().replace(/\s+/g, " ").trim(); };
    var containsPhrase = function (text, phrase) {
      return !!phrase && normalize(text).indexOf(normalize(phrase)) >= 0;
    };
    var runeLen = function (s) { return Array.from(s.trim()).length; };
    var escHtml = function (s) {
      return s.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;")
        .replace(/"/g, "&quot;");
    };
    var hasFeatured = function () {
      var f = document.getElementById("featured_image");
      if (f && f.files && f.files[0]) return true;
      var picked = document.querySelector('input[name="featured_media_id"]:checked');
      if (picked) {
        if (picked.value === "0") return false;
        if (picked.value !== "") return true;
      }
      var prev = document.getElementById("featured-preview");
      return !!(prev && !prev.classList.contains("d-none") && prev.getAttribute("src"));
    };
    var collectInput = function () {
      return {
        title: val("title"), meta_title: val("meta_title"), slug: val("slug"),
        meta_description: val("meta_description"), excerpt: val("excerpt"),
        focus_keyword: val("focus_keyword"), content: ta.value,
        featured_image: hasFeatured() ? "1" : "0", featured_alt: val("featured_alt")
      };
    };
    var countLinks = function (content, siteHost, ownSlug) {
      var internal = 0, external = 0, m;
      var re = /<a\b[^>]*\bhref\s*=\s*(?:"([^"]*)"|'([^']*)')/gi;
      while ((m = re.exec(content)) !== null) {
        var href = (m[1] || m[2] || "").trim(), lower = href.toLowerCase();
        if (!href || href.charAt(0) === "#" || lower.indexOf("mailto:") === 0 ||
            lower.indexOf("tel:") === 0 || lower.indexOf("javascript:") === 0) continue;
        if (href.charAt(0) === "/" && href.charAt(1) !== "/") {
          if (!ownSlug || href.replace(/^\/+|\/+$/g, "") !== ownSlug) internal++;
        } else if (lower.indexOf("http://") === 0 || lower.indexOf("https://") === 0 ||
                   href.indexOf("//") === 0) {
          var host = lower.replace(/^https?:\/\//, "").replace(/^\/\//, "");
          host = host.split(/[/?#]/)[0].replace(/^www\./, "");
          if (siteHost && host === siteHost.replace(/^www\./, "")) {
            var path = href.replace(/^https?:\/\/[^/]+/i, "") || "/";
            if (!ownSlug || path.replace(/^\/+|\/+$/g, "") !== ownSlug) internal++;
          } else external++;
        }
      }
      return { internal: internal, external: external };
    };
    // Cermin seocheck.Analyze: ubah keduanya bersamaan.
    var analyze = function (inp) {
      var seoTitle = inp.meta_title.trim() || inp.title.trim();
      var meta = inp.meta_description.trim() || inp.excerpt.trim();
      var slug = inp.slug.trim() || slugify(inp.title);
      var keyword = inp.focus_keyword.trim();
      var contentText = plainText(inp.content);
      var contentWords = wordsOf(contentText);
      var wordCount = contentWords.length;
      var checks = [];
      var add = function (id, label, status, detail, points, max) {
        checks.push({ id: id, label: label, status: status, detail: detail,
          points: Math.max(0, Math.min(max, points)), max: max });
      };
      var kwCheck = function (id, label, ok, okDetail, failDetail, max) {
        if (!keyword) add(id, label, "fail", "Isi dulu frasa kunci di kolom SEO.", 0, max);
        else if (ok) add(id, label, "pass", okDetail, max, max);
        else add(id, label, "fail", failDetail, 0, max);
      };
      if (!keyword) add("keyword", "Frasa kunci diisi", "fail",
        'Isi frasa kunci utama artikel (mis. "cara reset HP").', 0, 4);
      else add("keyword", "Frasa kunci diisi", "pass", 'Frasa kunci: "' + keyword + '".', 4, 4);
      kwCheck("keyword_title", "Frasa kunci di judul SEO", containsPhrase(seoTitle, keyword),
        "Frasa kunci ada di judul SEO.",
        "Tambahkan frasa kunci ke judul/meta title, idealnya di awal.", 8);
      var kwSlug = slugify(keyword);
      kwCheck("keyword_slug", "Frasa kunci di slug", !!kwSlug && slug.indexOf(kwSlug) >= 0,
        "Frasa kunci ada di slug.", "Slug belum mengandung frasa kunci.", 4);
      kwCheck("keyword_meta", "Frasa kunci di meta description", containsPhrase(meta, keyword),
        "Frasa kunci ada di meta description.",
        "Sisipkan frasa kunci secara alami di meta description.", 4);
      var intro = wordCount > 100 ? contentWords.slice(0, 100).join(" ") : contentText;
      kwCheck("keyword_intro", "Frasa kunci di awal konten", containsPhrase(intro, keyword),
        "Frasa kunci muncul di 100 kata pertama.",
        "Sebut frasa kunci di paragraf pembuka (100 kata pertama).", 8);
      var n = runeLen(seoTitle);
      if (n >= 30 && n <= 60) add("title_length", "Panjang judul SEO", "pass", n + " karakter (ideal 30-60).", 8, 8);
      else if (n >= 20 && n <= 70) add("title_length", "Panjang judul SEO", "warn", n + " karakter; idealnya 30-60 agar tidak terpotong di Google.", 4, 8);
      else if (n === 0) add("title_length", "Panjang judul SEO", "fail", "Judul masih kosong.", 0, 8);
      else add("title_length", "Panjang judul SEO", "fail", n + " karakter; idealnya 30-60.", 0, 8);
      n = runeLen(meta);
      if (n >= 120 && n <= 160) add("meta_length", "Meta description 120-160 karakter", "pass", n + " karakter.", 8, 8);
      else if (n >= 90 && n <= 180) add("meta_length", "Meta description 120-160 karakter", "warn", n + " karakter; idealnya 120-160.", 4, 8);
      else if (n === 0) add("meta_length", "Meta description 120-160 karakter", "fail", "Meta description (atau excerpt) masih kosong.", 0, 8);
      else add("meta_length", "Meta description 120-160 karakter", "fail", n + " karakter; idealnya 120-160.", 0, 8);
      if (wordCount >= 800 && wordCount <= 1200) add("word_count", "Jumlah kata 800-1000", "pass", wordCount + " kata, masuk standar Junandia.", 12, 12);
      else if (wordCount > 1200) add("word_count", "Jumlah kata 800-1000", "warn", wordCount + " kata; di atas target 800-1000, pastikan tidak bertele-tele.", 9, 12);
      else if (wordCount >= 500) add("word_count", "Jumlah kata 800-1000", "warn", wordCount + " kata; tambah sekitar " + (800 - wordCount) + " kata lagi menuju 800.", 7, 12);
      else if (wordCount >= 300) add("word_count", "Jumlah kata 800-1000", "warn", wordCount + " kata; masih jauh dari target 800-1000.", 4, 12);
      else add("word_count", "Jumlah kata 800-1000", "fail", wordCount + " kata; target standar Junandia 800-1000 kata.", 0, 12);
      var h2 = 0, h3 = 0, orderOK = true, seenH2 = false, faq = false, hm;
      var hre = /<h([1-6])(\s[^>]*)?>([\s\S]*?)<\/h[1-6]\s*>/gi;
      while ((hm = hre.exec(inp.content)) !== null) {
        var htext = normalize(plainText(hm[3]));
        if (htext.indexOf("faq") >= 0 || htext.indexOf("pertanyaan umum") >= 0 ||
            htext.indexOf("tanya jawab") >= 0 || htext.indexOf("sering ditanyakan") >= 0) faq = true;
        if (hm[1] === "2") { h2++; seenH2 = true; }
        else if (hm[1] === "3") { h3++; if (!seenH2) orderOK = false; }
      }
      if (h2 >= 2 && orderOK) add("headings", "Heading H2/H3 rapi", "pass", h2 + " H2 dan " + h3 + " H3, urutan tidak loncat.", 8, 8);
      else if (h2 === 1 && orderOK) add("headings", "Heading H2/H3 rapi", "warn", "Baru 1 H2; pecah isi jadi beberapa subjudul H2/H3.", 5, 8);
      else if (h2 >= 1 && !orderOK) add("headings", "Heading H2/H3 rapi", "warn", "Ada H3 sebelum H2 pertama; rapikan urutan heading.", 4, 8);
      else add("headings", "Heading H2/H3 rapi", "fail", "Belum ada H2; tambahkan subjudul H2/H3 agar isi mudah dipindai.", 0, 8);
      if (faq) add("faq", "Bagian FAQ", "pass", "Ada heading FAQ/pertanyaan umum.", 4, 4);
      else add("faq", "Bagian FAQ", "warn", 'Bila cocok, tambah bagian FAQ (heading "FAQ" + tanya-jawab singkat).', 0, 4);
      // Thumbnail YouTube lite dekoratif (alt kosong disengaja di
      // tombol ber-aria-label) tidak dihitung, sama dengan server.
      var imgs = (inp.content.match(/<img\b[^>]*>/gi) || []).filter(function (img) {
        return img.indexOf("jb-yt-thumb") < 0;
      });
      var noAlt = 0;
      imgs.forEach(function (img) {
        var am = img.match(/\balt\s*=\s*(?:"([^"]*)"|'([^']*)')/i);
        if (!am || !(am[1] || am[2] || "").trim()) noAlt++;
      });
      var featured = inp.featured_image === "1";
      var featuredAltOK = !featured || !!inp.featured_alt.trim();
      if (imgs.length === 0 && featuredAltOK && featured)
        add("image_alt", "Alt text gambar", "pass", "Featured image punya alt text; tidak ada gambar isi tanpa alt.", 6, 6);
      else if (imgs.length === 0 && !featured)
        add("image_alt", "Alt text gambar", "warn", "Belum ada gambar; isi alt text saat menambah gambar/featured image.", 3, 6);
      else if (noAlt === 0 && featuredAltOK)
        add("image_alt", "Alt text gambar", "pass", "Semua " + imgs.length + " gambar isi punya alt text.", 6, 6);
      else if (noAlt === 0 && !featuredAltOK)
        add("image_alt", "Alt text gambar", "warn", "Gambar isi beres, tapi alt text featured image masih kosong.", 3, 6);
      else add("image_alt", "Alt text gambar", "fail", noAlt + " dari " + imgs.length + " gambar isi belum punya alt text.", 0, 6);
      if (featured) add("featured_image", "Featured image", "pass", "Featured image terpasang.", 6, 6);
      else add("featured_image", "Featured image", "fail", "Pasang featured image (thumbnail 1280x720) sebelum terbit.", 0, 6);
      var links = countLinks(inp.content, seoPanel.getAttribute("data-site-host") || "", slug);
      if (links.internal >= 2) add("internal_links", "Internal link (min. 2)", "pass", links.internal + " internal link ke artikel lain.", 8, 8);
      else if (links.internal === 1) add("internal_links", "Internal link (min. 2)", "warn", "Baru 1 internal link; tambah minimal 1 lagi (lihat saran di bawah).", 4, 8);
      else add("internal_links", "Internal link (min. 2)", "fail", "Belum ada internal link; sisipkan dari saran artikel relevan di bawah.", 0, 8);
      if (links.external >= 1) add("external_links", "Tautan keluar", "pass", links.external + " tautan ke situs lain (sumber resmi dll).", 4, 4);
      else add("external_links", "Tautan keluar", "warn", "Bila ada sumber resmi/rujukan, tautkan 1 tautan keluar.", 0, 4);
      var slugWords = slug ? slug.split("-").length : 0;
      if (!slug) add("slug_length", "Slug pendek", "fail", "Slug masih kosong (isi judul dulu).", 0, 4);
      else if (runeLen(slug) <= 60 && slugWords <= 8) add("slug_length", "Slug pendek", "pass", "Slug " + runeLen(slug) + " karakter, " + slugWords + " kata.", 4, 4);
      else if (runeLen(slug) <= 80) add("slug_length", "Slug pendek", "warn", "Slug " + runeLen(slug) + " karakter; pendekkan ke maks. 60 karakter/8 kata.", 2, 4);
      else add("slug_length", "Slug pendek", "fail", "Slug " + runeLen(slug) + " karakter, terlalu panjang; target maks. 60.", 0, 4);
      // Keterbacaan sederhana Bahasa Indonesia.
      if (wordCount < 50) {
        add("readability", "Keterbacaan (kalimat & paragraf)", "warn",
          "Konten masih terlalu pendek untuk dinilai keterbacaannya.", 0, 4);
      } else {
        var sentences = contentText.split(/[.!?…]+/).filter(function (p) {
          return wordsOf(p.trim()).length >= 3;
        }).length;
        var avgSentence = sentences > 0 ? wordCount / sentences : wordCount;
        var paras = [], pm, pre = /<p(\s[^>]*)?>([\s\S]*?)<\/p\s*>/gi;
        while ((pm = pre.exec(inp.content)) !== null) {
          var pw = wordsOf(plainText(pm[2])).length;
          if (pw > 0) paras.push(pw);
        }
        var avgPara = paras.length ?
          paras.reduce(function (a, b) { return a + b; }, 0) / paras.length : 0;
        var sOK = avgSentence <= 20, pOK = paras.length === 0 || avgPara <= 120;
        var detail = "Rata-rata " + Math.round(avgSentence) + " kata/kalimat" +
          (paras.length ? ", " + Math.round(avgPara) + " kata/paragraf" : "") +
          " (ideal maks. 20 kata/kalimat, 120 kata/paragraf).";
        if (sOK && pOK) add("readability", "Keterbacaan (kalimat & paragraf)", "pass", detail, 4, 4);
        else if (sOK || pOK) add("readability", "Keterbacaan (kalimat & paragraf)", "warn", detail + " Pecah kalimat/paragraf yang kepanjangan.", 2, 4);
        else add("readability", "Keterbacaan (kalimat & paragraf)", "fail", detail + " Pecah jadi kalimat dan paragraf lebih pendek.", 0, 4);
      }
      var score = checks.reduce(function (a, c) { return a + c.points; }, 0);
      return { score: score, checks: checks };
    };
    var renderChecks = function (res) {
      var scoreEl = document.getElementById("seo-score");
      var bar = document.getElementById("seo-score-bar");
      var list = document.getElementById("seo-checks");
      if (scoreEl) scoreEl.textContent = res.score;
      if (bar) {
        bar.style.width = res.score + "%";
        bar.setAttribute("aria-valuenow", res.score);
        bar.classList.toggle("seo-low", res.score < 50);
        bar.classList.toggle("seo-mid", res.score >= 50 && res.score < 80);
      }
      if (!list) return;
      list.textContent = "";
      var icons = { pass: "fa-check-circle", warn: "fa-exclamation-circle", fail: "fa-times-circle" };
      res.checks.forEach(function (c) {
        var li = document.createElement("li");
        li.className = "seo-check seo-" + c.status;
        var icon = document.createElement("i");
        icon.className = "fas " + (icons[c.status] || icons.fail);
        var span = document.createElement("span");
        var strong = document.createElement("strong");
        strong.textContent = c.label;
        var pts = document.createElement("span");
        pts.className = "text-muted";
        pts.textContent = " (" + c.points + "/" + c.max + ")";
        var small = document.createElement("small");
        small.className = "text-muted";
        small.textContent = c.detail;
        span.appendChild(strong); span.appendChild(pts);
        span.appendChild(document.createElement("br")); span.appendChild(small);
        li.appendChild(icon); li.appendChild(span);
        list.appendChild(li);
      });
    };
    var suggestionsBox = document.getElementById("seo-suggestions");
    var renderSuggestions = function (items) {
      if (!suggestionsBox) return;
      suggestionsBox.textContent = "";
      if (!items || items.length === 0) {
        var empty = document.createElement("p");
        empty.className = "text-muted small mb-0";
        empty.textContent = "Belum ada artikel terbit yang relevan. Isi judul, frasa kunci, kategori, atau tag dulu.";
        suggestionsBox.appendChild(empty);
        return;
      }
      items.forEach(function (item) {
        var box = document.createElement("div");
        box.className = "seo-suggestion";
        var t = document.createElement("div");
        t.className = "seo-suggestion-title";
        t.textContent = item.title;
        var u = document.createElement("div");
        u.className = "seo-suggestion-url";
        u.textContent = item.url + (item.category ? " · " + item.category : "") +
          (item.reason ? " · " + item.reason : "");
        var linked = ta.value.indexOf('href="' + item.url + '"') >= 0 ||
          ta.value.indexOf("href='" + item.url + "'") >= 0;
        var insertBtn = document.createElement("button");
        insertBtn.type = "button";
        insertBtn.className = "btn btn-sm btn-junandia mr-1";
        insertBtn.textContent = linked ? "Sudah ditautkan" : "Sisipkan";
        insertBtn.disabled = linked;
        insertBtn.addEventListener("click", function () {
          var s = ta.selectionStart, e = ta.selectionEnd;
          var sel = ta.value.slice(s, e);
          var anchor = '<a href="' + escHtml(item.url) + '">' +
            (sel || escHtml(item.title)) + "</a>";
          ta.setRangeText(anchor, s, e, "end");
          ta.focus();
          ta.dispatchEvent(new Event("input", { bubbles: true }));
        });
        var copyBtn = document.createElement("button");
        copyBtn.type = "button";
        copyBtn.className = "btn btn-sm btn-outline-secondary";
        copyBtn.textContent = "Salin URL";
        copyBtn.addEventListener("click", function () {
          var done = function () {
            copyBtn.textContent = "Tersalin";
            setTimeout(function () { copyBtn.textContent = "Salin URL"; }, 1500);
          };
          if (navigator.clipboard && navigator.clipboard.writeText) {
            navigator.clipboard.writeText(item.url).then(done, function () {
              window.prompt("Salin URL ini:", item.url);
            });
          } else window.prompt("Salin URL ini:", item.url);
        });
        box.appendChild(t); box.appendChild(u);
        box.appendChild(insertBtn); box.appendChild(copyBtn);
        suggestionsBox.appendChild(box);
      });
    };
    var fetchSuggestions = function () {
      var inp = collectInput();
      var params = new URLSearchParams(inp);
      var csrf = document.querySelector('input[name="csrf"]');
      params.set("csrf", csrf ? csrf.value : "");
      params.set("exclude_id", seoPanel.getAttribute("data-post-id") || "0");
      var langEl = document.getElementById("language");
      params.set("language", langEl ? langEl.value : "id");
      params.set("category_id", val("category_id") || "0");
      var tagIDs = [];
      document.querySelectorAll('input[name="tag_ids"]:checked').forEach(function (cb) {
        tagIDs.push(cb.value);
      });
      params.set("tag_ids", tagIDs.join(","));
      fetch("/admin/seo-check", {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: params.toString(),
        credentials: "same-origin"
      }).then(function (resp) {
        if (!resp.ok) throw new Error("HTTP " + resp.status);
        return resp.json();
      }).then(function (data) {
        renderSuggestions(data.suggestions || []);
      }).catch(function () {
        if (suggestionsBox) {
          suggestionsBox.textContent = "";
          var p = document.createElement("p");
          p.className = "text-muted small mb-0";
          p.textContent = "Saran internal link gagal dimuat; skor live tetap jalan. Coba ubah judul/kategori untuk memuat ulang.";
          suggestionsBox.appendChild(p);
        }
      });
    };
    var debounce = null;
    var refresh = function () {
      renderChecks(analyze(collectInput()));
      if (debounce) clearTimeout(debounce);
      debounce = setTimeout(fetchSuggestions, 900);
    };
    var form = seoPanel.closest("form");
    if (form) {
      form.addEventListener("input", refresh);
      form.addEventListener("change", refresh);
    }
    refresh();
  }
})();
