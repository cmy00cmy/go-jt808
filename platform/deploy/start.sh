#!/usr/bin/env bash
set -euo pipefail

STACK_DIR="/home/ubuntu/yulang-gps"
cd "$STACK_DIR"

docker compose up -d
"$STACK_DIR/scripts/status.sh"
