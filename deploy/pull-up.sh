#!/usr/bin/env bash
# Chạy trên Pi (thư mục repo fish): kéo image GHCR rồi lên lại backend/frontend.
set -euo pipefail
cd "$(dirname "$0")/.."

# Trên Pi, đôi khi `sudo docker compose` không tìm thấy plugin — gọi plugin trực tiếp.
if docker compose version >/dev/null 2>&1; then
  DOCKER_COMPOSE=(docker compose)
elif [[ -x /usr/libexec/docker/cli-plugins/docker-compose ]]; then
  DOCKER_COMPOSE=(/usr/libexec/docker/cli-plugins/docker-compose)
else
  echo "Không tìm thấy docker compose" >&2
  exit 1
fi

# Nếu user chưa trong group docker thì dùng sudo.
if ! docker info >/dev/null 2>&1; then
  DOCKER_COMPOSE=(sudo "${DOCKER_COMPOSE[@]}")
fi

COMPOSE=("${DOCKER_COMPOSE[@]}" -f docker-compose.yml -f docker-compose.prod.yml)

echo "==> Pull images (cần docker login ghcr.io nếu package private)"
"${COMPOSE[@]}" pull backend frontend || true

echo "==> Up (postgres/mqtt giữ nguyên data)"
"${COMPOSE[@]}" up -d --no-build --pull never backend frontend

echo "==> Status"
"${COMPOSE[@]}" ps
echo "Xong. FE: http://$(hostname -I 2>/dev/null | awk '{print $1}'):${FE_PORT:-3000}"
