#!/bin/sh
# 本地容器化验收预览启动脚本（I74-182；由 .multica/environments.toml 的 Multica environment 调用）。
#
# 行为：
#   1. 生成/复用运行期密钥文件 .multica/preview-<env>.env（权限 600，已 gitignore，不打印密钥）；
#   2. 以隔离 compose 项目 + 独立数据卷构建并启动：mysql / redis / api / worker / admin-web / h5-web / caddy；
#   3. 执行数据库迁移、生产基线种子（仅首期开关/费率）、TEST_ 隔离种子，并导入 TEST_ 顾客与营业场次/菜单/时段夹具；
#   4. 预置分享卡入口与验收信息文件 .multica/preview-<env>.info；
#   5. 以前台 `docker compose up` 保持运行（进程组由 daemon 托管，TTL 到期或 env stop 时由 preview-stop.sh 清理）。
#
# 端口（由 Multica 预留的 10 个动态端口中取前两个，仅绑定 127.0.0.1）：
#   MULTICA_PORT     = 运营后台 + API 边缘（Caddy）
#   MULTICA_PORT + 1 = H5 顾客端/商户端（Nginx；/api 反代 API）
#
# 约束：仅用于本机隔离验收预览；不打印密钥；不触碰既有 deliciousfood-dev / 生产 compose 项目与数据卷。

set -eu

PATH="$HOME/.local/bin:$PATH"
export PATH

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

COMPOSE_FILE="$REPO_ROOT/infra/docker-compose.preview.yml"
ENV_NAME="${MULTICA_ENVIRONMENT:-local-preview}"
: "${MULTICA_PORT:?MULTICA_PORT 未设置：请通过 multica env start local-preview 启动}"

STATE_DIR="$REPO_ROOT/.multica"
mkdir -p "$STATE_DIR"
chmod 700 "$STATE_DIR" 2>/dev/null || true
ENV_FILE="$STATE_DIR/preview-${ENV_NAME}.env"
INFO_FILE="$STATE_DIR/preview-${ENV_NAME}.info"

# 按 checkout 路径派生隔离 compose 项目名：与其他 checkout / 既有栈互不影响，重启保持同一数据卷。
if command -v shasum >/dev/null 2>&1; then
  CHECKOUT_HASH="$(printf '%s' "$REPO_ROOT" | shasum -a 256 | awk '{print substr($1,1,10)}')"
else
  CHECKOUT_HASH="$(printf '%s' "$REPO_ROOT" | sha256sum | awk '{print substr($1,1,10)}')"
fi
PROJECT_NAME="df-preview-${CHECKOUT_HASH}"

ADMIN_PORT="${MULTICA_PORT}"
H5_PORT=$((MULTICA_PORT + 1))
SITE_ADDRESS="http://:80"
PUBLIC_BASE_URL="http://localhost:${ADMIN_PORT}"
ADMIN_WEB_ORIGIN="${PUBLIC_BASE_URL}"
COMPOSE_PROJECT_NAME="$PROJECT_NAME"
export ADMIN_PORT H5_PORT SITE_ADDRESS PUBLIC_BASE_URL ADMIN_WEB_ORIGIN COMPOSE_PROJECT_NAME

rand_hex() {
  od -An -N 24 -tx1 /dev/urandom | tr -d ' \n'
}

