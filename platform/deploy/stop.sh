#!/usr/bin/env bash
set -euo pipefail

STACK_DIR="/home/ubuntu/yulang-gps"
cd "$STACK_DIR"

docker compose stop platform
echo "yulang-gps-platform container stopped (postgis & mosquitto kept running)."
