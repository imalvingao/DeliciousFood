#!/usr/bin/env bash
# MySQL 备份恢复脚本（架构 §6.3）：恢复 .sql.gz 备份到指定数据库，并校验可查询数据。
#
# 运行环境：容器化（infra/docker-compose.prod.yml 的 backup 服务使用 mysql:8.0 镜像，含 mysql 客户端）。
# 用法：
#   docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod \
#     run --rm backup /scripts/restore.sh /backups/<file>.sql.gz
#
# 环境变量：
#   MYSQL_HOST（默认 mysql） MYSQL_PORT（默认 3306） MYSQL_DATABASE（默认 deliciousfood，业务库名）
#   MYSQL_ROOT_PASSWORD（存在时用于创建/删除目标库并导入；仅在目标库已存在且无 root 时回退应用账号）
#   MYSQL_USER / MYSQL_PASSWORD（应用账号；无 root 凭据时使用）
#   RESTORE_DATABASE（目标库，默认 MYSQL_DATABASE；恢复演练建议用独立库如 deliciousfood_restore）
#   RESTORE_DROP_EXISTING=1（重建目标库：DROP + CREATE 后再导入；需 root 凭据）
#   RESTORE_CONFIRM=yes（目标库等于业务库 MYSQL_DATABASE，或目标库已有表时覆盖导入的显式确认）
#
# 安全保护：
#   - 恢复前校验 gzip 完整性与 .sha256（存在时），校验失败不会改动任何数据；
#   - 目标库等于 MYSQL_DATABASE 时必须显式 RESTORE_CONFIRM=yes；
#   - 目标库已存在且含表时，未显式确认/未指定重建会拒绝覆盖。
set -euo pipefail

BACKUP_FILE="${1:?用法: restore.sh <backup.sql.gz> [target-database]}"

MYSQL_HOST="${MYSQL_HOST:-mysql}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
MYSQL_DATABASE="${MYSQL_DATABASE:-deliciousfood}"
TARGET_DB="${2:-${RESTORE_DATABASE:-$MYSQL_DATABASE}}"
RESTORE_DROP_EXISTING="${RESTORE_DROP_EXISTING:-0}"
RESTORE_CONFIRM="${RESTORE_CONFIRM:-}"

die() { echo "[restore] 错误: $*" >&2; exit 1; }
log() { echo "[restore] $*"; }

[[ "$TARGET_DB" =~ ^[A-Za-z0-9_]+$ ]] || die "非法目标库名: $TARGET_DB（仅允许字母/数字/下划线）"
[ -f "$BACKUP_FILE" ] || die "备份文件不存在: $BACKUP_FILE"

# ---- 1. 恢复前校验（不通过则不改动数据库）----
gzip -t "$BACKUP_FILE" || die "备份文件 gzip 校验失败: $BACKUP_FILE"
if [ -f "${BACKUP_FILE}.sha256" ]; then
  expected="$(awk '{print $1}' "${BACKUP_FILE}.sha256" | head -n 1)"
  actual="$(sha256sum "$BACKUP_FILE" | awk '{print $1}')"
  [ -n "$expected" ] || die "校验文件为空: ${BACKUP_FILE}.sha256"
  [ "$expected" = "$actual" ] || die "sha256 校验失败（expected=$expected actual=$actual）"
  log "gzip 与 sha256 校验通过（$actual）"
else
  log "gzip 校验通过（未找到 .sha256 校验文件，跳过摘要比对）"
fi

# ---- 2. 凭据与安全确认 ----
if [ -n "${MYSQL_ROOT_PASSWORD:-}" ]; then
  IMPORT_USER="root"
  IMPORT_PASS="$MYSQL_ROOT_PASSWORD"
  CAN_ADMIN=1
else
  : "${MYSQL_USER:?缺少 MYSQL_ROOT_PASSWORD 时必须提供 MYSQL_USER}"
  : "${MYSQL_PASSWORD:?缺少 MYSQL_ROOT_PASSWORD 时必须提供 MYSQL_PASSWORD}"
  IMPORT_USER="$MYSQL_USER"
  IMPORT_PASS="$MYSQL_PASSWORD"
  CAN_ADMIN=0
fi

mysql_exec() {
  # 用法：mysql_exec <db|空> <sql>
  local db="$1" sql="$2"
  if [ -n "$db" ]; then
    MYSQL_PWD="$IMPORT_PASS" mysql -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$IMPORT_USER" --default-character-set=utf8mb4 -N -B "$db" -e "$sql"
  else
    MYSQL_PWD="$IMPORT_PASS" mysql -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$IMPORT_USER" --default-character-set=utf8mb4 -N -B -e "$sql"
  fi
}

query_scalar() {
  mysql_exec "${2:-}" "$1" 2>/dev/null | head -n 1 | tr -d '[:space:]'
}

