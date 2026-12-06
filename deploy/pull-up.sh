#!/usr/bin/env bash
# Chạy trên Pi (thư mục repo fish): kéo image GHCR rồi lên lại backend/frontend.
set -euo pipefail
cd "$(dirname "$0")/.."

COMPOSE=(docker compose -f docker-compose.yml -f docker-compose.prod.yml)

echo "==> Pull images"
"${COMPOSE[@]}" pull backend frontend

echo "==> Up (postgres/mqtt giữ nguyên data, --no-build)"
"${COMPOSE[@]}" up -d --no-build backend frontend

echo "==> Status"
"${COMPOSE[@]}" ps
echo "Xong. FE: http://$(hostname -I 2>/dev/null | awk '{print $1}'):${FE_PORT:-3000}"
