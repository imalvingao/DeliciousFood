#!/bin/sh
# 本地容器化验收预览启动脚本（I74-182 / I74-183 新改版复验；由 .multica/environments.toml 的 Multica environment 调用）。
#
# 行为：
#   1. 核对工作树 apps/services/packages 与精确已验提交 462a552082a07264d72519d8b7e502a9cf0dd53b 一致（不合并 PR、不部署生产）；
#   2. 生成/复用运行期密钥文件 .multica/preview-<env>.env（权限 600，已 gitignore，不打印密钥）；
#   3. 以隔离 compose 项目 + 独立数据卷构建并启动：mysql / redis / api / worker / admin-web / h5-web / caddy；
#      镜像标签 org.opencontainers.image.revision 记录同一已验 SHA，启动后核对 API/H5/admin 镜像版本匹配；
#   4. 执行数据库迁移、生产基线种子（仅首期开关/费率）、TEST_ 隔离种子，并导入 TEST_ 顾客与营业场次/菜单/时段夹具；
#      （保留既有数据卷与 TEST_ 数据，不删库、不覆盖生产）
#   5. 若本机 Tailscale 已连接，启动仅绑定 Tailscale IPv4 的入口转发子进程（preview-tailnet-proxy.py），
#      将同端口转发到 127.0.0.1；不启用 Funnel、不修改 Tailscale Serve 路由/ACL/账户权限；
#   6. 将核销二维码落地地址（REDEEM_LANDING_BASE_URL）与分享卡 PUBLIC_BASE_URL 指向实际 Tailscale H5 入口，
#      预置分享卡入口与验收信息文件 .multica/preview-<env>.info（含版本、地址、分享链接，权限 600）；
#   7. 以前台 `docker compose up` 保持运行（进程组由 daemon 托管，TTL 到期或 env stop 时由 preview-stop.sh 清理；
#      Tailscale 入口转发进程与容器同属该进程组，停止/到期即释放 Tailscale 端口，无持久路由残留）。
#
# 端口（由 Multica 预留的 10 个动态端口中取前两个；容器发布仅绑定 127.0.0.1，另由 Tailscale 入口转发绑定 Tailscale IP）：
#   MULTICA_PORT     = 运营后台 + API 边缘（Caddy）
#   MULTICA_PORT + 1 = H5 顾客端/商户端（Nginx；/api 反代 API）
#
# 约束：仅用于本机/Tailscale 内网隔离验收预览（HTTP / Mock 支付 / AI 降级）；不打印密钥；
#       不触碰既有 deliciousfood-dev / 生产 compose 项目与数据卷，不宣称正式 HTTPS 或微信真机通过。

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
TAILNET_PID_FILE="$STATE_DIR/preview-${ENV_NAME}.tailnet.pid"

# 预览固定构建已验提交 462a552082a07264d72519d8b7e502a9cf0dd53b（PR #28 / I74-183 改版）。
# 预览基础设施提交仅叠加在 infra/.multica/Docs；app/services/packages 必须与该提交完全一致。
APP_COMMIT_DEFAULT="462a552082a07264d72519d8b7e502a9cf0dd53b"
PREVIEW_APP_COMMIT="${PREVIEW_APP_COMMIT:-$APP_COMMIT_DEFAULT}"
PREVIEW_APP_COMMIT_SHORT="$(printf '%s' "$PREVIEW_APP_COMMIT" | cut -c1-7)"
PREVIEW_VERSION_LABEL="I74-183 / ${PREVIEW_APP_COMMIT_SHORT}"
IMAGE_TAG="${PREVIEW_IMAGE_TAG:-preview-i74-183-${PREVIEW_APP_COMMIT_SHORT}}"

if command -v git >/dev/null 2>&1 && git -C "$REPO_ROOT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
  if ! git -C "$REPO_ROOT" cat-file -e "${PREVIEW_APP_COMMIT}^{commit}" 2>/dev/null; then
    echo "[preview] 错误：本地仓库缺少已验提交 ${PREVIEW_APP_COMMIT}，无法确认构建源码版本" >&2
    exit 1
  fi
  if ! git -C "$REPO_ROOT" diff --quiet "$PREVIEW_APP_COMMIT" -- \
    apps services packages package.json pnpm-lock.yaml pnpm-workspace.yaml; then
    echo "[preview] 错误：当前工作树 apps/services/packages 与已验提交 ${PREVIEW_APP_COMMIT} 不一致，拒绝构建" >&2
    exit 1
  fi
  echo "[preview] 已核对应用源码与已验提交一致：${PREVIEW_APP_COMMIT}"
