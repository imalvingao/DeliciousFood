#!/usr/bin/env bash
# 等待 docker compose 开发依赖就绪（MySQL ping 成功 + Redis PONG）。
# 用法：infra/scripts/wait-for-deps.sh <compose-file> <env-file> [timeout-seconds]
set -euo pipefail

COMPOSE_FILE="${1:?用法: wait-for-deps.sh <compose-file> <env-file> [timeout-seconds]}"
ENV_FILE="${2:?用法: wait-for-deps.sh <compose-file> <env-file> [timeout-seconds]}"
TIMEOUT="${3:-120}"

# 读取 env 文件中的 KEY 值（不 source：值可能含 & 等 shell 特殊字符）；未找到返回默认值。
read_env() {
  local key="$1" def="${2:-}" line val=""
  if [ -f "$ENV_FILE" ]; then
    line="$(grep -E "^[[:space:]]*${key}=" "$ENV_FILE" | tail -n 1 || true)"
    if [ -n "$line" ]; then
      val="${line#*=}"
      val="${val%\'}"; val="${val#\'}"
      val="${val%\"}"; val="${val#\"}"
    fi
  fi
  if [ -z "$val" ]; then val="$def"; fi
  printf '%s' "$val"
}

ROOT_PASSWORD="$(read_env MYSQL_ROOT_PASSWORD change-me-dev-only-root)"

compose() {
  docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" "$@"
}

deadline=$(( $(date +%s) + TIMEOUT ))

wait_for() {
  local name="$1"
  shift
  printf '等待 %s 就绪' "$name"
  until "$@" >/dev/null 2>&1; do
    if [ "$(date +%s)" -ge "$deadline" ]; then
      printf '\n[wait-for-deps] %s 在 %ss 内未就绪，请检查：docker compose -f %s --env-file %s logs %s\n' \
        "$name" "$TIMEOUT" "$COMPOSE_FILE" "$ENV_FILE" "$name" >&2
      return 1
    fi
    printf '.'
    sleep 2
  done
  printf ' ok\n'
}

wait_for mysql compose exec -T mysql mysqladmin ping -h 127.0.0.1 -uroot -p"$ROOT_PASSWORD" --silent
wait_for redis compose exec -T redis redis-cli ping

echo "[wait-for-deps] 依赖服务已就绪（mysql / redis）"
