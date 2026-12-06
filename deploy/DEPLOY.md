# Deploy backend / frontend lên Raspberry Pi

Repo chạy trên Pi (`~/fish`) bằng Docker Compose. Image **linux/arm64** build sẵn (không build Go/Node trên Pi).

| Thành phần | Image / dịch vụ | Port (Pi) |
|---|---|---|
| Backend | `ghcr.io/nhuhuynh96/fish-backend:latest` | `8080` |
| Frontend | `ghcr.io/nhuhuynh96/fish-frontend:latest` | `3000` |
| Postgres / MQTT | giữ volume local | `5433` / `1883` |

File compose: `docker-compose.yml` + `docker-compose.prod.yml` (`pull_policy: missing`).

---

## Truy cập Pi

| Ở đâu | SSH |
|---|---|
| Cùng Wi‑Fi nhà | `ssh pi` → `192.168.1.10` |
| Công tác / ngoài nhà | Bật Tailscale trên Mac → `ssh raspberry4` |

MagicDNS: `raspberry4.tail56bc0.ts.net` (IP dạng `100.x.x.x`). Dashboard từ xa: `http://100.x.x.x:3000` khi Tailscale Connected.

Firmware ESP **không** deploy bằng Docker — cắm USB rồi `make flash` trong `sensor-ph/` hoặc `water/`.

---

## Cách A — GHCR (đúng bài, khi Pi đã `docker login ghcr.io`)

1. Push nhánh `main` hoặc `raw` (đổi `be/**` hoặc `fe/**`) → workflow **Publish Docker images** build arm64 và đẩy GHCR.
2. Trên Pi:

```bash
cd ~/fish
./deploy/pull-up.sh
```

Hoặc thủ công:

```bash
cd ~/fish
docker compose -f docker-compose.yml -f docker-compose.prod.yml pull backend frontend
docker compose -f docker-compose.yml -f docker-compose.prod.yml up -d --no-build --pull never backend frontend
```

Login GHCR một lần trên Pi (package private):

```bash
echo "$GITHUB_TOKEN" | docker login ghcr.io -u nhuhuynh96 --password-stdin
```

Token cần quyền đọc packages (`read:packages`).

---

## Cách B — Build trên Mac + scp (đang dùng khi GHCR private / cần lên nhanh)

Làm trên **Mac** (Docker Desktop hỗ trợ `linux/arm64`). SSH/scp qua `raspberry4` (Tailscale) hoặc `pi` (LAN).

```bash
cd ~/IOT/fish   # hoặc đường dẫn repo trên máy bạn

# 1. Build
docker buildx build --platform linux/arm64 \
  -t ghcr.io/nhuhuynh96/fish-backend:latest --load ./be
docker buildx build --platform linux/arm64 \
  -t ghcr.io/nhuhuynh96/fish-frontend:latest --load ./fe

# 2. Đóng gói + gửi lên Pi
docker save \
  ghcr.io/nhuhuynh96/fish-backend:latest \
  ghcr.io/nhuhuynh96/fish-frontend:latest \
  -o /tmp/fish-images.tar
scp /tmp/fish-images.tar raspberry4:/tmp/fish-images.tar
```

Trên **Pi**:

```bash
docker load -i /tmp/fish-images.tar
rm -f /tmp/fish-images.tar
cd ~/fish
docker compose -f docker-compose.yml -f docker-compose.prod.yml \
  up -d --no-build --force-recreate --pull never backend frontend
```

Chỉ đổi backend:

```bash
docker save ghcr.io/nhuhuynh96/fish-backend:latest -o /tmp/fish-be.tar
scp /tmp/fish-be.tar raspberry4:/tmp/fish-be.tar
# trên Pi: docker load … rồi chỉ recreate service backend
```

---

## Kiểm tra sau deploy

```bash
ssh raspberry4   # hoặc ssh pi
curl -sS http://127.0.0.1:8080/health
docker compose -f docker-compose.yml -f docker-compose.prod.yml ps
docker logs fish_backend --tail 30
```

FE: `http://192.168.1.10:3000` (LAN) hoặc `http://<tailscale-ip>:3000`.

---

## Lưu ý

- **Không** `docker compose up --build` trên Pi cho backend/frontend (chậm, dễ thiếu RAM).
- Postgres/MQTT giữ nguyên; chỉ recreate `backend` / `frontend`.
- Tag image phải khớp `docker-compose.prod.yml` (`ghcr.io/nhuhuynh96/fish-*:latest`) thì `pull_policy: missing` dùng được bản vừa `docker load`.
- Nếu `sudo docker compose` không tìm thấy plugin trên Pi, gọi `/usr/libexec/docker/cli-plugins/docker-compose` (script `pull-up.sh` đã xử lý).
- Đổi `.env` backend trên Pi (`~/fish/be/.env`) rồi recreate container backend để áp dụng.

---

## Tóm tắt chọn cách nào

| Tình huống | Cách |
|---|---|
| Đã login GHCR trên Pi, push GitHub xong | **A** — `./deploy/pull-up.sh` |
| Cần lên ngay / GHCR 401 / Actions chậm | **B** — build Mac + scp qua Tailscale/LAN |
| Sửa firmware ESP | USB + `make flash`, không dùng Docker |
