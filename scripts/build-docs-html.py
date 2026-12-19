#!/usr/bin/env python3
"""Generate versi HTML offline dokumentasi JuGoBlog (ID + EN).

Sumber: README.md, README.en.md, docs/*.md, docs/en/*.md
Hasil:  docs/html/ (index.html + halaman per docs + en/)
Tanpa dependensi, tanpa CDN/font eksternal/JS: CSS inline di tiap
halaman, tautan relatif antarhalaman bekerja dari file://.

Jalankan ulang setelah mengubah Markdown:
    python3 scripts/build-docs-html.py
"""
import html
import shutil
import os
import re
import shutil
import sys

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.path.join(ROOT, "docs", "html")

# (sumber relatif root, keluaran relatif docs/html, bahasa, judul nav)
PAGES = [
    ("README.md", "readme.html", "id", "README"),
    ("docs/README.md", "index.html", "id", "Dokumentasi"),
    ("docs/instalasi.md", "instalasi.html", "id", "Instalasi"),
    ("docs/panduan-admin.md", "panduan-admin.html", "id", "Panduan Admin"),
    ("docs/api.md", "api.html", "id", "API"),
    ("docs/mcp.md", "mcp.html", "id", "MCP Agent AI"),
    ("docs/migrasi-wordpress.md", "migrasi-wordpress.html", "id", "Migrasi WordPress"),
    ("docs/monitoring.md", "monitoring.html", "id", "Monitoring & Alert"),
    ("docs/arsitektur.md", "arsitektur.html", "id", "Arsitektur"),
    ("README.en.md", "en/readme.html", "en", "README"),
    ("docs/en/README.md", "en/index.html", "en", "Documentation"),
    ("docs/en/installation.md", "en/installation.html", "en", "Installation"),
    ("docs/en/admin-guide.md", "en/admin-guide.html", "en", "Admin Guide"),
    ("docs/en/api.md", "en/api.html", "en", "API"),
    ("docs/en/mcp.md", "en/mcp.html", "en", "MCP AI Agents"),
    ("docs/en/wordpress-migration.md", "en/wordpress-migration.html", "en", "WordPress Migration"),
    ("docs/en/monitoring.md", "en/monitoring.html", "en", "Monitoring & Alerts"),
    ("docs/en/architecture.md", "en/architecture.html", "en", "Architecture"),
]
SRC_TO_OUT = {src: out for src, out, _, _ in PAGES}
# Pasangan bahasa untuk pengalih ID|EN per halaman.
PAIRS = {
    "readme.html": "en/readme.html", "index.html": "en/index.html",
    "instalasi.html": "en/installation.html",
    "panduan-admin.html": "en/admin-guide.html", "api.html": "en/api.html",
    "mcp.html": "en/mcp.html",
    "migrasi-wordpress.html": "en/wordpress-migration.html",
    "monitoring.html": "en/monitoring.html",
    "arsitektur.html": "en/architecture.html",
}
PAIRS.update({v: k for k, v in list(PAIRS.items())})

CSS = """
:root{--navy:#0b2239;--teal:#0f766e;--ink:#1f2937;--muted:#64748b;--line:#e2e8f0;--bg:#fff;--soft:#f8fafc}
*{box-sizing:border-box}body{margin:0;font-family:system-ui,-apple-system,'Segoe UI',Roboto,sans-serif;color:var(--ink);line-height:1.65;background:var(--bg)}
header{background:var(--navy);color:#fff;padding:14px 20px;display:flex;justify-content:space-between;align-items:center;gap:16px;flex-wrap:wrap}
header a{color:#fff;text-decoration:none;font-weight:700}
.lang a{font-weight:400;opacity:.85}.lang a.on{font-weight:800;opacity:1;text-decoration:underline}
.wrap{display:flex;max-width:1180px;margin:0 auto;align-items:flex-start}
nav.side{flex:0 0 230px;padding:24px 16px;position:sticky;top:0}
nav.side a{display:block;padding:6px 10px;border-radius:8px;color:var(--ink);text-decoration:none}
nav.side a:hover{background:var(--soft)}nav.side a.on{background:#ccfbf1;font-weight:700}
main{flex:1;min-width:0;padding:24px 28px 60px}
h1,h2,h3{color:var(--navy);line-height:1.3}h1{font-size:2rem}h2{margin-top:2em;border-bottom:1px solid var(--line);padding-bottom:.3em}
a{color:var(--teal)}code{background:var(--soft);border:1px solid var(--line);border-radius:5px;padding:.1em .35em;font-size:.92em}
pre{background:#0f172a;color:#e2e8f0;padding:16px;border-radius:10px;overflow-x:auto}pre code{background:none;border:0;color:inherit;padding:0}
table{border-collapse:collapse;width:100%;margin:1em 0;display:block;overflow-x:auto}
th,td{border:1px solid var(--line);padding:8px 10px;text-align:left;vertical-align:top}th{background:var(--soft)}
blockquote{border-left:4px solid var(--teal);margin:1em 0;padding:.4em 1em;background:var(--soft);color:#334155}
img{max-width:100%;height:auto}hr{border:0;border-top:1px solid var(--line);margin:2em 0}
footer{color:var(--muted);border-top:1px solid var(--line);padding:16px 20px;font-size:.9rem;text-align:center}
@media(max-width:760px){.wrap{flex-direction:column}nav.side{position:static;flex:none;width:100%;padding-bottom:0}main{padding:16px}}
"""


