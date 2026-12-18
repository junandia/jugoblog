#!/bin/sh
# Entrypoint Docker JuGoBlog: binary persisten + supervisor rollback.
#
# Image membawa binary di /app/jugoblog, tetapi yang dijalankan adalah
# binary persisten di $DATA_DIR/bin/jugoblog (volume /data), supaya
# upgrade satu klik dari admin bertahan saat container di-recreate:
#
#   - Belum ada binary persisten  -> salin dari image.
#   - Versi image lebih baru dari persisten (bandingkan -version)
#     -> salin dari image (operator memang deploy image baru).
#   - Persisten lebih baru/sama (hasil upgrade satu klik) -> dipertahankan.
#
# Supervisor: proses app dijalankan sebagai child dan ditunggu. Bila
# app keluar selagi penanda $DATA_DIR/upgrade-pending.json masih ada,
# berarti binary baru gagal start/health sebelum terbukti sehat:
# binary lama dipulihkan dari backup di penanda, penanda dihapus,
# file hasil ditulis untuk audit, lalu binary lama dijalankan lagi.
# Ini menutup kasus binary baru yang bahkan tidak bisa start (proses
# Go tidak pernah jalan sehingga rollback di dalam app tidak terjadi).
# Watchdog tambahan: penanda pending yang umurnya melewati
# UPGRADE_ENTRYPOINT_TIMEOUT_SECONDS (default 120) sementara /healthz
# tidak OK dan app masih jalan (hang) -> app dimatikan dan rollback
# yang sama dilakukan. Tanpa penanda, exit code app diteruskan apa
# adanya (restart policy Docker yang memutuskan).
set -u

DATA_DIR=${DATA_DIR:-/data}
IMAGE_BIN=${JUGOBLOG_IMAGE_BIN:-/app/jugoblog}
BIN_DIR="$DATA_DIR/bin"
PERSIST_BIN="$BIN_DIR/jugoblog"
PENDING="$DATA_DIR/upgrade-pending.json"
RESULT="$DATA_DIR/upgrade-last-result.json"
TIMEOUT=${UPGRADE_ENTRYPOINT_TIMEOUT_SECONDS:-120}

mkdir -p "$BIN_DIR"

# ver_gt A B: sukses (0) bila versi A > B. Semver sederhana x.y.z,
# suffix prerelease diabaikan (cukup untuk memilih binary image).
ver_gt() {
  a=$(printf '%s' "$1" | sed 's/^v//; s/-.*//; s/+.*//')
  b=$(printf '%s' "$2" | sed 's/^v//; s/-.*//; s/+.*//')
  ai=1
  while [ "$ai" -le 3 ]; do
    av=$(printf '%s' "$a" | cut -d. -f"$ai"); av=${av:-0}
    bv=$(printf '%s' "$b" | cut -d. -f"$ai"); bv=${bv:-0}
    case $av in ''|*[!0-9]*) av=0;; esac
    case $bv in ''|*[!0-9]*) bv=0;; esac
    if [ "$av" -gt "$bv" ]; then return 0; fi
    if [ "$av" -lt "$bv" ]; then return 1; fi
    ai=$((ai + 1))
  done
  return 1
}

install_image_binary() {
  tmp="$BIN_DIR/.jugoblog-image-$$"
  cp "$IMAGE_BIN" "$tmp" && chmod 755 "$tmp" && mv "$tmp" "$PERSIST_BIN"
}

image_ver=$("$IMAGE_BIN" -version 2>/dev/null || echo 0.0.0)
if [ ! -x "$PERSIST_BIN" ]; then
  echo "entrypoint: memasang binary persisten $image_ver ke $PERSIST_BIN"
  install_image_binary