if [ "$TARGET_DB" = "$MYSQL_DATABASE" ] && [ "$RESTORE_CONFIRM" != "yes" ]; then
  die "目标库与业务库相同（$MYSQL_DATABASE）；确需原地恢复请显式设置 RESTORE_CONFIRM=yes"
fi

db_exists="$(query_scalar "SELECT COUNT(*) FROM information_schema.SCHEMATA WHERE SCHEMA_NAME='${TARGET_DB}'")"
if [ "$db_exists" = "1" ]; then
  tables="$(query_scalar "SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA='${TARGET_DB}'")"
  log "目标库已存在：${TARGET_DB}（当前表数=${tables}）"
  if [ "$RESTORE_DROP_EXISTING" = "1" ]; then
    [ "$CAN_ADMIN" = "1" ] || die "RESTORE_DROP_EXISTING=1 需要 MYSQL_ROOT_PASSWORD（重建目标库）"
    log "RESTORE_DROP_EXISTING=1：将重建目标库 ${TARGET_DB}"
  elif [ "$tables" -gt 0 ] && [ "$RESTORE_CONFIRM" != "yes" ]; then
    die "目标库 ${TARGET_DB} 已有 ${tables} 张表；如需覆盖请设置 RESTORE_DROP_EXISTING=1（重建）或 RESTORE_CONFIRM=yes（覆盖导入）"
  fi
else
  [ "$CAN_ADMIN" = "1" ] || die "目标库 ${TARGET_DB} 不存在，创建新库需要 MYSQL_ROOT_PASSWORD"
fi

# ---- 3. 准备目标库 ----
if [ "$RESTORE_DROP_EXISTING" = "1" ]; then
  [ "$CAN_ADMIN" = "1" ] || die "RESTORE_DROP_EXISTING=1 需要 MYSQL_ROOT_PASSWORD"
  mysql_exec "" "DROP DATABASE IF EXISTS \`${TARGET_DB}\`; CREATE DATABASE \`${TARGET_DB}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
  log "已重建目标库 ${TARGET_DB}"
elif [ "$db_exists" != "1" ]; then
  [ "$CAN_ADMIN" = "1" ] || die "创建新库需要 MYSQL_ROOT_PASSWORD"
  mysql_exec "" "CREATE DATABASE \`${TARGET_DB}\` CHARACTER SET utf8mb4 COLLATE utf8mb4_0900_ai_ci;"
  log "已创建目标库 ${TARGET_DB}"
fi

# ---- 4. 导入 ----
# 兼容性处理：部分 MySQL 8.0 服务端的 SHOW CREATE TRIGGER 会返回带结尾分号的触发器 body，
# mysqldump 将其输出为 `...; */;;`，mysql 客户端导入时会在 `*/` 处报 1064。这里仅移除
# /*!50003 TRIGGER ... */ 版本注释中紧邻 `*/;;` 的结尾分号，不改变触发器语义。
TRIGGER_NORMALIZE_SED='/\/\*!50003 TRIGGER/ s/;([[:space:]]*\*\/;;)[[:space:]]*$/\1/'
log "开始导入 $BACKUP_FILE -> ${MYSQL_HOST}:${MYSQL_PORT}/${TARGET_DB}"
if ! gunzip -c "$BACKUP_FILE" | sed -E "$TRIGGER_NORMALIZE_SED" | MYSQL_PWD="$IMPORT_PASS" mysql \
  -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$IMPORT_USER" \
  --default-character-set=utf8mb4 \
  "$TARGET_DB"; then
  die "导入失败（目标库 ${TARGET_DB} 可能处于部分导入状态，请重建后重试）"
fi

# ---- 5. 导入后校验（可查询性）----
tables_after="$(query_scalar "SELECT COUNT(*) FROM information_schema.TABLES WHERE TABLE_SCHEMA='${TARGET_DB}'")"
[ -n "$tables_after" ] && [ "$tables_after" -gt 0 ] || die "导入后目标库 ${TARGET_DB} 无任何表"
platforms="$(query_scalar "SELECT COUNT(*) FROM platform" "$TARGET_DB")"
cities="$(query_scalar "SELECT COUNT(*) FROM city" "$TARGET_DB")"
merchants="$(query_scalar "SELECT COUNT(*) FROM merchant" "$TARGET_DB")"
users="$(query_scalar "SELECT COUNT(*) FROM user" "$TARGET_DB")"
flags="$(query_scalar "SELECT COUNT(*) FROM feature_flag" "$TARGET_DB")"
tariffs="$(query_scalar "SELECT COUNT(*) FROM tariff_version WHERE fee_type='saas_day_fee' AND status='active' AND amount_fen=660" "$TARGET_DB" 2>/dev/null || echo 0)"

log "恢复完成并通过可查询校验：database=${TARGET_DB} tables=${tables_after} platform=${platforms} city=${cities} merchant=${merchants} user=${users} feature_flag=${flags} tariff_660=${tariffs}"