if [ ! -f "$ENV_FILE" ]; then
  echo "[preview] 首次启动：生成运行期隔离配置（随机密钥仅写入本机 600 文件，不打印、不入库）"
  (
    umask 077
    MYSQL_ROOT_PASSWORD="$(rand_hex)"
    MYSQL_PASSWORD="$(rand_hex)"
    REDIS_PASSWORD="$(rand_hex)"
    JWT_SECRET="$(rand_hex)"
    SESSION_SECRET="$(rand_hex)"
    MOCK_PAYMENT_SECRET="$(rand_hex)"
    cat > "$ENV_FILE" <<EOF
# 本地验收预览运行期配置（由 infra/scripts/preview-start.sh 自动生成；已 gitignore；禁止提交）
# 仅用于本机隔离预览；测试账号为隔离预览公开测试凭据，非生产密钥。
IMAGE_TAG=preview-local
PRODUCT_NAME=夜宵共创
SEED_CITY_CODE=CITY001
MYSQL_ROOT_PASSWORD=${MYSQL_ROOT_PASSWORD}
MYSQL_DATABASE=deliciousfood
MYSQL_USER=deliciousfood
MYSQL_PASSWORD=${MYSQL_PASSWORD}
DATABASE_URL='mysql://deliciousfood:${MYSQL_PASSWORD}@tcp(mysql:3306)/deliciousfood?charset=utf8mb4&parseTime=True&loc=UTC&multiStatements=true'
REDIS_PASSWORD=${REDIS_PASSWORD}
REDIS_URL='redis://:${REDIS_PASSWORD}@redis:6379/0'
JWT_SECRET=${JWT_SECRET}
SESSION_SECRET=${SESSION_SECRET}
MOCK_PAYMENT_SECRET=${MOCK_PAYMENT_SECRET}
SEED_PLATFORM_ADMIN_PASSWORD='TEST_Platform#Passw0rd'
SEED_MERCHANT_ADMIN_PASSWORD='TEST_Merchant#Passw0rd'
LOG_LEVEL=info
GOPROXY=https://goproxy.cn,https://proxy.golang.org,direct
EOF
  )
  chmod 600 "$ENV_FILE"
fi

compose() {
  docker compose -p "$PROJECT_NAME" -f "$COMPOSE_FILE" --env-file "$ENV_FILE" "$@"
}

if ! command -v docker >/dev/null 2>&1; then
  echo "[preview] 错误：未找到 docker CLI（需要 colima/Docker Engine 与 docker compose v2）" >&2
  exit 1
fi
if ! docker info >/dev/null 2>&1; then
  if command -v colima >/dev/null 2>&1; then
    echo "[preview] Docker 守护进程不可达，尝试启动 colima..."
    colima start --quiet || true
  fi
fi
if ! docker info >/dev/null 2>&1; then
  echo "[preview] 错误：Docker 守护进程不可达（请检查 colima / Docker Engine）" >&2
  exit 1
fi

echo "[preview] compose 项目=${PROJECT_NAME}；运营后台/API=http://localhost:${ADMIN_PORT}/；H5=http://localhost:${H5_PORT}/"

echo "[preview] 构建镜像（首次构建可能需要数分钟）..."
compose build

echo "[preview] 启动 MySQL 与 Redis..."
compose up -d mysql redis

wait_mysql() {
  compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysqladmin ping -h 127.0.0.1 -uroot --silent' >/dev/null 2>&1
}
wait_redis() {
  compose exec -T redis sh -c 'REDISCLI_AUTH="$REDIS_PASSWORD" redis-cli --no-auth-warning ping' 2>/dev/null | grep -q PONG
}

i=0
printf '[preview] 等待 MySQL/Redis 就绪'
until wait_mysql && wait_redis; do
  i=$((i + 1))
  if [ "$i" -gt 90 ]; then
    printf '\n[preview] 错误：MySQL/Redis 在 180s 内未就绪\n' >&2
    compose logs --tail=80 mysql redis >&2 || true
    exit 1
  fi
  printf '.'
  sleep 2
done
printf ' ok\n'

echo "[preview] 应用数据库迁移..."
compose run --rm --no-deps api /app/migrate up

echo "[preview] 写入首期基线配置种子（隔离预览库：开关/费率/白名单）..."
compose run --rm --no-deps api /app/seed --prod

echo "[preview] 写入 TEST_ 隔离测试种子..."
SEED_OUT="$(compose run --rm --no-deps api /app/seed --test)"
printf '%s\n' "$SEED_OUT"

echo "[preview] 导入 TEST_ 顾客与营业场次/菜单/时段夹具（幂等，按当前时间刷新场次）..."
for sql_file in \
  apps/miniapp/tests/integration/fixtures/test-customer.sql \
  apps/miniapp/tests/integration/fixtures/t12-customer-flow.sql
do
  compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql -uroot --default-character-set=utf8mb4 "$MYSQL_DATABASE"' < "$REPO_ROOT/$sql_file" >/dev/null
done

echo "[preview] 启动全部容器服务（H5 / admin-web / API / worker / Caddy）..."
compose up -d