else
  persist_ver=$("$PERSIST_BIN" -version 2>/dev/null || echo "")
  if [ -z "$persist_ver" ] && [ -f "$PENDING" ]; then
    # Binary persisten rusak dan ada upgrade pending: jangan timpa
    # dengan image dulu, supervisor di bawah yang rollback dari
    # backup agar audit + versi lama persis terjaga.
    echo "entrypoint: binary persisten tidak menjawab -version dan ada upgrade pending; rollback via supervisor"
  elif ver_gt "$image_ver" "${persist_ver:-0.0.0}"; then
    echo "entrypoint: image $image_ver lebih baru dari persisten ${persist_ver:-tidak diketahui}; memasang binary image"
    install_image_binary
  else
    echo "entrypoint: memakai binary persisten ${persist_ver:-tidak diketahui} (image $image_ver)"
  fi
fi

# json_field FILE KEY: ambil nilai string sederhana dari JSON penanda
# (format ditulis internal/upgrade, path tanpa karakter escape rumit).
json_field() {
  sed -n "s/.*\"$2\"[[:space:]]*:[[:space:]]*\"\([^\"]*\)\".*/\1/p" "$1" | head -n 1
}

# rollback_pending REASON: pulihkan binary lama dari backup penanda,
# hapus penanda, tulis file hasil untuk audit app berikutnya.
rollback_pending() {
  reason=$1
  backup=$(json_field "$PENDING" backup_binary)
  from=$(json_field "$PENDING" from_version)
  to=$(json_field "$PENDING" to_version)
  user=$(json_field "$PENDING" username)
  echo "entrypoint: ROLLBACK upgrade $from -> $to: $reason"
  if [ -n "$backup" ] && [ -f "$backup" ]; then
    tmp="$BIN_DIR/.jugoblog-rollback-$$"
    if cp "$backup" "$tmp" && chmod 755 "$tmp" && mv "$tmp" "$PERSIST_BIN"; then
      echo "entrypoint: binary lama dipulihkan dari $backup"
    else
      echo "entrypoint: GAGAL memulihkan binary lama dari $backup" >&2
      rm -f "$tmp"
    fi
  else
    echo "entrypoint: backup binary tidak ditemukan ($backup); memasang binary image $image_ver" >&2
    install_image_binary
  fi
  rm -f "$PENDING"
  # JSON hasil ditulis manual; nilai berasal dari penanda app sendiri.
  printf '{"action":"system.upgrade_rollback","from_version":"%s","to_version":"%s","username":"%s","reason":"%s","at":"%s"}\n' \
    "$from" "$to" "$user" "$reason" "$(date -u +%Y-%m-%dT%H:%M:%SZ)" > "$RESULT.tmp" \
    && chmod 600 "$RESULT.tmp" && mv "$RESULT.tmp" "$RESULT"
}

stopping=0
child=""
trap 'stopping=1; [ -n "$child" ] && kill -TERM "$child" 2>/dev/null' TERM INT

while :; do
  "$PERSIST_BIN" "$@" &
  child=$!
  # Tunggu child sambil watchdog penanda pending.
  while kill -0 "$child" 2>/dev/null; do
    if [ "$stopping" -eq 0 ] && [ -f "$PENDING" ]; then
      now=$(date +%s)
      mtime=$(stat -c %Y "$PENDING" 2>/dev/null || echo "$now")
      age=$((now - mtime))
      if [ "$age" -gt "$TIMEOUT" ]; then
        if wget -q -O /dev/null "http://127.0.0.1:${APP_PORT:-8080}/healthz" 2>/dev/null; then
          # Sehat tetapi penanda belum bersih: beri app kesempatan
          # membersihkannya sendiri, jangan bunuh proses sehat.
          touch "$PENDING"
        else
          echo "entrypoint: upgrade pending ${age}s dan /healthz tidak OK; mematikan binary baru untuk rollback"
          kill -TERM "$child" 2>/dev/null
          sleep 3
          kill -KILL "$child" 2>/dev/null
          break
        fi
      fi
    fi
    sleep 2
  done
  wait "$child" 2>/dev/null
  code=$?
  child=""
  if [ "$stopping" -eq 1 ]; then
    exit "$code"
  fi
  if [ -f "$PENDING" ]; then
    rollback_pending "binary baru keluar (kode $code) sebelum terbukti sehat (entrypoint)"
    continue
  fi
  exit "$code"
done
