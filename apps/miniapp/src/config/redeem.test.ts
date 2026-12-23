import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  REDEEM_REFRESH_THRESHOLD_SECONDS,
  formatRedeemCountdown,
  remainingSeconds,
  shouldRefreshRedeemCode,
} from './redeem.ts';

test('remainingSeconds：返回非负剩余秒数，无效时间按 0', () => {
  const now = Date.parse('2026-12-22T10:00:00Z');
  assert.equal(remainingSeconds('2026-12-22T10:00:30Z', now), 30);
  assert.equal(remainingSeconds('2026-12-22T09:59:59Z', now), 0);
  assert.equal(remainingSeconds(undefined, now), 0);
  assert.equal(remainingSeconds('not-a-date', now), 0);
});

test('formatRedeemCountdown：mm:ss 补零，负数归零', () => {
  assert.equal(formatRedeemCountdown(0), '00:00');
  assert.equal(formatRedeemCountdown(59), '00:59');
  assert.equal(formatRedeemCountdown(60), '01:00');
  assert.equal(formatRedeemCountdown(599), '09:59');
  assert.equal(formatRedeemCountdown(-5), '00:00');
});

test('shouldRefreshRedeemCode：剩余不足 60 秒或过期需刷新，正常有效期不刷新', () => {
  const now = Date.parse('2026-12-22T10:00:00Z');
  assert.equal(REDEEM_REFRESH_THRESHOLD_SECONDS, 60);
  assert.equal(shouldRefreshRedeemCode('2026-12-22T10:05:00Z', now), false);
  assert.equal(shouldRefreshRedeemCode('2026-12-22T10:01:01Z', now), false);
  assert.equal(shouldRefreshRedeemCode('2026-12-22T10:01:00Z', now), true);
  assert.equal(shouldRefreshRedeemCode('2026-12-22T09:59:00Z', now), true);
  assert.equal(shouldRefreshRedeemCode(undefined, now), true);
  assert.equal(shouldRefreshRedeemCode('2026-12-22T10:02:00Z', now, 180), true);
});