else
  echo "[preview] 警告：无法调用 git 核对源码版本（非 git 工作树），按约定的已验提交构建：${PREVIEW_APP_COMMIT}" >&2
fi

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

find_tailscale_cli() {
  if command -v tailscale >/dev/null 2>&1; then
    command -v tailscale
  elif [ -x "/Applications/Tailscale.app/Contents/MacOS/Tailscale" ]; then
    printf '%s\n' "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
  elif [ -x "$HOME/Applications/Tailscale.app/Contents/MacOS/Tailscale" ]; then
    printf '%s\n' "$HOME/Applications/Tailscale.app/Contents/MacOS/Tailscale"
  fi
}

is_tailnet_ipv4() {
  printf '%s' "$1" | awk -F. 'NF==4 && $1==100 && $2>=64 && $2<=127 && $3>=0 && $3<=255 && $4>=0 && $4<=255 {ok=1} END{exit ok?0:1}'
}

TAILSCALE_CLI="$(find_tailscale_cli || true)"
TAILNET_IP="${PREVIEW_TAILNET_IP:-}"
if [ -n "$TAILNET_IP" ]; then
  if ! is_tailnet_ipv4 "$TAILNET_IP"; then
    echo "[preview] 错误：PREVIEW_TAILNET_IP=${TAILNET_IP} 不是有效的 Tailscale IPv4（100.64.0.0/10）" >&2
    exit 1
  fi
elif [ -n "$TAILSCALE_CLI" ]; then
  TAILNET_IP="$("$TAILSCALE_CLI" ip -4 2>/dev/null | head -n 1 | tr -d '\r' || true)"
  if ! is_tailnet_ipv4 "$TAILNET_IP"; then
    TAILNET_IP=""
  fi
fi

if [ -n "$TAILNET_IP" ]; then
  # 对外（MacPro 等 tailnet 设备）可用的入口：H5 是顾客/商户主入口，也是分享卡落地/媒体与核销二维码落地基址。
  ADMIN_PUBLIC_URL="http://${TAILNET_IP}:${ADMIN_PORT}"
  H5_PUBLIC_URL="http://${TAILNET_IP}:${H5_PORT}"
else
  ADMIN_PUBLIC_URL="http://localhost:${ADMIN_PORT}"
  H5_PUBLIC_URL="http://localhost:${H5_PORT}"
fi
# PUBLIC_BASE_URL 用于分享卡 landing_url/image_url 与媒体 URL（H5 已反代 /media 与 /share 跳转）；
# REDEEM_LANDING_BASE_URL 用于核销二维码 payload，必须指向 H5（不能使用运营后台端口或 localhost）。
PUBLIC_BASE_URL="${H5_PUBLIC_URL}"
REDEEM_LANDING_BASE_URL="${H5_PUBLIC_URL}"
ADMIN_WEB_ORIGIN="${ADMIN_PUBLIC_URL}"
COMPOSE_PROJECT_NAME="$PROJECT_NAME"
export ADMIN_PORT H5_PORT SITE_ADDRESS ADMIN_PUBLIC_URL H5_PUBLIC_URL PUBLIC_BASE_URL REDEEM_LANDING_BASE_URL ADMIN_WEB_ORIGIN COMPOSE_PROJECT_NAME
export PREVIEW_APP_COMMIT IMAGE_TAG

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

TAILNET_PROXY_SCRIPT="$REPO_ROOT/infra/scripts/preview-tailnet-proxy.py"
PROXY_PID=""

cleanup_tailnet_proxy() {
  if [ -n "${PROXY_PID:-}" ] && kill -0 "$PROXY_PID" 2>/dev/null; then
    kill "$PROXY_PID" 2>/dev/null || true
    j=0
    while kill -0 "$PROXY_PID" 2>/dev/null && [ "$j" -lt 20 ]; do
      sleep 0.2
      j=$((j + 1))
    done
    kill -9 "$PROXY_PID" 2>/dev/null || true
  fi
  rm -f "$TAILNET_PID_FILE" 2>/dev/null || true
}

