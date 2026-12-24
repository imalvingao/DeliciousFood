#!/bin/sh
# 本地验收预览夹具场次时间刷新循环（I74-182；容器 fixture-refresh 入口）。
# 每 FIXTURE_REFRESH_INTERVAL_SECONDS（默认 900 秒）刷新一次 TEST_ 夹具场次/时段时间窗，
# 使 24h TTL 内的预览始终可预约；只更新时间，不修改库存/订单等业务数据。

set -eu

INTERVAL="${FIXTURE_REFRESH_INTERVAL_SECONDS:-900}"
SQL_FILE="${FIXTURE_REFRESH_SQL_FILE:-/scripts/preview-refresh-fixture-times.sql}"

running=1
trap 'running=0' TERM INT

while [ "$running" -eq 1 ]; do
  sleep "$INTERVAL" &
  wait $! || true
  [ "$running" -eq 1 ] || break
  if MYSQL_PWD="$MYSQL_ROOT_PASSWORD" mysql \
      -h "${MYSQL_HOST:-mysql}" -P "${MYSQL_PORT:-3306}" -uroot \
      --default-character-set=utf8mb4 "${MYSQL_DATABASE:-deliciousfood}" < "$SQL_FILE"; then
    echo "[fixture-refresh] $(date -u '+%Y-%m-%dT%H:%M:%SZ') 已刷新 TEST_ 夹具场次时间窗"
  else
    echo "[fixture-refresh] $(date -u '+%Y-%m-%dT%H:%M:%SZ') 刷新失败（下个周期重试）" >&2
  fi
done
