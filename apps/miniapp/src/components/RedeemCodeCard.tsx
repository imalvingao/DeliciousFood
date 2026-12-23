import { useEffect, useState } from 'react';
import { View, Text } from '@tarojs/components';
import QrCode from './QrCode';
import CustomerErrorNotice from './CustomerErrorNotice';
import AppButton from './AppButton';
import { formatDateTime, type CustomerErrorDisplay } from '../config/customer-flow';
import { formatRedeemCountdown, remainingSeconds } from '../config/redeem';
import type { RedeemTokenResponse } from '../services/customer';
import './RedeemCodeCard.css';

export interface RedeemCodeCardProps {
  token: RedeemTokenResponse | null;
  loading?: boolean;
  error?: CustomerErrorDisplay | null;
  onRefresh: () => void;
  title?: string;
  statusLabel?: string;
  testId?: string;
  countdownTestId?: string;
  qrTestId?: string;
  refreshTestId?: string;
  loadingTestId?: string;
  /** 仅在明确需要时展示原始核销码与二维码内容（默认隐藏，避免凭证被截图泄露；自动化测试用二维码内容属性校验） */
  showRaw?: boolean;
}

/**
 * 核销二维码卡片：展示服务端返回的 qr_payload（绝不伪造二维码），
 * 按 10 分钟 TTL 展示倒计时；过期/临期提示刷新。
 */
export default function RedeemCodeCard({
  token,
  loading = false,
  error = null,
  onRefresh,
  title = '预约核销码',
  statusLabel,
  testId = 'redeem-code',
  countdownTestId = 'redeem-countdown',
  qrTestId = 'redeem-qr',
  refreshTestId = 'redeem-code-refresh',
  loadingTestId = 'redeem-code-loading',
  showRaw = false,
}: RedeemCodeCardProps) {
  const [now, setNow] = useState(() => Date.now());

  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, []);

  const remaining = token ? remainingSeconds(token.expires_at, now) : 0;

  return (
    <View className="redeem-code-card" data-testid={testId}>
      <View className="redeem-code-card__head">
        <Text className="redeem-code-card__title">{title}</Text>
        {statusLabel ? (
          <Text className="redeem-code-card__status" data-testid={`${testId}-status`}>
            {statusLabel}
          </Text>
        ) : null}
      </View>

      {loading && !token ? (
        <Text className="redeem-code-card__hint" data-testid={loadingTestId}>
          正在获取核销码…
        </Text>
      ) : null}

      {error ? <CustomerErrorNotice display={error} title="获取核销码失败" /> : null}

      {token ? (
        <>
          <View className="redeem-code-card__qr">
            <QrCode value={token.qr_payload} size={220} testId={qrTestId} />
          </View>
          <Text
            className={`redeem-code-card__countdown ${remaining <= 0 ? 'redeem-code-card__countdown--expired' : ''}`}
            data-testid={countdownTestId}
          >
            {remaining > 0
              ? `${formatRedeemCountdown(remaining)} 后自动刷新`
              : '核销码已过期，请刷新后重新出示'}
          </Text>
          {showRaw ? (
            <>
              <Text className="redeem-code-card__raw" data-testid="redeem-token">
                {token.redeem_token}
              </Text>
              <Text className="redeem-code-card__raw" data-testid="redeem-qr-payload">
                二维码内容：{token.qr_payload}
              </Text>
            </>
          ) : null}
          <Text className="redeem-code-card__meta">有效期至：{formatDateTime(token.expires_at)}</Text>
          <Text className="redeem-code-card__hint" data-testid={`${testId}-backup-hint`}>
            动态码每 10 分钟自动刷新，请勿截图转发；无法扫码时可向店员提供订单号。
          </Text>
        </>
      ) : null}

      <AppButton
        label={loading ? '刷新中…' : '刷新核销码'}
        variant="secondary"
        testId={refreshTestId}
        disabled={loading}
        onClick={onRefresh}
      />
    </View>
  );
}