start_tailnet_proxy() {
  [ -n "$TAILNET_IP" ] || return 0
  if ! command -v python3 >/dev/null 2>&1; then
    echo "[preview] 错误：缺少 python3，无法启动 Tailscale 入口转发" >&2
    exit 1
  fi
  printf '[preview] 启动 Tailscale 入口转发（仅监听 %s；不修改 Serve/Funnel/ACL）...' "$TAILNET_IP"
  python3 "$TAILNET_PROXY_SCRIPT" \
    --bind "$TAILNET_IP" \
    --forward "${ADMIN_PORT}=${ADMIN_PORT}" \
    --forward "${H5_PORT}=${H5_PORT}" \
    --label "$PROJECT_NAME" &
  PROXY_PID=$!
  (
    umask 077
    printf '%s\n' "$PROXY_PID" > "$TAILNET_PID_FILE"
  )
  trap 'cleanup_tailnet_proxy' EXIT
  trap 'cleanup_tailnet_proxy; exit 130' INT
  trap 'cleanup_tailnet_proxy; exit 143' TERM
  i=0
  until curl -fsS --noproxy '*' -m 3 "http://${TAILNET_IP}:${ADMIN_PORT}/healthz" >/dev/null 2>&1 &&
    curl -fsS --noproxy '*' -m 3 "http://${TAILNET_IP}:${H5_PORT}/healthz" >/dev/null 2>&1; do
    if ! kill -0 "$PROXY_PID" 2>/dev/null; then
      printf '\n[preview] 错误：Tailscale 入口转发提前退出（%s 上的预览端口可能被占用）\n' "$TAILNET_IP" >&2
      exit 1
    fi
    i=$((i + 1))
    if [ "$i" -gt 30 ]; then
      printf '\n[preview] 错误：Tailscale 入口在 60s 内未就绪\n' >&2
      exit 1
    fi
    printf '.'
    sleep 2
  done
  printf ' ok\n'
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

echo "[preview] compose 项目=${PROJECT_NAME}；版本=${PREVIEW_VERSION_LABEL}（${PREVIEW_APP_COMMIT}）；镜像标签=${IMAGE_TAG}"
echo "[preview] 本机入口 运营后台=http://localhost:${ADMIN_PORT}/；H5=http://localhost:${H5_PORT}/"
if [ -n "$TAILNET_IP" ]; then
  echo "[preview] Tailscale 入口 IP=${TAILNET_IP}（仅 tailnet 可达；不使用 Funnel/Serve，不改 ACL）"
else
  echo "[preview] 警告：未检测到 Tailscale IPv4，本次仅提供本机入口；请确认 Tailscale 已连接后重启环境" >&2
fi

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

echo "[preview] 导入 TEST_ 顾客、营业场次/菜单/时段及错商户夹具（幂等，按当前时间刷新场次）..."
for sql_file in \
  apps/miniapp/tests/integration/fixtures/test-customer.sql \
  apps/miniapp/tests/integration/fixtures/t12-customer-flow.sql \
  apps/miniapp/tests/integration/fixtures/i74-185-other-merchant.sql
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

# 核对同一已验提交构建的 API / H5 / admin 镜像版本标签与实际 H5 产物版本，避免混用旧镜像。
echo "[preview] 核对 API/H5/admin 镜像版本匹配（${PREVIEW_APP_COMMIT}）..."
API_CID="$(compose ps -q api)"
H5_CID="$(compose ps -q h5-web)"
ADMIN_CID="$(compose ps -q admin-web)"
API_REV="$(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$API_CID" 2>/dev/null || true)"
H5_REV="$(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$H5_CID" 2>/dev/null || true)"
ADMIN_REV="$(docker inspect --format '{{index .Config.Labels "org.opencontainers.image.revision"}}' "$ADMIN_CID" 2>/dev/null || true)"
if [ "$API_REV" != "$PREVIEW_APP_COMMIT" ] || [ "$H5_REV" != "$PREVIEW_APP_COMMIT" ] || [ "$ADMIN_REV" != "$PREVIEW_APP_COMMIT" ]; then
  echo "[preview] 错误：镜像版本不匹配（api=${API_REV:-<空>} h5=${H5_REV:-<空>} admin=${ADMIN_REV:-<空>}；期望 ${PREVIEW_APP_COMMIT}）" >&2
  exit 1
