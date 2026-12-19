# Kontribusi / Contributing

## Bahasa Indonesia

Alur branch JuGoBlog:

- **`main`** — rilis stabil dan branch default. `main` hanya disentuh saat
  rilis (atau hotfix darurat); fitur dan perbaikan biasa tidak pernah
  di-commit/di-push langsung ke `main`, dan `dev` tidak disinkronkan ke
  `main` di luar rilis. Tag rilis (`vX.Y.Z`) dibuat dari `main`; workflow
  Docker dan GitHub Release berjalan dari tag itu.
- **`dev`** — branch pengembangan dan sumber deploy staging. Semua fitur
  dan perbaikan baru commit + push ke `dev` saja (branch fitur
  `fitur/<nama>` atau `fix/<nama>` dari `dev`, lalu pull request ke `dev`),
  dan staging di-deploy dari `dev`.
- **Rilis** — merge `dev` ke `main`, naikkan `VERSION`, buat tag `vX.Y.Z`
  di `main`, terbitkan GitHub Release beserta asset binary dan checksum.
- **Hotfix** — branch `fix/<nama>` dari `main`, merge ke `main` untuk rilis
  patch, lalu merge balik `main` ke `dev` agar perbaikan tidak hilang.

Sebelum mengirim perubahan: jalankan `gofmt`, `go vet ./...`, dan
`go test ./...`. Dokumentasi dwibahasa: perubahan docs bahasa Indonesia
di `docs/` disertai versi Inggrisnya di `docs/en/`, lalu generate ulang
HTML offline dengan `python3 scripts/build-docs-html.py`.

## English

JuGoBlog branch flow:

- **`main`** — stable releases and the default branch. `main` is only
  touched at release time (or for an emergency hotfix); ordinary features
  and fixes are never committed/pushed directly to `main`, and `dev` is not
  synced into `main` outside a release. Release tags (`vX.Y.Z`) are created
  from `main`; the Docker workflow and GitHub Releases run from those tags.
- **`dev`** — the development branch and the source for staging deploys.
  All new features and fixes are committed and pushed to `dev` only
  (feature branches `fitur/<name>` or `fix/<name>` from `dev`, then a pull
  request into `dev`), and staging is deployed from `dev`.
- **Releases** — merge `dev` into `main`, bump `VERSION`, tag `vX.Y.Z` on
  `main`, and publish the GitHub Release with binary assets and checksums.
- **Hotfixes** — branch `fix/<name>` from `main`, merge into `main` for a
  patch release, then merge `main` back into `dev` so the fix is not lost.

Before submitting changes, run `gofmt`, `go vet ./...`, and
`go test ./...`. Documentation is bilingual: Indonesian docs in `docs/`
come with their English counterparts in `docs/en/`; regenerate the
offline HTML with `python3 scripts/build-docs-html.py` afterwards.
