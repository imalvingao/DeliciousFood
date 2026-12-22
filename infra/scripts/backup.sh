#!/usr/bin/env bash
# MySQL 每日全量逻辑备份（架构 §6.3）：mysqldump --single-transaction + gzip + SHA-256 校验 + 保留 N 天。
#
# 运行环境：容器化（infra/docker-compose.prod.yml 的 backup 服务使用 mysql:8.0 镜像）。
# 手动执行：
#   docker compose -f infra/docker-compose.prod.yml --env-file infra/.env.prod run --rm backup /scripts/backup.sh
#
# 环境变量：
#   MYSQL_HOST（默认 mysql） MYSQL_PORT（默认 3306） MYSQL_DATABASE（默认 deliciousfood）
#   MYSQL_USER / MYSQL_PASSWORD（应用账号，需对目标库有 SELECT/LOCK TABLES/TRIGGER/SHOW VIEW 权限）
#   BACKUP_DIR（默认 /backups）
#   BACKUP_RETENTION_DAYS（默认 7；删除超过 N 天的同名库备份及其校验文件）
#
# 输出：$BACKUP_DIR/<database>_<UTC时间戳>.sql.gz 与同名 .sha256（仅保存十六进制摘要）。
set -euo pipefail

MYSQL_HOST="${MYSQL_HOST:-mysql}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
MYSQL_DATABASE="${MYSQL_DATABASE:-deliciousfood}"
BACKUP_DIR="${BACKUP_DIR:-/backups}"
BACKUP_RETENTION_DAYS="${BACKUP_RETENTION_DAYS:-7}"

: "${MYSQL_USER:?MYSQL_USER 必填}"
: "${MYSQL_PASSWORD:?MYSQL_PASSWORD 必填}"
[[ "$BACKUP_RETENTION_DAYS" =~ ^[0-9]+$ ]] && [ "$BACKUP_RETENTION_DAYS" -ge 1 ] || {
  echo "[backup] BACKUP_RETENTION_DAYS 非法: $BACKUP_RETENTION_DAYS（正整数）" >&2
  exit 1
}

mkdir -p "$BACKUP_DIR"

ts="$(date -u +%Y%m%dT%H%M%SZ)"
out="$BACKUP_DIR/${MYSQL_DATABASE}_${ts}.sql.gz"
tmp="$out.tmp.$$"
trap 'rm -f "$tmp"' EXIT

export MYSQL_PWD="$MYSQL_PASSWORD"

# --single-transaction：InnoDB 一致性快照且不阻塞写入；--quick：流式导出不整表进内存；
# --no-tablespaces：避免需要 PROCESS 权限；--triggers：保留 audit_log 追加写触发器；
# --set-gtid-purged=OFF：兼容性更好，避免需要额外 GTID/RELOAD 权限。
mysqldump \
  -h "$MYSQL_HOST" -P "$MYSQL_PORT" -u "$MYSQL_USER" \
  --single-transaction \
  --quick \
  --skip-lock-tables \
  --triggers \
  --no-tablespaces \
  --set-gtid-purged=OFF \
  --default-character-set=utf8mb4 \
  "$MYSQL_DATABASE" | gzip -9 > "$tmp"

gzip -t "$tmp"
mv "$tmp" "$out"
trap - EXIT

hash="$(sha256sum "$out" | awk '{print $1}')"
printf '%s\n' "$hash" > "$out.sha256"

# 保留策略：按修改时间清理超过 N 天的备份与校验文件（不触碰其他库/其他文件）。
removed=0
if find "$BACKUP_DIR" -maxdepth 1 -type f -name "${MYSQL_DATABASE}_*.sql.gz*" -mmin +"$((BACKUP_RETENTION_DAYS * 1440))" | grep -q .; then
  while IFS= read -r old; do
    rm -f -- "$old"
    removed=$((removed + 1))
  done < <(find "$BACKUP_DIR" -maxdepth 1 -type f -name "${MYSQL_DATABASE}_*.sql.gz*" -mmin +"$((BACKUP_RETENTION_DAYS * 1440))")
fi

size="$(du -h "$out" | awk '{print $1}')"
echo "[backup] 完成: $out（${size}，sha256=${hash}，清理过期文件=${removed}，保留天数=${BACKUP_RETENTION_DAYS}）"
