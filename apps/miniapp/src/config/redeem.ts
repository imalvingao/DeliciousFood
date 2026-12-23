/**
 * 核销码展示的纯前端辅助（I74-185）：有效期倒计时与刷新判定。
 * 不依赖 Taro，便于单测覆盖边界（过期、临界刷新、无效时间）。
 */

export const REDEEM_REFRESH_THRESHOLD_SECONDS = 60;

export function remainingSeconds(expiresAt: string | null | undefined, nowMs: number = Date.now()): number {
  if (!expiresAt) {
    return 0;
  }
  const expiry = Date.parse(expiresAt);
  if (Number.isNaN(expiry)) {
    return 0;
  }
  return Math.max(0, Math.floor((expiry - nowMs) / 1000));
}

/** 格式化为 mm:ss（超过 60 分钟按总分钟展示）。 */
export function formatRedeemCountdown(seconds: number): string {
  const safe = Math.max(0, Math.floor(seconds));
  const minutes = Math.floor(safe / 60);
  const rest = safe % 60;
  return `${String(minutes).padStart(2, '0')}:${String(rest).padStart(2, '0')}`;
}

/** 剩余不足刷新阈值（默认 60 秒）或已过期时提示刷新新码；旧码到期自然失效。 */
export function shouldRefreshRedeemCode(
  expiresAt: string | null | undefined,
  nowMs: number = Date.now(),
  thresholdSeconds: number = REDEEM_REFRESH_THRESHOLD_SECONDS,
): boolean {
  if (!expiresAt) {
    return true;
  }
  return remainingSeconds(expiresAt, nowMs) <= thresholdSeconds;
}
