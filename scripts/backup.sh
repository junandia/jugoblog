#!/usr/bin/env bash
# Backup JuGoBlog staging dalam satu perintah:
#   dump database (container jugoblog-db-staging) + arsip folder uploads
#   -> satu file .tar.gz bertimestamp + file .sha256 pendamping.
#
# Cara pakai di server:
#   ./scripts/backup.sh [folder-tujuan]
#   BACKUP_DIR=/opt/jugoblog-staging/backups ./scripts/backup.sh
#
# Environment yang bisa diubah:
#   BACKUP_DIR    folder tujuan (default: ./backups; argumen menang atas env)
#   DB_CONTAINER  container database (default: jugoblog-db-staging)
#   UPLOADS_DIR   folder uploads di host
#                 (default: /opt/jugoblog-staging/uploads, sama dengan
#                 bind mount di deploy/docker-compose.staging.yml)
#
# Password database TIDAK pernah dicetak dan tidak perlu diketahui skrip
# ini: dump dijalankan di dalam container memakai environment yang sudah
# ada di container itu (MARIADB_USER/MARIADB_PASSWORD/MARIADB_DATABASE,
# atau alias MYSQL_*). Arsip hasil berisi dump database, jadi izinnya
# dibuat 600 — perlakukan seperti data sensitif, simpan salinan di luar
# server.
set -euo pipefail
umask 077

BACKUP_DIR="${1:-${BACKUP_DIR:-./backups}}"
DB_CONTAINER="${DB_CONTAINER:-jugoblog-db-staging}"
UPLOADS_DIR="${UPLOADS_DIR:-/opt/jugoblog-staging/uploads}"

# Pengaman: skrip ini hanya untuk JuGoBlog, jangan sampai menyentuh
# database WordPress live.
case "$DB_CONTAINER" in
  junandia-blog-db|junandia-blog-*|*wordpress*)
    echo "DITOLAK: DB_CONTAINER='$DB_CONTAINER' terlihat seperti WordPress live." >&2
    echo "Skrip backup ini hanya untuk database JuGoBlog." >&2
    exit 1
    ;;
esac

command -v docker >/dev/null 2>&1 || { echo "docker tidak ditemukan di PATH." >&2; exit 1; }

if [ "$(docker inspect -f '{{.State.Running}}' "$DB_CONTAINER" 2>/dev/null || echo false)" != "true" ]; then
  echo "Container database '$DB_CONTAINER' tidak berjalan. Backup dibatalkan." >&2
  exit 1
fi

if [ ! -d "$UPLOADS_DIR" ]; then
  echo "Folder uploads '$UPLOADS_DIR' tidak ada. Backup dibatalkan" >&2
  echo "(set UPLOADS_DIR ke folder uploads yang benar bila lokasinya beda)." >&2
  exit 1
fi

mkdir -p "$BACKUP_DIR"

TIMESTAMP="$(date +%Y%m%d-%H%M%S)"
ARCHIVE_NAME="jugoblog-backup-${TIMESTAMP}.tar.gz"
ARCHIVE_PATH="${BACKUP_DIR}/${ARCHIVE_NAME}"

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT
mkdir -p "$WORK_DIR/uploads"

echo "Dump database dari container '$DB_CONTAINER'..."
# Kredensial dibaca dari environment di DALAM container; MYSQL_PWD dipakai
# agar password tidak muncul di daftar proses. Nama database/user mengikuti
# environment container (MARIADB_* atau MYSQL_*).
docker exec "$DB_CONTAINER" sh -c '
  set -eu
  db="${MARIADB_DATABASE:-${MYSQL_DATABASE:-}}"
  user="${MARIADB_USER:-${MYSQL_USER:-root}}"
  pass="${MARIADB_PASSWORD:-${MYSQL_PASSWORD:-${MARIADB_ROOT_PASSWORD:-${MYSQL_ROOT_PASSWORD:-}}}}"
  if [ -z "$db" ]; then
    echo "Nama database tidak ditemukan di environment container (MARIADB_DATABASE/MYSQL_DATABASE)." >&2
    exit 1
  fi
  MYSQL_PWD="$pass" exec mariadb-dump \
    --user="$user" \
    --single-transaction \
    --routines --triggers --events \
    --default-character-set=utf8mb4 \
    "$db"
' > "$WORK_DIR/database.sql"

if [ ! -s "$WORK_DIR/database.sql" ]; then
  echo "Hasil dump kosong — backup dibatalkan, arsip tidak dibuat." >&2
  exit 1
fi

echo "Menyalin uploads dari '$UPLOADS_DIR'..."
cp -a "$UPLOADS_DIR/." "$WORK_DIR/uploads/"

# Manifest kecil agar arsip bisa dikenali tanpa dibuka isinya.
# Sengaja TIDAK berisi password atau kredensial apa pun.
{
  echo "JuGoBlog backup"
  echo "dibuat: $(date -Is)"
  echo "container database: $DB_CONTAINER"
  echo "folder uploads: $UPLOADS_DIR"
  echo "isi: database.sql + uploads/"
} > "$WORK_DIR/manifest.txt"

echo "Membuat arsip '$ARCHIVE_PATH'..."
tar -czf "$ARCHIVE_PATH" -C "$WORK_DIR" manifest.txt database.sql uploads
chmod 600 "$ARCHIVE_PATH"

if command -v sha256sum >/dev/null 2>&1; then
  (cd "$BACKUP_DIR" && sha256sum "$ARCHIVE_NAME" > "${ARCHIVE_NAME}.sha256")
  chmod 600 "${ARCHIVE_PATH}.sha256"
fi

echo "Selesai: $ARCHIVE_PATH"
echo "Uji restore berkala ke container bersih dengan scripts/restore.sh —"
echo "backup yang belum pernah diuji restore belum terbukti bisa dipakai."
