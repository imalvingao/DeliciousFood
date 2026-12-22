#!/usr/bin/env bash
# 生产编排冒烟检查（AC-07 部署健康检查）：全部通过 docker compose / 容器内 curl 执行，不依赖宿主机 curl。
#
# 用法（在仓库根目录）：
#   bash infra/scripts/smoke-prod.sh [compose-file] [env-file]
# 默认：infra/docker-compose.prod.yml 与 infra/.env.prod
#
# 检查内容：
#   1. .env.prod 变量值不含 change-me 占位值；
#   2. 容器 mysql/redis/api/worker/admin-web/caddy/backup 均为 running，且带 healthcheck 的服务为 healthy
#      （在 SMOKE_TIMEOUT_SECONDS 内轮询等待）；
#   3. 经 Caddy HTTPS 边缘（使用 SITE_ADDRESS，默认 https://localhost，内部 CA 自签）：
#      /healthz、/readyz、/api/healthz（验证 /api 前缀剥离）、/（管理后台静态页）。
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

COMPOSE_FILE="${1:-infra/docker-compose.prod.yml}"
ENV_FILE="${2:-infra/.env.prod}"
TIMEOUT="${SMOKE_TIMEOUT_SECONDS:-120}"

[ -f "$COMPOSE_FILE" ] || { echo "[smoke] 找不到 compose 文件: $COMPOSE_FILE" >&2; exit 1; }
[ -f "$ENV_FILE" ] || { echo "[smoke] 找不到 env 文件: $ENV_FILE" >&2; exit 1; }

read_env() {
  local key="$1" def="${2:-}" line val=""
  line="$(grep -E "^[[:space:]]*${key}=" "$ENV_FILE" | tail -n 1 || true)"
  if [ -n "$line" ]; then
    val="${line#*=}"
    val="${val%\'}"; val="${val#\'}"
    val="${val%\"}"; val="${val#\"}"
  fi
  if [ -z "$val" ]; then val="$def"; fi
  printf '%s' "$val"
}

compose() {
  docker compose -f "$COMPOSE_FILE" --env-file "$ENV_FILE" "$@"
}

# ---- 1. 占位值检查（模板中的 change-me 示例值不得进入生产）----
bad_vars="$(awk -F= '
  /^[[:space:]]*[A-Za-z_][A-Za-z0-9_]*=/ {
    key=$1; sub(/^[[:space:]]+/, "", key);
    val=substr($0, index($0, "=") + 1);
    if (index(val, "change-me") > 0) { print key; bad=1 }
  }
  END { exit bad ? 0 : 1 }
' "$ENV_FILE" || true)"
if [ -n "$bad_vars" ]; then
  echo "[smoke] 失败：$ENV_FILE 仍含 change-me 占位值，请先替换为真实强随机值：" >&2
  printf '  - %s\n' $bad_vars >&2
  exit 1
fi
echo "[smoke] 环境变量占位值检查通过"

# ---- 2. 容器状态与健康检查（轮询等待）----
SERVICES="mysql redis api worker admin-web caddy backup"
deadline=$(( $(date +%s) + TIMEOUT ))
while true; do
  pending=""
  for svc in $SERVICES; do
    cid="$(compose ps -q "$svc" 2>/dev/null || true)"
    if [ -z "$cid" ]; then
      pending="${pending}${pending:+、}${svc}(未创建)"
      continue
    fi
    state="$(docker inspect -f '{{.State.Status}}' "$cid" 2>/dev/null || echo unknown)"
    if [ "$state" != "running" ]; then
      pending="${pending}${pending:+、}${svc}(${state})"
      continue
    fi
    health="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{end}}' "$cid" 2>/dev/null || true)"
    if [ -n "$health" ] && [ "$health" != "healthy" ]; then
      pending="${pending}${pending:+、}${svc}(${health})"
    fi
  done
  if [ -z "$pending" ]; then
    break
  fi
  if [ "$(date +%s)" -ge "$deadline" ]; then
    echo "[smoke] 失败：以下服务在 ${TIMEOUT}s 内未就绪：$pending" >&2
    echo "        请查看日志：docker compose -f $COMPOSE_FILE --env-file $ENV_FILE logs --tail=100" >&2
    exit 1
  fi
  sleep 2
done
echo "[smoke] 容器运行与健康检查通过：$SERVICES"

# ---- 3. 经 Caddy 边缘的 HTTPS 冒烟（容器内 curl；支持 SITE_ADDRESS 为自定义域名）----
site_url="$(read_env SITE_ADDRESS "https://localhost")"
scheme="${site_url%%://*}"
rest="${site_url#*://}"
hostport="${rest%%/*}"
case "$hostport" in
  *:*)
    host="${hostport%:*}"
    port="${hostport##*:}"
    ;;
  *)
    host="$hostport"
    if [ "$scheme" = "https" ]; then port=443; else port=80; fi
    ;;
esac
url_base="${scheme}://${hostport}"

edge_get() {
  compose exec -T caddy curl -fsSk --noproxy '*' --max-time 15 \
    --resolve "${host}:${port}:127.0.0.1" "$1"
}

health_body="$(edge_get "${url_base}/healthz")"
printf '%s' "$health_body" | grep -q '"status":"ok"' || {
  echo "[smoke] 失败：GET ${url_base}/healthz 响应异常: $health_body" >&2
  exit 1
}
echo "[smoke] 通过：GET ${url_base}/healthz -> $health_body"

ready_body="$(edge_get "${url_base}/readyz")"
printf '%s' "$ready_body" | grep -q '"status":"ok"' && printf '%s' "$ready_body" | grep -q '"db":"ok"' || {
  echo "[smoke] 失败：GET ${url_base}/readyz 响应异常: $ready_body" >&2
  exit 1
}
echo "[smoke] 通过：GET ${url_base}/readyz -> $ready_body"

api_body="$(edge_get "${url_base}/api/healthz")"
printf '%s' "$api_body" | grep -q '"status":"ok"' || {
  echo "[smoke] 失败：GET ${url_base}/api/healthz（/api 前缀剥离）响应异常: $api_body" >&2
  exit 1
}
echo "[smoke] 通过：GET ${url_base}/api/healthz（经 Caddy 剥离 /api 前缀）-> $api_body"

index_body="$(edge_get "${url_base}/")"
printf '%s' "$index_body" | grep -qi '<!doctype html' || {
  echo "[smoke] 失败：GET ${url_base}/ 未返回管理后台 HTML" >&2
  exit 1
}
echo "[smoke] 通过：GET ${url_base}/ 返回管理后台 HTML（$(printf '%s' "$index_body" | wc -c | tr -d ' ') bytes）"

echo "[smoke] 全部检查通过（${url_base}）"