def slugify(text):
    text = re.sub(r"<[^>]+>", "", text).lower()
    text = re.sub(r"[^a-z0-9]+", "-", text).strip("-")
    return text or "bagian"


def rewrite_link(url, src_rel, out_rel):
    """Tautan .md lokal -> .html relatif; eksternal dibiarkan."""
    if re.match(r"^(https?:|mailto:|#)", url):
        return url
    path, _, frag = url.partition("#")
    if not path:
        return url
    target = os.path.normpath(os.path.join(os.path.dirname(src_rel), path))
    if target in SRC_TO_OUT:
        dest = SRC_TO_OUT[target]
    elif target.startswith("docs/html/"):
        dest = target[len("docs/html/"):]
    elif target.endswith(".md") and os.path.isfile(os.path.join(ROOT, target)):
        name = os.path.basename(target)
        os.makedirs(os.path.join(OUT, "assets"), exist_ok=True)
        shutil.copyfile(os.path.join(ROOT, target), os.path.join(OUT, "assets", name))
        dest = "assets/" + name
    elif target.endswith(".md"):
        dest = target[:-3] + ".html"
        dest = os.path.relpath(os.path.join(ROOT, dest), os.path.join(ROOT, "docs"))
    else:
        # Aset lokal (gambar dsb): salin ke docs/html/assets bila ada.
        asset_src = os.path.join(ROOT, target)
        if os.path.isfile(asset_src):
            name = os.path.basename(target)
            os.makedirs(os.path.join(OUT, "assets"), exist_ok=True)
            shutil.copyfile(asset_src, os.path.join(OUT, "assets", name))
            dest = "assets/" + name
        else:
            return url
    rel = os.path.relpath(os.path.join(OUT, dest), os.path.dirname(os.path.join(OUT, out_rel)))
    return rel + ("#" + frag if frag else "")


def inline(text, src_rel, out_rel):
    # Kode inline dilindungi dari pemformatan lain.
    codes = []

    def stash(m):
        codes.append("<code>" + html.escape(m.group(1)) + "</code>")
        return "\x00%d\x00" % (len(codes) - 1)

    text = re.sub(r"`([^`]+)`", stash, text)
    text = html.escape(text)

    def img(m):
        alt, url = m.group(1), html.unescape(m.group(2))
        if re.match(r"^https?:", url):
            # Badge/gambar eksternal tidak dimuat offline: tampilkan teks.
            return '<span class="badge">[%s]</span>' % alt
        return '<img src="%s" alt="%s">' % (rewrite_link(url, src_rel, out_rel), alt)

    text = re.sub(r"!\[([^\]]*)\]\(([^)\s]+)\)", img, text)

    def link(m):
        label, url = m.group(1), html.unescape(m.group(2))
        return '<a href="%s">%s</a>' % (rewrite_link(url, src_rel, out_rel), label)

    text = re.sub(r"\[([^\]]+)\]\(([^)\s]+)\)", link, text)
    text = re.sub(r"\*\*([^*]+)\*\*", r"<strong>\1</strong>", text)
    text = re.sub(r"(?<!\*)\*([^*\n]+)\*(?!\*)", r"<em>\1</em>", text)
    text = re.sub(r"\x00(\d+)\x00", lambda m: codes[int(m.group(1))], text)
    return text


