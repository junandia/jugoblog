# Atribusi Pihak Ketiga (Third-Party Notices)

JuGoBlog dilisensikan di bawah **MIT License** (lihat [LICENSE](LICENSE),
Copyright (c) 2026 Junandia). Komponen pihak ketiga yang dipakai JuGoBlog
tetap memakai lisensi masing-masing dan **tidak** ikut menjadi MIT. File ini
mencatat atribusi, copyright, dan kewajiban lisensi komponen tersebut.

Versi di bawah sesuai `go.mod`/`go.sum` dan aset vendored di
`web/static/adminlte/` (lihat `web/static/adminlte/README.md`) pada saat file
ini ditulis. Perbarui file ini setiap kali dependensi atau aset vendored
berubah versi.

## Ringkasan

| Komponen | Versi | Lisensi |
| --- | --- | --- |
| `github.com/go-sql-driver/mysql` | v1.11.0 | MPL-2.0 |
| `github.com/deepteams/webp` | v1.2.9 | MIT |
| `github.com/HugoSmits86/nativewebp` | v1.3.0 | MIT |
| `github.com/skip2/go-qrcode` | v0.0.0-20200617195104-da1b6568686e | MIT |
| `golang.org/x/crypto` | v0.62.0 | BSD-3-Clause (+ PATENTS) |
| `golang.org/x/image` | v0.49.0 | BSD-3-Clause (+ PATENTS) |
| `golang.org/x/net` | v0.65.0 | BSD-3-Clause (+ PATENTS) |
| `filippo.io/edwards25519` (indirect, via driver MySQL) | v1.2.0 | BSD-3-Clause |
| `golang.org/x/sys` (indirect, via `x/image/font`) | v0.51.0 | BSD-3-Clause (+ PATENTS) |
| `golang.org/x/text` (indirect, via `x/image/font`) | v0.45.0 | BSD-3-Clause (+ PATENTS) |
| Go standard library & runtime (build Go 1.26) | 1.26 | BSD-3-Clause (+ PATENTS) |
| AdminLTE (`admin-lte`, vendored) | 3.2.0 | MIT |
| Bootstrap (vendored, CSS di dalam `adminlte.min.css` + JS bundle) | 4.6.1 | MIT |
| Popper.js (ter-bundle di `bootstrap.bundle.min.js`) | 1.16.1 | MIT |
| jQuery (vendored) | 3.6.4 | MIT |
| Font Awesome Free (vendored) | 5.15.4 | Ikon CC BY 4.0, font SIL OFL 1.1, kode MIT |

## Dependensi Go

### github.com/go-sql-driver/mysql v1.11.0 — MPL-2.0

