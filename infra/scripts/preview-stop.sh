#!/bin/sh
# 本地容器化验收预览停止脚本（I74-182；由 .multica/environments.toml 的 stop 调用）。
# 停止并移除预览 compose 项目的容器/网络，但**不删除数据卷**（mysql_data/redis_data/blobs_data 保留，
# 再次 `multica env start local-preview` 可恢复同一份数据）；不触碰既有开发/生产 compose 项目。

set -eu

PATH="$HOME/.local/bin:$PATH"
export PATH

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

COMPOSE_FILE="$REPO_ROOT/infra/docker-compose.preview.yml"
ENV_NAME="${MULTICA_ENVIRONMENT:-local-preview}"
ENV_FILE="$REPO_ROOT/.multica/preview-${ENV_NAME}.env"

if [ ! -f "$ENV_FILE" ]; then
  echo "[preview] 未找到运行期配置，跳过停止：$ENV_FILE"
  exit 0
fi

if command -v shasum >/dev/null 2>&1; then
  CHECKOUT_HASH="$(printf '%s' "$REPO_ROOT" | shasum -a 256 | awk '{print substr($1,1,10)}')"
else
  CHECKOUT_HASH="$(printf '%s' "$REPO_ROOT" | sha256sum | awk '{print substr($1,1,10)}')"
fi
PROJECT_NAME="df-preview-${CHECKOUT_HASH}"
ADMIN_PORT="${MULTICA_PORT:-0}"
H5_PORT=$((ADMIN_PORT + 1))
SITE_ADDRESS="http://:80"
PUBLIC_BASE_URL="http://localhost:${ADMIN_PORT}"
ADMIN_WEB_ORIGIN="${PUBLIC_BASE_URL}"
COMPOSE_PROJECT_NAME="$PROJECT_NAME"
export ADMIN_PORT H5_PORT SITE_ADDRESS PUBLIC_BASE_URL ADMIN_WEB_ORIGIN COMPOSE_PROJECT_NAME

echo "[preview] 停止 compose 项目 ${PROJECT_NAME}（保留数据卷）..."
docker compose -p "$PROJECT_NAME" -f "$COMPOSE_FILE" --env-file "$ENV_FILE" down --remove-orphans --timeout 20
echo "[preview] 已停止容器（数据卷保留；运行期配置 ${ENV_FILE} 保留）"
