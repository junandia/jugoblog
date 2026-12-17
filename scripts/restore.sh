#!/usr/bin/env bash
# Restore backup JuGoBlog (hasil scripts/backup.sh) ke container database
# BERSIH. Ditujukan untuk uji restore dan pemulihan staging — bukan untuk
# menimpa database yang sedang dipakai tanpa pikir panjang.
#
# Cara pakai di server:
#   CONFIRM=ya ./scripts/restore.sh /path/ke/jugoblog-backup-YYYYMMDD-HHMMSS.tar.gz
#
# Environment:
#   CONFIRM                WAJIB bernilai persis "ya", selain itu skrip menolak jalan.
#   RESTORE_DB_CONTAINER   container database tujuan
#                          (default: jugoblog-db-restore — container bersih
#                          khusus uji restore; container harus sudah berjalan)
#   RESTORE_DB_NAME        nama database tujuan (default: dari environment
#                          container tujuan, MARIADB_DATABASE/MYSQL_DATABASE)
#   RESTORE_DB_USER        user database tujuan (default: dari environment
#                          container tujuan)
#   RESTORE_UPLOADS_DIR    bila diisi, isi uploads/ dari arsip disalin ke
#                          folder ini (file bernama sama ditimpa, file lain
#                          tidak dihapus — pakai folder bersih).
#                          Bila kosong, uploads tidak disentuh.
#
# Pengaman:
#   - menolak jalan tanpa argumen file backup;
#   - menolak jalan tanpa CONFIRM=ya;
#   - menolak container WordPress live (junandia-blog-db dan sejenisnya) —
#     restore JuGoBlog tidak akan pernah menimpa database WordPress;
#   - password tidak pernah dicetak; kredensial dibaca dari environment
#     di dalam container tujuan.
#
# Catatan: dump dari backup.sh tidak berisi CREATE DATABASE/USE, jadi data
# masuk ke database tujuan di atas. Tabel yang sudah ada di database tujuan
# akan ditimpa oleh isi dump (DROP TABLE IF EXISTS dari mariadb-dump) —
# itulah sebabnya tujuannya harus container/database bersih.
set -euo pipefail
umask 077

BACKUP_FILE="${1:-}"
RESTORE_DB_CONTAINER="${RESTORE_DB_CONTAINER:-jugoblog-db-restore}"
RESTORE_DB_NAME="${RESTORE_DB_NAME:-}"
RESTORE_DB_USER="${RESTORE_DB_USER:-}"
RESTORE_UPLOADS_DIR="${RESTORE_UPLOADS_DIR:-}"

if [ -z "$BACKUP_FILE" ]; then
  echo "Cara pakai: CONFIRM=ya $0 <file-backup.tar.gz>" >&2
  exit 1
fi

if [ "${CONFIRM:-}" != "ya" ]; then
  echo "DITOLAK: restore menimpa isi database tujuan." >&2
  echo "Jalankan ulang dengan CONFIRM=ya bila memang yakin:" >&2
  echo "  CONFIRM=ya $0 $BACKUP_FILE" >&2
  exit 1
fi

# Pengaman terpenting: jangan pernah menimpa database WordPress live.
case "$RESTORE_DB_CONTAINER" in
  junandia-blog-db|junandia-blog-*|*wordpress*)
    echo "DITOLAK: RESTORE_DB_CONTAINER='$RESTORE_DB_CONTAINER' adalah/tampak" >&2
    echo "seperti container WordPress live. Restore JuGoBlog tidak boleh" >&2
    echo "menimpa database WordPress." >&2
    exit 1
    ;;
esac

if [ ! -f "$BACKUP_FILE" ]; then
  echo "File backup '$BACKUP_FILE' tidak ditemukan." >&2
  exit 1
fi

command -v docker >/dev/null 2>&1 || { echo "docker tidak ditemukan di PATH." >&2; exit 1; }

if [ "$(docker inspect -f '{{.State.Running}}' "$RESTORE_DB_CONTAINER" 2>/dev/null || echo false)" != "true" ]; then
  echo "Container tujuan '$RESTORE_DB_CONTAINER' tidak berjalan." >&2
  echo "Siapkan dulu container MariaDB bersih dengan nama itu (atau set" >&2
  echo "RESTORE_DB_CONTAINER), lalu ulangi." >&2
  exit 1
fi

# Verifikasi checksum bila file .sha256 pendamping ada.
if [ -f "${BACKUP_FILE}.sha256" ] && command -v sha256sum >/dev/null 2>&1; then
  echo "Memverifikasi checksum..."
  (cd "$(dirname "$BACKUP_FILE")" && sha256sum -c "$(basename "$BACKUP_FILE").sha256")
