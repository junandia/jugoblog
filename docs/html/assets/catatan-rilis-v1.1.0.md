# JuGoBlog v1.1.0

Rilis minor **JuGoBlog** — CMS bikinan Junandia dari Golang.

## Yang baru sejak v1.0.1

- **Dwibahasa ID/EN**: artikel berpasangan di `/en/`, hreflang hanya bila
  pasangan terbit, README.en + docs/en + dokumentasi HTML offline.
- **Terjemahan otomatis**: tombol membuat draft pasangan EN (tidak pernah
  auto-publish) via MyMemory/LibreTranslate/DeepL/Google.
- **Keamanan & RBAC**: sanitasi HTML allowlist, peran admin/editor/author
  ditegakkan server-side di web UI, REST API, dan MCP; menu Pengguna &
  Role; validasi `canonical_url` (hanya http/https atau path relatif).
- **Komentar + anti-spam + moderasi**, **analytics internal + A/B
  judul/thumbnail**, **newsletter double opt-in + share terjadwal**.
- **Membership/paywall + landing page/kupon**, **katalog produk
  Lynk.id + donasi**.
- **REST API v1 ber-scope token + webhook/plugin terbatas** dan
  **server MCP untuk agent AI** (HTTP `/mcp` + stdio, 27 tools ber-scope
  RBAC).
- **Import/export portabel + PWA offline**, **tema bawaan + Editor
  CSS & HTML kustom**, **SEO checker editor + saran internal link**,
  **monitoring internal + alert webhook**.

Rilis ini sudah melewati pentest staging dan retest independen:
temuan High/Medium/Low yang dilaporkan (RBAC REST API, token installer
lama, `canonical_url` javascript:) dinyatakan tertutup tanpa release
blocker.

## Cara install singkat

1. Siapkan database MariaDB/MySQL kosong dan user-nya.
2. Unduh binary sesuai sistem operasi dari asset release ini
   (`jugoblog-linux-amd64` atau `jugoblog-windows-amd64.exe`), lalu
   verifikasi dengan `checksums.txt` (`sha256sum -c checksums.txt`).
3. Jalankan binary-nya, misalnya `./jugoblog-linux-amd64`.
4. Buka `http://localhost:8080/install/` di browser, ikuti wizard:
   koneksi database → akun admin → selesai.

Panduan lengkap ada di `docs/instalasi.md` di repo ini. Paket npm
`jugoblog` dan Composer `junandia/jugoblog` versi 1.1.0 sudah disiapkan
di repo dan menyusul diterbitkan pemilik; sampai itu terbit, registry
masih menyajikan v1.0.1. Image Docker/GHCR juga belum diterbitkan.

## Asset dan checksum

| Asset | Ukuran | SHA256 |
| --- | --- | --- |
| `jugoblog-linux-amd64` | 13.217.944 byte | `1c4d734bbbeb537c0ba23d4aaf62ee12661eaa920d9549a44abd6554bb8335b6` |
| `jugoblog-windows-amd64.exe` | 13.693.952 byte | `e8206aa3af3801d5f66cde1831478c052cd9bd680a549945dc32659fa0830d83` |
| `checksums.txt` | 180 byte | — (berisi checksum kedua binary di atas) |

Binary dibangun dengan Go 1.23, `CGO_ENABLED=0`, `-trimpath`, versi
1.1.0 (`./jugoblog-linux-amd64 -version` → `1.1.0`).

## Upgrade dari 1.0.1

Dari admin: menu **Sistem** → **Cek Update** → **Upgrade ke v1.1.0**,
masukkan ulang password admin. Data dan konfigurasi tidak diubah;
migration berjalan otomatis saat start. Tetap disarankan backup
database dulu sebelum upgrade.

## Lisensi

MIT License (Copyright © 2026 Junandia, lihat `LICENSE`). Atribusi
pihak ketiga ada di `THIRD-PARTY-NOTICES.md`.

---

# JuGoBlog v1.1.0 (English)

A minor release of **JuGoBlog** — a CMS built by Junandia in Go.

## What's new since v1.0.1

- **Bilingual ID/EN**: paired articles under `/en/`, hreflang only when
  the pair is published, README.en + docs/en + offline HTML docs.
- **Auto-translate**: creates a paired EN draft (never auto-publishes)
  via MyMemory/LibreTranslate/DeepL/Google.
- **Security & RBAC**: allowlist HTML sanitization, admin/editor/author
  roles enforced server-side across the web UI, REST API, and MCP;
  Users & Roles menu; `canonical_url` validation (http/https or
  relative paths only).
- **Comments + anti-spam + moderation**, **internal analytics + A/B
  title/thumbnail**, **newsletter double opt-in + scheduled sharing**.
- **Membership/paywall + landing pages/coupons**, **Lynk.id product
  catalog + donations**.
- **Scoped-token REST API v1 + limited webhooks/plugins** and an
  **MCP server for AI agents** (HTTP `/mcp` + stdio, 27 RBAC-scoped
  tools).
- **Portable import/export + offline PWA**, **built-in themes + custom
  CSS & HTML editor**, **editor SEO checker + internal-link
  suggestions**, **internal monitoring + webhook alerts**.

This release went through a staging pentest and an independent retest:
the reported High/Medium/Low findings (REST API RBAC, legacy installer
token, `canonical_url` javascript:) were declared closed with no
release blocker.

## Quick install

1. Prepare an empty MariaDB/MySQL database and user.
2. Download the binary for your OS from this release's assets
   (`jugoblog-linux-amd64` or `jugoblog-windows-amd64.exe`) and verify
   it with `checksums.txt` (`sha256sum -c checksums.txt`).
3. Run the binary, e.g. `./jugoblog-linux-amd64`.
4. Open `http://localhost:8080/install/` and follow the wizard:
   database connection → admin account → done.

Full guide: `docs/en/` in this repo. The npm `jugoblog` and Composer
`junandia/jugoblog` 1.1.0 packages are prepared in the repo and will be
published by the owner; until then the registries still serve v1.0.1.
The Docker/GHCR image is not published yet either.

## Upgrade from 1.0.1

In admin: **System** → **Check for updates** → **Upgrade to v1.1.0**,
re-enter the admin password. Data and configuration are preserved;
migrations run automatically on start. Back up your database first.

## License

MIT License (Copyright © 2026 Junandia, see `LICENSE`). Third-party
attributions are in `THIRD-PARTY-NOTICES.md`.