fi
H5_VERSION_JSON="$(curl -fsS "http://127.0.0.1:${H5_PORT}/preview-version.json" 2>/dev/null || true)"
if ! printf '%s' "$H5_VERSION_JSON" | grep -q "\"commit\":\"${PREVIEW_APP_COMMIT}\""; then
  echo "[preview] 错误：H5 /preview-version.json 未标记已验提交 ${PREVIEW_APP_COMMIT}：${H5_VERSION_JSON}" >&2
  exit 1
fi
echo "[preview] API/H5/admin 镜像版本一致：${PREVIEW_APP_COMMIT}（H5 /preview-version.json 已核对）"

start_tailnet_proxy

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
  if [ -n "$TAILNET_IP" ]; then TAILNET_ENABLED=1; else TAILNET_ENABLED=0; fi
  cat > "$INFO_FILE" <<EOF
app_commit=${PREVIEW_APP_COMMIT}
version=${PREVIEW_VERSION_LABEL}
image_tag=${IMAGE_TAG}
tailnet_enabled=${TAILNET_ENABLED}
tailnet_ip=${TAILNET_IP}
admin_url=${ADMIN_PUBLIC_URL}/
h5_url=${H5_PUBLIC_URL}/
h5_customer_url=${H5_PUBLIC_URL}/pages/customer/home/index?share_token=${SHARE_TOKEN}
h5_merchant_url=${H5_PUBLIC_URL}/pages/merchant/login/index
h5_redeem_confirm_url=${H5_PUBLIC_URL}/pages/merchant/redeem-confirm/index
admin_local_url=http://localhost:${ADMIN_PORT}/
h5_local_url=http://localhost:${H5_PORT}/
share_landing_url=${PUBLIC_BASE_URL}/share/${SHARE_TOKEN}
redeem_landing_base_url=${REDEEM_LANDING_BASE_URL}
merchant_id=${MERCHANT_ID}
share_token=${SHARE_TOKEN}
EOF
)
chmod 600 "$INFO_FILE"

echo "[preview] 验收信息（详见 .multica/preview-${ENV_NAME}.info；含测试分享链接，不打印 token）："
echo "[preview]   版本: ${PREVIEW_VERSION_LABEL}（${PREVIEW_APP_COMMIT}）"
if [ -n "$TAILNET_IP" ]; then
  echo "[preview]   Tailscale 运营后台: ${ADMIN_PUBLIC_URL}/"
  echo "[preview]   Tailscale H5 顾客端/商户端: ${H5_PUBLIC_URL}/"
  echo "[preview]   本机（仅此机器可打开）: 运营后台 http://localhost:${ADMIN_PORT}/；H5 http://localhost:${H5_PORT}/"
  echo "[preview]   核销二维码落地基址: ${REDEEM_LANDING_BASE_URL}（H5 Tailscale 地址）"
  echo "[preview]   Tailscale 地址仅绑定 tailnet 接口（非公网/LAN）；停止或 TTL 到期即释放端口，无持久 Serve 路由"
else
  echo "[preview]   运营后台: ${ADMIN_PUBLIC_URL}/"
  echo "[preview]   H5 顾客端/商户端: ${H5_PUBLIC_URL}/"
  echo "[preview]   核销二维码落地基址: ${REDEEM_LANDING_BASE_URL}（本机回退）"
  echo "[preview]   警告：未检测到 Tailscale IPv4，本次仅本机入口；MacPro 需启用 Tailscale 后重启环境"
fi
echo "[preview]   测试账号: TEST_platform_admin / TEST_merchant_owner / TEST_customer（隔离预览测试凭据）"
echo "[preview]   支付=Mock（PAYMENT_PROVIDER=mock）；AI 助手=降级（AI_PROVIDER 为空）；微信登录/支付=未配置降级"
echo "[preview] 全部服务已就绪，保持前台运行（Multica daemon 托管；TTL 到期或 env stop 时保留数据卷）"

# 交给前台 docker compose；清除 shell 退出 trap，使 Tailscale 入口转发进程与 compose 同属 daemon 托管的进程组。
trap - EXIT INT TERM
exec docker compose -p "$PROJECT_NAME" -f "$COMPOSE_FILE" --env-file "$ENV_FILE" up --remove-orphans