fi

WORK_DIR="$(mktemp -d)"
trap 'rm -rf "$WORK_DIR"' EXIT

echo "Membuka arsip '$BACKUP_FILE'..."
tar -xzf "$BACKUP_FILE" -C "$WORK_DIR"

if [ ! -s "$WORK_DIR/database.sql" ]; then
  echo "Arsip tidak berisi database.sql yang valid. Restore dibatalkan." >&2
  exit 1
fi
[ -f "$WORK_DIR/manifest.txt" ] && cat "$WORK_DIR/manifest.txt"

echo "Restore database ke container '$RESTORE_DB_CONTAINER'..."
# Nama database/user: RESTORE_DB_NAME/RESTORE_DB_USER bila diisi, selain itu
# dari environment container tujuan. Password selalu dari environment
# container tujuan dan tidak dicetak.
docker exec -i \
  -e "TARGET_DB=$RESTORE_DB_NAME" \
  -e "TARGET_USER=$RESTORE_DB_USER" \
  "$RESTORE_DB_CONTAINER" sh -c '
    set -eu
    db="${TARGET_DB:-${MARIADB_DATABASE:-${MYSQL_DATABASE:-}}}"
    user="${TARGET_USER:-${MARIADB_USER:-${MYSQL_USER:-root}}}"
    pass="${MARIADB_PASSWORD:-${MYSQL_PASSWORD:-${MARIADB_ROOT_PASSWORD:-${MYSQL_ROOT_PASSWORD:-}}}}"
    if [ -z "$db" ]; then
      echo "Nama database tujuan tidak diketahui (set RESTORE_DB_NAME atau MARIADB_DATABASE di container)." >&2
      exit 1
    fi
    MYSQL_PWD="$pass" exec mariadb --user="$user" --default-character-set=utf8mb4 "$db"
  ' < "$WORK_DIR/database.sql"

echo "Verifikasi: menghitung tabel hasil restore..."
TABLE_COUNT="$(docker exec \
  -e "TARGET_DB=$RESTORE_DB_NAME" \
  -e "TARGET_USER=$RESTORE_DB_USER" \
  "$RESTORE_DB_CONTAINER" sh -c '
    set -eu
    db="${TARGET_DB:-${MARIADB_DATABASE:-${MYSQL_DATABASE:-}}}"
    user="${TARGET_USER:-${MARIADB_USER:-${MYSQL_USER:-root}}}"
    pass="${MARIADB_PASSWORD:-${MYSQL_PASSWORD:-${MARIADB_ROOT_PASSWORD:-${MYSQL_ROOT_PASSWORD:-}}}}"
    MYSQL_PWD="$pass" exec mariadb --user="$user" --batch --skip-column-names \
      -e "SELECT COUNT(*) FROM information_schema.tables WHERE table_schema = DATABASE();" "$db"
  ')"
echo "Jumlah tabel di database tujuan: $TABLE_COUNT"
if [ "$TABLE_COUNT" = "0" ]; then
  echo "PERINGATAN: tidak ada tabel hasil restore — periksa isi backup." >&2
  exit 1
fi

if [ -n "$RESTORE_UPLOADS_DIR" ]; then
  case "$RESTORE_UPLOADS_DIR" in
    /|/opt/junandia*|*wordpress*|*wp-content*)
      echo "DITOLAK: RESTORE_UPLOADS_DIR='$RESTORE_UPLOADS_DIR' berbahaya/tampak" >&2
      echo "milik WordPress. Database sudah ter-restore, uploads tidak disalin." >&2
      exit 1
      ;;
  esac
  if [ -d "$WORK_DIR/uploads" ]; then
    echo "Menyalin uploads ke '$RESTORE_UPLOADS_DIR'..."
    mkdir -p "$RESTORE_UPLOADS_DIR"
    cp -a "$WORK_DIR/uploads/." "$RESTORE_UPLOADS_DIR/"
  else
    echo "Arsip tidak berisi folder uploads/ — dilewati."
  fi
else
  echo "RESTORE_UPLOADS_DIR kosong — uploads tidak disentuh."
  echo "Isi uploads/ dari arsip bisa disalin manual bila diperlukan."
fi

echo "Selesai. Restore masuk ke container '$RESTORE_DB_CONTAINER'."
echo "WordPress live tidak disentuh sama sekali oleh skrip ini."