i=0
printf '[preview] 等待运营后台边缘与 H5 入口就绪'
until curl -fsS "http://127.0.0.1:${ADMIN_PORT}/healthz" >/dev/null 2>&1 &&
  curl -fsS "http://127.0.0.1:${H5_PORT}/healthz" >/dev/null 2>&1; do
  i=$((i + 1))
  if [ "$i" -gt 90 ]; then
    printf '\n[preview] 错误：预览入口在 180s 内未就绪\n' >&2
    compose ps >&2 || true
    compose logs --tail=80 api caddy h5-web admin-web >&2 || true
    exit 1
  fi
  printf '.'
  sleep 2
done
printf ' ok\n'

echo "[preview] 预置 TEST_ 分享卡入口与顾客验收链接..."
MERCHANT_LOGIN="$(curl -fsS -X POST "http://127.0.0.1:${ADMIN_PORT}/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"provider":"password","username":"TEST_merchant_owner","password":"TEST_Merchant#Passw0rd"}')"
MERCHANT_TOKEN="$(printf '%s' "$MERCHANT_LOGIN" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("access_token",""))')"
MERCHANT_ID="$(printf '%s' "$MERCHANT_LOGIN" | python3 -c 'import json,sys; d=json.load(sys.stdin); print((d.get("merchant_context") or {}).get("merchant_id") or "")')"
if [ -z "$MERCHANT_TOKEN" ] || [ -z "$MERCHANT_ID" ]; then
  echo "[preview] 错误：TEST_ 商户账号登录失败" >&2
  exit 1
fi

SHARE_CARD="$(curl -fsS -X POST "http://127.0.0.1:${ADMIN_PORT}/api/v1/merchant/share-cards" \
  -H "Authorization: Bearer ${MERCHANT_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d "{\"merchant_id\":\"${MERCHANT_ID}\",\"session_id\":\"01JT12MAINSESS000000000000\",\"channel\":\"miniapp\"}")"
SHARE_TOKEN="$(printf '%s' "$SHARE_CARD" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("token",""))')"
if [ -z "$SHARE_TOKEN" ]; then
  echo "[preview] 错误：生成 TEST_ 分享卡失败" >&2
  exit 1
fi

CUSTOMER_LOGIN="$(curl -fsS -X POST "http://127.0.0.1:${H5_PORT}/api/v1/auth/login" \
  -H 'Content-Type: application/json' \
  -d '{"provider":"password","username":"TEST_customer","password":"TEST_Customer#Passw0rd"}')"
CUSTOMER_TOKEN="$(printf '%s' "$CUSTOMER_LOGIN" | python3 -c 'import json,sys; print(json.load(sys.stdin).get("access_token",""))')"
if [ -z "$CUSTOMER_TOKEN" ]; then
  echo "[preview] 错误：TEST_ 顾客账号登录失败" >&2
  exit 1
fi
curl -fsS -X POST "http://127.0.0.1:${H5_PORT}/api/v1/share-cards/${SHARE_TOKEN}/resolve" \
  -H "Authorization: Bearer ${CUSTOMER_TOKEN}" \
  -H 'Content-Type: application/json' \
  -d '{}' >/dev/null

(
  umask 077
  cat > "$INFO_FILE" <<EOF
admin_url=http://localhost:${ADMIN_PORT}/
h5_url=http://localhost:${H5_PORT}/
h5_customer_url=http://localhost:${H5_PORT}/pages/customer/home/index?share_token=${SHARE_TOKEN}
h5_merchant_url=http://localhost:${H5_PORT}/pages/merchant/login/index
merchant_id=${MERCHANT_ID}
share_token=${SHARE_TOKEN}
EOF
)
chmod 600 "$INFO_FILE"

echo "[preview] 验收信息（详见 .multica/preview-${ENV_NAME}.info；含测试分享链接，不打印 token）："
echo "[preview]   运营后台: http://localhost:${ADMIN_PORT}/"
echo "[preview]   H5 顾客端/商户端: http://localhost:${H5_PORT}/"
echo "[preview]   测试账号: TEST_platform_admin / TEST_merchant_owner / TEST_customer（隔离预览测试凭据）"
echo "[preview]   支付=Mock（PAYMENT_PROVIDER=mock）；AI 助手=降级（AI_PROVIDER 为空）；微信登录/支付=未配置降级"
echo "[preview] 全部服务已就绪，保持前台运行（Multica daemon 托管；TTL 到期或 env stop 时保留数据卷）"

exec docker compose -p "$PROJECT_NAME" -f "$COMPOSE_FILE" --env-file "$ENV_FILE" up --remove-orphans
