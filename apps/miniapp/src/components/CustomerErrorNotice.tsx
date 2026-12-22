import { View } from '@tarojs/components';
import AppButton from './AppButton';
import Notice from './Notice';
import { customerErrorTestId, type CustomerErrorDisplay } from '../config/customer-flow';
import './CustomerErrorNotice.css';

interface CustomerErrorNoticeProps {
  display: CustomerErrorDisplay;
  title?: string;
  testId?: string;
  onRetry?: () => void;
  retryLabel?: string;
}

/**
 * 顾客端统一错误提示（T12）：展示用户提示与错误码，并为
 * FEATURE_DISABLED / WHITELIST_REQUIRED / STOCK_INSUFFICIENT / SLOT_FULL / BOOKING_EXPIRED
 * 提供稳定的 data-testid，便于异常态自动化断言。
 */
export default function CustomerErrorNotice({
  display,
  title,
  testId,
  onRetry,
  retryLabel = '重试',
}: CustomerErrorNoticeProps) {
  return (
    <View className="customer-error-notice">
      <Notice
        variant="error"
        title={title ?? '操作失败'}
        message={display.message}
        code={display.code}
        testId={testId ?? customerErrorTestId(display.code)}
      />
      {onRetry ? (
        <View className="customer-error-notice__retry">
          <AppButton label={retryLabel} variant="secondary" onClick={onRetry} testId="customer-error-retry" />
        </View>
      ) : null}
    </View>
  );
}
