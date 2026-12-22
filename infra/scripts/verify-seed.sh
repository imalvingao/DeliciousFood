#!/usr/bin/env bash
# 生产种子结果校验（AC-07 / AC-08，T22）：全部通过容器内 mysql 客户端查询，不依赖宿主机工具。
#
# 用法（在仓库根目录执行，先完成 migrate + seed --prod）：
#   bash infra/scripts/verify-seed.sh [compose-file] [env-file]
# 默认：infra/docker-compose.prod.yml 与 infra/.env.prod
#
# 校验项（首期运营口径）：
#   - 恰 1 平台、1 城市、1 商户、0 代理；平台名等于配置 PRODUCT_NAME（占位“夜宵共创”）且无 TEST_ 数据；
#   - 6 个平台级 feature_flag：city_agent.enabled=false、channel.external=false、
#     city_official_account.enabled=false、agent_revenue.enabled=false、
#     pilot.whitelist_only=true、billing.saas_fee=true；
#   - tariff_version：1 条 active v1 saas_day_fee 660 分（ratio_bp=0）；
#   - pilot_whitelist：首期城市与首期商户各 1 条 active/enabled，无 user 级预置。
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../.." && pwd)"
cd "$REPO_ROOT"

COMPOSE_FILE="${1:-infra/docker-compose.prod.yml}"
ENV_FILE="${2:-infra/.env.prod}"

[ -f "$COMPOSE_FILE" ] || { echo "[verify-seed] 找不到 compose 文件: $COMPOSE_FILE" >&2; exit 1; }
[ -f "$ENV_FILE" ] || { echo "[verify-seed] 找不到 env 文件: $ENV_FILE" >&2; exit 1; }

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

PRODUCT_NAME="$(read_env PRODUCT_NAME "夜宵共创")"

SQL="SELECT
 (SELECT COUNT(*) FROM platform),
 (SELECT COUNT(*) FROM city),
 (SELECT COUNT(*) FROM merchant),
 (SELECT COUNT(*) FROM agent),
 (SELECT COUNT(*) FROM feature_flag),
 (SELECT COUNT(*) FROM feature_flag WHERE feature_key='billing.saas_fee' AND enabled=1 AND killed=0),
 (SELECT COUNT(*) FROM feature_flag WHERE feature_key='pilot.whitelist_only' AND enabled=1 AND killed=0),
 (SELECT COUNT(*) FROM feature_flag WHERE feature_key='city_agent.enabled' AND enabled=0 AND killed=0),
 (SELECT COUNT(*) FROM feature_flag WHERE feature_key='channel.external' AND enabled=0 AND killed=0),
 (SELECT COUNT(*) FROM feature_flag WHERE feature_key='city_official_account.enabled' AND enabled=0 AND killed=0),
 (SELECT COUNT(*) FROM feature_flag WHERE feature_key='agent_revenue.enabled' AND enabled=0 AND killed=0),
 (SELECT COUNT(*) FROM tariff_version WHERE fee_type='saas_day_fee' AND version=1 AND amount_fen=660 AND status='active' AND ratio_bp=0),
 (SELECT COUNT(*) FROM pilot_whitelist pw JOIN city c ON pw.scope_type='city' AND pw.scope_id=c.id WHERE pw.status='active' AND pw.enabled=1),
 (SELECT COUNT(*) FROM pilot_whitelist pw JOIN merchant m ON pw.scope_type='merchant' AND pw.scope_id=m.id WHERE pw.status='active' AND pw.enabled=1),
 (SELECT COUNT(*) FROM pilot_whitelist WHERE scope_type='user'),
 (SELECT COUNT(*) FROM city WHERE LEFT(code,5)='TEST_'),
 (SELECT COUNT(*) FROM platform WHERE LEFT(name,5)='TEST_' OR name='夜宵经济共创平台'),
 (SELECT name FROM platform LIMIT 1);"

row="$(printf '%s\n' "$SQL" | compose exec -T mysql sh -c 'MYSQL_PWD="$MYSQL_PASSWORD" mysql -h127.0.0.1 -u"$MYSQL_USER" --default-character-set=utf8mb4 -N -B "$MYSQL_DATABASE"')" || {
  echo "[verify-seed] 查询数据库失败：请确认生产编排 mysql 已健康且已执行 migrate up 与 seed --prod" >&2
  exit 1
}

expected=$'1\t1\t1\t0\t6\t1\t1\t1\t1\t1\t1\t1\t1\t1\t0\t0\t0\t'"${PRODUCT_NAME}"
if [ "$row" != "$expected" ]; then
  echo "[verify-seed] 失败：生产种子/首期配置与预期不一致" >&2
  echo "  实际(TSV): $(printf '%s' "$row" | tr '\t' ' ')" >&2
  echo "  期望(TSV): $(printf '%s' "$expected" | tr '\t' ' ')" >&2
  echo "  列顺序：platform city merchant agent flag_total billing.saas_fee=1 pilot.whitelist_only=1 city_agent.enabled=0 channel.external=0 city_official_account.enabled=0 agent_revenue.enabled=0 tariff_660_v1_active whitelist_city whitelist_merchant whitelist_user test_city forbidden_platform platform_name" >&2
  exit 1
fi

echo "[verify-seed] 通过：1 平台 / 1 城市 / 1 商户 / 0 代理；6 项首期开关口径正确；"
echo "[verify-seed]       tariff_version=saas_day_fee v1 active 660 分；pilot_whitelist=城市+商户各 1；无 TEST_ 数据。"
echo "[verify-seed]       platform_name=${PRODUCT_NAME}"