- Sumber: https://github.com/go-sql-driver/mysql
- Copyright: The Go-MySQL-Driver Authors (header file sumber, 2012–2022).
- Lisensi: Mozilla Public License Version 2.0 (file `LICENSE` di modulnya;
  teks lengkap juga di https://www.mozilla.org/MPL/2.0/).
- Notice Exhibit A MPL-2.0 yang melekat pada file sumbernya:

  > This Source Code Form is subject to the terms of the Mozilla Public
  > License, v. 2.0. If a copy of the MPL was not distributed with this file,
  > You can obtain one at http://mozilla.org/MPL/2.0/.

- Kewajiban penting (source availability): MPL-2.0 adalah copyleft per-file.
  JuGoBlog memakai driver ini **tanpa modifikasi** lewat `go.mod`. Bila
  mendistribusikan JuGoBlog dalam bentuk executable/binary yang memuat driver
  ini, penerima harus diberi tahu cara memperoleh Source Code Form driver
  tersebut (MPL-2.0 §3.2) — sumbernya tersedia di URL di atas pada tag
  `v1.11.0`, atau lewat `go mod download github.com/go-sql-driver/mysql`.
  Bila file berlisensi MPL diubah, file hasil ubahan itu harus tetap
  didistribusikan di bawah MPL-2.0 (§3.1). Kewajiban ini hanya menempel pada
  file driver MySQL, bukan pada kode JuGoBlog sendiri.

### github.com/deepteams/webp v1.2.9 — MIT

- Sumber: https://github.com/deepteams/webp
- Copyright (c) 2025 DeepTeams
- Encoder/decoder WebP lossy (VP8) dan lossless (VP8L) murni Go,
  nol dependensi, tanpa cgo. Teks MIT lengkap ada di bagian
  "Teks lisensi MIT" di bawah; copyright notice di atas wajib
  disertakan dalam setiap salinan/bagian substansial.

### github.com/HugoSmits86/nativewebp v1.3.0 — MIT

- Sumber: https://github.com/HugoSmits86/nativewebp
- Copyright (c) 2024 Hugo Smits
- Encoder WebP lossless (VP8L) murni Go. Teks MIT lengkap ada di bagian
  "Teks lisensi MIT" di bawah; copyright notice di atas wajib disertakan
  dalam setiap salinan/bagian substansial.

### github.com/skip2/go-qrcode v0.0.0-20200617195104-da1b6568686e — MIT

- Sumber: https://github.com/skip2/go-qrcode
  (commit `da1b6568686e89143e94f980a98bc2dbd5537f13`)
- Copyright (c) 2014 Tom Harwood
- Generator QR code untuk QR otpauth 2FA admin. Teks MIT lengkap ada di
  bagian "Teks lisensi MIT" di bawah; copyright notice di atas wajib
  disertakan dalam setiap salinan/bagian substansial.

### golang.org/x/crypto v0.62.0 — BSD-3-Clause

- Sumber: https://github.com/golang/crypto (modul `golang.org/x/crypto`)
- Copyright 2009 The Go Authors.
- Dipakai untuk bcrypt. Dilengkapi file `PATENTS` (Additional IP Rights
  Grant) dari proyek Go. Teks BSD-3-Clause lengkap ada di bagian
  "Teks lisensi BSD-3-Clause" di bawah.

### golang.org/x/image v0.49.0 — BSD-3-Clause

- Sumber: https://github.com/golang/image (modul `golang.org/x/image`)
- Copyright 2009 The Go Authors.
- Dipakai untuk resize gambar (`x/image/draw`) dan generator gambar OG
  otomatis kartu #66: font **Go Bold + Go Regular** ter-embed dari
  `x/image/font/gofont` (file TTF di dalam modul, di-render lewat
  `x/image/font/opentype`) — tidak ada file font pihak ketiga lain di
  repo. Dilengkapi file `PATENTS`
  (Additional IP Rights Grant) dari proyek Go. Teks BSD-3-Clause lengkap ada
  di bagian "Teks lisensi BSD-3-Clause" di bawah.

### golang.org/x/net v0.65.0 — BSD-3-Clause

- Sumber: https://github.com/golang/net (modul `golang.org/x/net`)
- Copyright 2009 The Go Authors.
- Dipakai untuk sanitasi HTML (`x/net/html`) dan auto-translate.
  Dilengkapi file `PATENTS` (Additional IP Rights Grant) dari proyek
  Go. Teks BSD-3-Clause lengkap ada di bagian "Teks lisensi
  BSD-3-Clause" di bawah.

### filippo.io/edwards25519 v1.2.0 — BSD-3-Clause (indirect)

- Sumber: https://github.com/FiloSottile/edwards25519
  (modul `filippo.io/edwards25519`)
- Copyright (c) 2009 The Go Authors. All rights reserved.
- Dependensi tidak langsung dari `github.com/go-sql-driver/mysql`.
  Teks BSD-3-Clause lengkap ada di bagian "Teks lisensi BSD-3-Clause" di
  bawah (varian modul ini menyebut "Google Inc." pada klausul ketiga).

### Go standard library & runtime — BSD-3-Clause

- Sumber: https://github.com/golang/go
- Copyright (c) 2009 The Go Authors. All rights reserved.
- Binary JuGoBlog dibangun dengan Go 1.26 (`go.mod`, `Dockerfile`) dan memuat
  standard library serta runtime Go, berlisensi BSD-3-Clause dilengkapi
  `PATENTS` (Additional IP Rights Grant) dari proyek Go.

## Aset vendored (panel admin)

Aset berikut di-vendor ke `web/static/adminlte/` dan ter-embed ke binary
(tanpa CDN). File lisensi aslinya ikut disimpan di folder yang sama:
`LICENSE` (AdminLTE), `LICENSE-bootstrap`, `LICENSE-jquery`, dan
`LICENSE-fontawesome`. Detail file yang diambil ada di
`web/static/adminlte/README.md`.

### AdminLTE 3.2.0 — MIT

- Sumber: https://github.com/ColorlibHQ/AdminLTE
  (paket npm `admin-lte` 3.2.0)
- Copyright (c) 2014-2021 ColorlibHQ (file `web/static/adminlte/LICENSE`;
  header `adminlte.min.js` menyebut Copyright 2014-2022 Colorlib).
- File: `css/adminlte.min.css`, `js/adminlte.min.js`.

### Bootstrap 4.6.1 — MIT

- Sumber: https://github.com/twbs/bootstrap (paket npm `bootstrap` 4.6.1)
- Copyright (c) 2011-2021 Twitter, Inc.
  Copyright (c) 2011-2021 The Bootstrap Authors
  (file `web/static/adminlte/LICENSE-bootstrap`)
- File: CSS Bootstrap 4.6.1 sudah termasuk di dalam `css/adminlte.min.css`;
  `js/bootstrap.bundle.min.js`.

### Popper.js 1.16.1 — MIT

- Sumber: paket npm `popper.js` 1.16.1
  (https://registry.npmjs.org/popper.js/-/popper.js-1.16.1.tgz), repo
  https://github.com/floating-ui/floating-ui (tag `v1.16.1`).
- Copyright (c) 2016 Federico Zivolo and contributors
- Ter-bundle di dalam `js/bootstrap.bundle.min.js` (bundle Bootstrap memang
  memuat Popper; header versi/copyright Popper ada di bundle tak-minified
  Bootstrap v4.6.1, dan `package-lock.json` Bootstrap v4.6.1 mengunci
  `popper.js` 1.16.1).

### jQuery 3.6.4 — MIT

- Sumber: https://github.com/jquery/jquery (paket npm `jquery` 3.6.4)
- Copyright OpenJS Foundation and other contributors, https://openjsf.org/
  (file `web/static/adminlte/LICENSE-jquery`)
- File: `js/jquery.min.js`.

### Font Awesome Free 5.15.4 — CC BY 4.0 / SIL OFL 1.1 / MIT

- Sumber: https://fontawesome.com (paket npm
  `@fortawesome/fontawesome-free` 5.15.4), repo
  https://github.com/FortAwesome/Font-Awesome
- Lisensi sesuai `web/static/adminlte/LICENSE-fontawesome` dan header file
  CSS-nya ("Font Awesome Free 5.15.4 by @fontawesome -
  https://fontawesome.com; License - https://fontawesome.com/license/free
  (Icons: CC BY 4.0, Fonts: SIL OFL 1.1, Code: MIT License)"):
  - **Ikon: CC BY 4.0** (https://creativecommons.org/licenses/by/4.0/) —
    berlaku untuk ikon dalam bentuk file SVG dan JS.
  - **Font: SIL OFL 1.1** (https://scripts.sil.org/OFL) — berlaku untuk
    ikon dalam bentuk file font web/desktop; yang di-vendor di sini adalah
    `webfonts/fa-solid-900.woff2` dan `webfonts/fa-regular-400.woff2`.
  - **Kode: MIT** — berlaku untuk file non-font dan non-ikon, termasuk CSS
    yang di-vendor (`css/fontawesome.min.css`, `css/solid.min.css`,
    `css/regular.min.css`).
- Atribusi diwajibkan oleh ketiga lisensi tersebut; komentar atribusi yang
  sudah tertanam di file Font Awesome tidak boleh dihapus. Ikon brand adalah
  merek dagang pemiliknya masing-masing dan tidak menunjukkan endorsement.

## Teks lisensi MIT

Berlaku untuk komponen MIT di atas, masing-masing dengan copyright notice
yang tercantum pada entrinya (dan pada file lisensi vendored untuk aset
admin). Syaratnya: copyright notice dan permission notice berikut wajib
disertakan dalam semua salinan atau bagian substansial perangkat lunak.

> Permission is hereby granted, free of charge, to any person obtaining a copy
> of this software and associated documentation files (the "Software"), to deal
> in the Software without restriction, including without limitation the rights
> to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
> copies of the Software, and to permit persons to whom the Software is
> furnished to do so, subject to the following conditions:
>
> The above copyright notice and this permission notice shall be included in
> all copies or substantial portions of the Software.
>
> THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
> IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
> FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
> AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
> LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
> OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
> SOFTWARE.

## Teks lisensi BSD-3-Clause

Berlaku untuk `golang.org/x/crypto`, `golang.org/x/image`, `golang.org/x/net`,
`golang.org/x/sys`, `golang.org/x/text` (keduanya indirect via
`x/image/font` untuk generator gambar OG kartu #66),
`filippo.io/edwards25519`, dan Go standard library/runtime, masing-masing
dengan copyright notice pada entrinya. (File `LICENSE` x/crypto, x/image, dan x/net
menulis "Copyright 2009 The Go Authors." dan menyebut "Google LLC" pada
klausul ketiga; edwards25519 dan Go menulis "Copyright (c) 2009 The Go
Authors. All rights reserved." dan menyebut "Google Inc.")

> Redistribution and use in source and binary forms, with or without
> modification, are permitted provided that the following conditions are
> met:
>
>    * Redistributions of source code must retain the above copyright
> notice, this list of conditions and the following disclaimer.
>    * Redistributions in binary form must reproduce the above copyright
> notice, this list of conditions and the following disclaimer in the
> documentation and/or other materials provided with the distribution.
>    * Neither the name of Google LLC nor the names of its
> contributors may be used to endorse or promote products derived from
> this software without specific prior written permission.
>
> THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND CONTRIBUTORS
> "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES, INCLUDING, BUT NOT
> LIMITED TO, THE IMPLIED WARRANTIES OF MERCHANTABILITY AND FITNESS FOR
> A PARTICULAR PURPOSE ARE DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT
> OWNER OR CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
> SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT NOT
> LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES; LOSS OF USE,
> DATA, OR PROFITS; OR BUSINESS INTERRUPTION) HOWEVER CAUSED AND ON ANY
> THEORY OF LIABILITY, WHETHER IN CONTRACT, STRICT LIABILITY, OR TORT
> (INCLUDING NEGLIGENCE OR OTHERWISE) ARISING IN ANY WAY OUT OF THE USE
> OF THIS SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.

## Di luar cakupan file ini

MariaDB, Nginx, dan sistem operasi/image runtime (mis. Alpine pada
`Dockerfile`) adalah layanan/platform eksternal yang tidak didistribusikan
sebagai bagian dari source/binary JuGoBlog; masing-masing memakai lisensinya
sendiri. Bila mendistribusikan image Docker JuGoBlog, patuhi juga lisensi
paket-paket di dalam image tersebut.
