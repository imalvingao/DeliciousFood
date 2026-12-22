#!/usr/bin/env bash
# 每日备份循环（infra/docker-compose.prod.yml 的 backup 服务入口）。
# 启动后立即执行一次备份，随后每隔 BACKUP_INTERVAL_SECONDS 秒执行一次。
# 单次失败不退出容器（打印错误并在下一周期重试），收到 SIGTERM/SIGINT 优雅退出。
set -euo pipefail

INTERVAL="${BACKUP_INTERVAL_SECONDS:-86400}"
[[ "$INTERVAL" =~ ^[0-9]+$ ]] && [ "$INTERVAL" -ge 60 ] || {
  echo "[backup-loop] BACKUP_INTERVAL_SECONDS 非法: $INTERVAL（须为 >=60 的整数秒）" >&2
  exit 1
}

stop() {
  echo "[backup-loop] 收到停止信号，退出"
  exit 0
}
trap stop TERM INT

while true; do
  if ! bash /scripts/backup.sh; then
    echo "[backup-loop] 本次备份失败，将在 ${INTERVAL}s 后重试" >&2
  fi
  sleep "$INTERVAL" &
  wait $! || true
done
