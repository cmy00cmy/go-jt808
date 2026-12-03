#!/usr/bin/env bash
set -euo pipefail

STACK_DIR="/home/ubuntu/yulang-gps"
cd "$STACK_DIR"

echo "=== Docker Service (auto-start) ==="
echo "docker.service enabled: $(systemctl is-enabled docker 2>/dev/null || echo unknown)"

echo "=== Docker Compose Stack ==="
docker compose ps

echo "=== Listening Ports (808, 1883, 5433, 9001, 18080) ==="
ss -tlnp 2>/dev/null | grep -E ':(808|1883|5433|9001|18080)\b' || true

echo "=== Platform Health ==="
curl -fsS http://127.0.0.1:18080/api/v1/health || echo "Health endpoint unreachable"
echo
