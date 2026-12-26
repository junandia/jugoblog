// Junandia frontend — JS kecil tanpa framework: menu mobile + salin link.
(function () {
  "use strict";
  var toggle = document.getElementById("menu-toggle");
  var nav = document.getElementById("cat-nav");
  if (toggle && nav) {
    toggle.addEventListener("click", function () {
      var open = nav.classList.toggle("open");
      toggle.setAttribute("aria-expanded", open ? "true" : "false");
    });
  }
  document.querySelectorAll("[data-copy-link]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var url = btn.getAttribute("data-copy-link");
      var done = function () {
        var old = btn.textContent;
        btn.textContent = "Link Tersalin ✓";
        setTimeout(function () { btn.textContent = old; }, 2000);
      };
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(url).then(done, function () {
          window.prompt("Salin link ini:", url);
        });
      } else {
        window.prompt("Salin link ini:", url);
      }
    });
  });
})();
if ('serviceWorker' in navigator) {
  window.addEventListener('load', () => navigator.serviceWorker.register('/sw.js').catch(() => {}));
}

// Blok tutorial (kartu #60): tombol Salin kode, syntax highlight
// self-host, YouTube lite, checklist interaktif. Semua hanya menyentuh
// markup .jb-* sehingga artikel lama tanpa blok tidak berubah.
(function () {
  "use strict";
  var LANG_LABEL = {
    go: "Go", golang: "Go", js: "JavaScript", javascript: "JavaScript",
    ts: "TypeScript", typescript: "TypeScript", php: "PHP",
    python: "Python", py: "Python", bash: "Bash", sh: "Shell",
    shell: "Shell", html: "HTML", css: "CSS", sql: "SQL", json: "JSON",
    yaml: "YAML", yml: "YAML", java: "Java", c: "C", cpp: "C++",
    "c++": "C++", text: "Teks", plaintext: "Teks"
  };
  var KEYWORDS = {};
  ("func function var let const if else for while return package import " +
   "from class extends new public private protected static void int " +
   "string bool boolean true false null nil none True False def print " +
   "echo then fi do done case esac select insert update delete create " +
   "table where join group order limit async await try catch finally " +
   "throw throws switch break continue default struct interface type " +
   "map range go defer chan select foreach as in of is not and or " +
   "require include namespace use fn match enum impl trait pub mut " +
   "SELECT INSERT UPDATE DELETE CREATE TABLE WHERE JOIN GROUP ORDER LIMIT"
  ).split(" ").forEach(function (k) { KEYWORDS[k] = true; });

  function langOf(box, code) {
    var lang = (box.getAttribute("data-lang") || "").toLowerCase();
    if (!lang && code) {
      var m = (code.className || "").match(/language-([a-z0-9+#.-]+)/i);
      if (m) lang = m[1].toLowerCase();
    }
    return lang || "text";
  }

  // Tokenizer kecil: komentar, string, angka, keyword, nama fungsi.
  // Node dibuat lewat textContent — isi kode tidak pernah masuk
  // innerHTML, jadi payload di dalam blok kode tetap teks biasa.
  function highlight(code, lang) {
    if (code.querySelector("span")) return; // sudah di-highlight manual
    var src = code.textContent;
    if (!src || src.length > 60000) return;
    var hashComment = /^(bash|sh|shell|python|py|php|yaml|yml|toml)$/.test(lang);
    var re = new RegExp(
      "(\\/\\*[\\s\\S]*?\\*\\/|<!--[\\s\\S]*?-->|\\/\\/[^\\n]*" +
      (hashComment ? "|#[^\\n]*" : "") + ")" +              // 1 komentar
      "|(\"(?:\\\\.|[^\"\\\\\\n])*\"|'(?:\\\\.|[^'\\\\\\n])*'|`(?:\\\\.|[^`\\\\])*`)" + // 2 string
      "|(\\b\\d[\\d_]*(?:\\.\\d+)?\\b)" +                  // 3 angka
      "|(<\\/?[A-Za-z][^>\\n]*>)" +                        // 4 tag HTML
      "|([A-Za-z_$][A-Za-z0-9_$]*)", "g");                 // 5 kata
    var frag = document.createDocumentFragment();
    var last = 0, m;
    function push(text, cls) {
      if (!text) return;
      if (!cls) { frag.appendChild(document.createTextNode(text)); return; }
      var span = document.createElement("span");
      span.className = cls;
      span.textContent = text;
      frag.appendChild(span);
    }
    while ((m = re.exec(src)) !== null) {
      push(src.slice(last, m.index), "");
      if (m[1]) push(m[1], "jb-tok-com");
      else if (m[2]) push(m[2], "jb-tok-str");
      else if (m[3]) push(m[3], "jb-tok-num");
      else if (m[4] && (lang === "html" || lang === "xml")) push(m[4], "jb-tok-tag");
      else if (m[5] && KEYWORDS[m[5]]) push(m[5], "jb-tok-kw");
      else if (m[5] && /^\s*\(/.test(src.slice(re.lastIndex))) push(m[5], "jb-tok-fn");
      else push(m[0], "");
      last = re.lastIndex;
      if (m[0] === "") re.lastIndex++;
    }
    push(src.slice(last), "");
    code.textContent = "";
    code.appendChild(frag);
  }

  function copyText(text, btn) {
    var done = function () {
      var old = btn.textContent;
      btn.textContent = "Tersalin ✓";
      setTimeout(function () { btn.textContent = old; }, 2000);
    };
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(done, function () {
        window.prompt("Salin kode ini:", text);
      });
    } else {
      var ta = document.createElement("textarea");
      ta.value = text;
      ta.style.position = "fixed";
      ta.style.opacity = "0";
      document.body.appendChild(ta);
      ta.select();
      try { document.execCommand("copy"); done(); }
      catch (e) { window.prompt("Salin kode ini:", text); }
      document.body.removeChild(ta);
    }
  }

  document.querySelectorAll(".jb-code").forEach(function (box) {
    var code = box.querySelector("pre code") || box.querySelector("code");
    var lang = langOf(box, code);
    var head = box.querySelector(".jb-code-head");
    if (!head) {
      head = document.createElement("figcaption");
      head.className = "jb-code-head";
      box.insertBefore(head, box.firstChild);
    }
    var label = head.querySelector(".jb-code-lang");
    if (!label) {
      label = document.createElement("span");
      label.className = "jb-code-lang";
      head.insertBefore(label, head.firstChild);
    }
    if (!label.textContent.trim()) label.textContent = LANG_LABEL[lang] || lang;
    var btn = head.querySelector(".jb-copy");
    if (!btn) {
      btn = document.createElement("button");
      btn.type = "button";
      btn.className = "jb-copy";
      btn.setAttribute("data-jb-copy", "");
      btn.textContent = "Salin";
      head.appendChild(btn);
    }
    btn.addEventListener("click", function () {
      copyText(code ? code.textContent : "", btn);
    });
    if (code) highlight(code, lang);
  });

  // YouTube lite: iframe youtube-nocookie hanya dibuat setelah klik,
  // tanpa autoplay. ID divalidasi ketat (11 karakter URL-safe) —
  // nilai lain tidak pernah menjadi URL embed.
  document.querySelectorAll(".jb-yt-play").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var id = btn.getAttribute("data-jb-youtube") || "";
      if (!/^[A-Za-z0-9_-]{11}$/.test(id)) return;
      var iframe = document.createElement("iframe");
      iframe.className = "jb-yt-frame";
      iframe.src = "https://www.youtube-nocookie.com/embed/" + id + "?rel=0";
      iframe.title = btn.getAttribute("aria-label") || "Video YouTube";
      iframe.loading = "eager";
      iframe.allow = "accelerometer; encrypted-media; picture-in-picture";
      iframe.allowFullscreen = true;
      iframe.setAttribute("referrerpolicy", "strict-origin-when-cross-origin");
      btn.replaceWith(iframe);
      iframe.focus();
    });
  });

  // Checklist: checkbox tersimpan disabled (keadaan dari penulis);
  // di frontend diaktifkan agar pembaca bisa mencentang lokal.
  document.querySelectorAll(".jb-checklist > li").forEach(function (li) {
    var box = li.querySelector('input[type="checkbox"]');
    if (!box) return;
    if (!li.querySelector(".jb-check-text")) {
      var span = document.createElement("span");
      span.className = "jb-check-text";
      Array.prototype.slice.call(li.childNodes).forEach(function (node) {
        if (node !== box) span.appendChild(node);
      });
      li.appendChild(span);
    }
    var sync = function () { li.classList.toggle("jb-done", box.checked); };
    box.disabled = false;
    box.addEventListener("change", sync);
    sync();
  });
})();
