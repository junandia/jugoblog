#!/usr/bin/env bash
# Deploy staging JuGoBlog dalam SATU perintah (kartu #39):
#   backup database+uploads -> build image -> up container ->
#   tunggu /healthz -> verifikasi noindex (robots + X-Robots-Tag).
#
# Cara pakai DI SERVER, dari root repo hasil clone:
#   ./scripts/deploy-staging.sh
#   ./scripts/deploy-staging.sh --no-backup   # lewati backup (tidak disarankan)
#   DRY_RUN=1 ./scripts/deploy-staging.sh     # cetak perintah saja
#
# Catatan jujur: skrip ini men-deploy kode ke staging yang sudah ada.
# Ia TIDAK menyalin data production — JuGoBlog belum live, jadi belum
# ada production untuk disalin. Staging selalu noindex
# (APP_ENV=staging + NOINDEX=1 di deploy/docker-compose.staging.yml,
# diperkuat header Nginx staging); skrip ini membuktikannya di akhir
# dan gagal keras bila noindex tidak terbukti.
#
# Environment yang bisa diubah:
#   COMPOSE_FILE  default deploy/docker-compose.staging.yml
#   ENV_FILE      default /opt/jugoblog-staging/.env (harus ada, chmod 600)
#   STAGING_URL   default http://127.0.0.1:18081 (bind localhost container)
#   BACKUP_DIR    default /opt/jugoblog-staging/backups
set -euo pipefail

COMPOSE_FILE="${COMPOSE_FILE:-deploy/docker-compose.staging.yml}"
ENV_FILE="${ENV_FILE:-/opt/jugoblog-staging/.env}"
STAGING_URL="${STAGING_URL:-http://127.0.0.1:18081}"
BACKUP_DIR="${BACKUP_DIR:-/opt/jugoblog-staging/backups}"
DO_BACKUP=1
[ "${1:-}" = "--no-backup" ] && DO_BACKUP=0

run() {
  if [ "${DRY_RUN:-0}" = "1" ]; then
    echo "[dry-run] $*"
  else
    echo "+ $*"
    "$@"
  fi
}

# Pengaman: hanya staging JuGoBlog, jangan pernah menyentuh live.
case "$COMPOSE_FILE" in
  *staging*) ;;
  *) echo "DITOLAK: COMPOSE_FILE='$COMPOSE_FILE' tidak mengandung 'staging'." >&2; exit 1 ;;
esac
if [ ! -f "$COMPOSE_FILE" ]; then
  echo "File compose '$COMPOSE_FILE' tidak ditemukan. Jalankan dari root repo di server." >&2
  exit 1
fi
if [ "${DRY_RUN:-0}" != "1" ]; then
  command -v docker >/dev/null 2>&1 || { echo "docker tidak ditemukan di PATH." >&2; exit 1; }
  if [ ! -f "$ENV_FILE" ]; then
    echo "File env staging '$ENV_FILE' tidak ada. Buat dulu di server (chmod 600)," >&2
    echo "berisi DB_NAME/DB_USER/DB_PASSWORD staging. Jangan commit file itu." >&2
    exit 1
  fi
fi

if [ "$DO_BACKUP" = "1" ]; then
  echo "== Backup staging dulu =="
  run ./scripts/backup.sh "$BACKUP_DIR"
else
  echo "== Backup dilewati (--no-backup) =="
fi

echo "== Build + up container staging =="
run docker compose -f "$COMPOSE_FILE" up -d --build

if [ "${DRY_RUN:-0}" = "1" ]; then
  echo "[dry-run] tunggu $STAGING_URL/healthz, lalu verifikasi robots.txt Disallow + header X-Robots-Tag noindex"
  echo "Selesai (dry-run, tidak ada yang diubah)."
  exit 0
fi

echo "== Tunggu health check =="
ok=0
for _ in $(seq 1 30); do
  if curl -fsS --max-time 3 "$STAGING_URL/healthz" >/dev/null 2>&1; then ok=1; break; fi
  sleep 2
done
if [ "$ok" != "1" ]; then
  echo "GAGAL: $STAGING_URL/healthz tidak sehat dalam 60 detik." >&2
  echo "Lihat log: docker compose -f $COMPOSE_FILE logs --tail=100 app" >&2
  exit 1
fi
echo "healthz OK"

echo "== Verifikasi noindex staging =="
robots="$(curl -fsS --max-time 5 "$STAGING_URL/robots.txt")"
case "$robots" in
  *"Disallow: /"*) echo "robots.txt: Disallow: / terbukti" ;;
  *) echo "GAGAL: robots.txt staging tidak berisi 'Disallow: /':" >&2; echo "$robots" >&2; exit 1 ;;
esac
headers="$(curl -fsSI --max-time 5 "$STAGING_URL/")"
case "$headers" in
  *[Xx]-[Rr]obots-[Tt]ag:*noindex*) echo "header X-Robots-Tag noindex terbukti" ;;
  *) echo "GAGAL: header X-Robots-Tag noindex tidak ada di respons staging." >&2; exit 1 ;;
esac

echo "Selesai: staging ter-deploy, sehat, dan noindex."
echo "Buka panel admin -> Monitoring untuk metrik, alert webhook, dan status staging."
