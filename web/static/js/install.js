// JuGoBlog installer — generate password kuat + indikator kekuatan.
// File eksternal (bukan script inline) agar CSP bisa script-src 'self'
// tanpa 'unsafe-inline' (temuan pentest L2 19 Des 2026).
(function () {
  "use strict";

  function checkStrength() {
    var p = document.getElementById("password");
    if (!p) return;
    var v = p.value, score = 0;
    if (v.length >= 10) score++;
    if (v.length >= 14) score++;
    var kinds = 0;
    if (/[a-z]/.test(v)) kinds++;
    if (/[A-Z]/.test(v)) kinds++;
    if (/[0-9]/.test(v)) kinds++;
    if (/[^A-Za-z0-9]/.test(v)) kinds++;
    if (kinds >= 3) score++;
    if (kinds === 4) score++;
    var bar = document.getElementById("strength-bar");
    var label = document.getElementById("strength-label");
    var labels = ["Sangat lemah", "Lemah", "Cukup", "Kuat", "Sangat kuat"];
    var colors = ["#dc2626", "#f97316", "#eab308", "#22c55e", "#0f766e"];
    if (bar) {
      bar.style.width = score * 25 + "%";
      bar.style.background = colors[score];
    }
    if (label) {
      label.textContent = v ? "Kekuatan password: " + labels[score] : "";
    }
  }

  function genPassword() {
    var chars = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnpqrstuvwxyz23456789!@#$%*-_=+";
    var out = "";
    var buf = new Uint32Array(20);
    crypto.getRandomValues(buf);
    for (var i = 0; i < 20; i++) {
      out += chars[buf[i] % chars.length];
    }
    var p = document.getElementById("password");
    var c = document.getElementById("password_confirm");
    if (p) { p.type = "text"; p.value = out; checkStrength(); }
    if (c) { c.type = "text"; c.value = out; }
  }

  var password = document.getElementById("password");
  if (password) password.addEventListener("input", checkStrength);
  var generate = document.getElementById("gen-password");
  if (generate) generate.addEventListener("click", genPassword);
})();