def render_md(md, src_rel, out_rel):
    lines = md.split("\n")
    out, i, title = [], 0, ""
    while i < len(lines):
        line = lines[i]
        if line.startswith("```"):
            buf = []
            i += 1
            while i < len(lines) and not lines[i].startswith("```"):
                buf.append(lines[i])
                i += 1
            i += 1
            out.append("<pre><code>%s</code></pre>" % html.escape("\n".join(buf)))
            continue
        m = re.match(r"^(#{1,6})\s+(.*)$", line)
        if m:
            level, text = len(m.group(1)), m.group(2).strip()
            if level == 1 and not title:
                title = re.sub(r"<[^>]+>", "", text)
            out.append('<h%d id="%s">%s</h%d>' % (level, slugify(text), inline(text, src_rel, out_rel), level))
            i += 1
            continue
        if re.match(r"^\s*(-{3,}|\*{3,})\s*$", line):
            out.append("<hr>")
            i += 1
            continue
        if line.startswith(">"):
            buf = []
            while i < len(lines) and lines[i].startswith(">"):
                buf.append(re.sub(r"^>\s?", "", lines[i]))
                i += 1
            out.append("<blockquote>%s</blockquote>" % render_md("\n".join(buf), src_rel, out_rel)[0])
            continue
        if re.match(r"^\|.*\|\s*$", line) and i + 1 < len(lines) and re.match(r"^\|[\s:|-]+\|\s*$", lines[i + 1]):
            head = [c.strip() for c in line.strip().strip("|").split("|")]
            i += 2
            rows = []
            while i < len(lines) and re.match(r"^\|.*\|\s*$", lines[i]):
                rows.append([c.strip() for c in lines[i].strip().strip("|").split("|")])
                i += 1
            th = "".join("<th>%s</th>" % inline(c, src_rel, out_rel) for c in head)
            trs = "".join(
                "<tr>%s</tr>" % "".join("<td>%s</td>" % inline(c, src_rel, out_rel) for c in r)
                for r in rows)
            out.append("<table><thead><tr>%s</tr></thead><tbody>%s</tbody></table>" % (th, trs))
            continue
        if re.match(r"^\s*([-*]|\d+\.)\s+", line):
            items, ordered = [], bool(re.match(r"^\s*\d+\.", line))
            while i < len(lines):
                m = re.match(r"^(\s*)([-*]|\d+\.)\s+(.*)$", lines[i])
                if m:
                    items.append((len(m.group(1)), m.group(3)))
                    i += 1
                elif lines[i].startswith("  ") and lines[i].strip() and items:
                    items[-1] = (items[-1][0], items[-1][1] + " " + lines[i].strip())
                    i += 1
                else:
                    break
            tag = "ol" if ordered else "ul"
            lis = "".join(
                '<li%s>%s</li>' % (' style="margin-left:%dpx"' % (indent * 8) if indent else "",
                                   inline(text, src_rel, out_rel))
                for indent, text in items)
            out.append("<%s>%s</%s>" % (tag, lis, tag))
            continue
        if not line.strip():
            i += 1
            continue
        buf = [line.strip()]
        i += 1
        while i < len(lines) and lines[i].strip() and not re.match(
                r"^(#{1,6}\s|```|>|\||\s*([-*]|\d+\.)\s+)", lines[i]):
            buf.append(lines[i].strip())
            i += 1
        out.append("<p>%s</p>" % inline(" ".join(buf), src_rel, out_rel))
    return "\n".join(out), title


def rel_href(from_out, to_out):
    return os.path.relpath(os.path.join(OUT, to_out), os.path.dirname(os.path.join(OUT, from_out)))


def page_html(src_rel, out_rel, lang, nav_title):
    with open(os.path.join(ROOT, src_rel), encoding="utf-8") as f:
        body, title = render_md(f.read(), src_rel, out_rel)
    title = title or nav_title
    nav = []
    for _, o, l, t in PAGES:
        if l == lang:
            cls = ' class="on"' if o == out_rel else ""
            nav.append('<a href="%s"%s>%s</a>' % (rel_href(out_rel, o), cls, html.escape(t)))
    pair = PAIRS.get(out_rel, "en/index.html" if lang == "id" else "index.html")
    id_href = rel_href(out_rel, out_rel if lang == "id" else pair)
    en_href = rel_href(out_rel, out_rel if lang == "en" else pair)
    home = rel_href(out_rel, "index.html" if lang == "id" else "en/index.html")
    return """<!doctype html>
<html lang="%s">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s — JuGoBlog</title>
<style>%s</style>
</head>
<body>
<header><a href="%s">JuGoBlog — CMS bikinan Junandia dari Golang</a>
<span class="lang"><a href="%s"%s>ID</a> | <a href="%s"%s>EN</a></span></header>
<div class="wrap">
<nav class="side">%s</nav>
<main>
%s
</main>
</div>
<footer>JuGoBlog · MIT License · Dokumentasi offline hasil generate dari Markdown (scripts/build-docs-html.py)</footer>
</body>
</html>
""" % (lang, html.escape(title), CSS, home,
       id_href, ' class="on"' if lang == "id" else "",
       en_href, ' class="on"' if lang == "en" else "",
       "\n".join(nav), body)


def main():
    missing = [s for s, _, _, _ in PAGES if not os.path.isfile(os.path.join(ROOT, s))]
    if missing:
        print("Sumber belum ada, dilewati:", ", ".join(missing), file=sys.stderr)
    if os.path.isdir(OUT):
        shutil.rmtree(OUT)
    os.makedirs(OUT)
    made = []
    for src, out, lang, nav_title in PAGES:
        if src in missing:
            continue
        dest = os.path.join(OUT, out)
        os.makedirs(os.path.dirname(dest), exist_ok=True)
        with open(dest, "w", encoding="utf-8") as f:
            f.write(page_html(src, out, lang, nav_title))
        made.append(out)
    print("Dibuat %d halaman di docs/html/: %s" % (len(made), ", ".join(made)))


if __name__ == "__main__":
    main()
