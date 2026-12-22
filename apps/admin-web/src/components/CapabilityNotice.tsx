// 能力未就绪 / 功能开关关闭 / 一般错误统一提示。
// NOT_IMPLEMENTED（T18/T20 等后续接口尚未接入）以信息提示展示，避免误报系统故障；
// FEATURE_DISABLED 展示开关关闭状态与 feature_key；其余错误交给 ApiErrorAlert。

import { Alert, Space, Typography } from 'antd';
import ApiErrorAlert from '@/components/ApiErrorAlert';
import { describeApiError } from '@/lib/errors';

export interface CapabilityNoticeProps {
  error: unknown;
  onRetry?: () => void;
  notImplementedTitle?: string;
  notImplementedDescription?: string;
}

export default function CapabilityNotice({
  error,
  onRetry,
  notImplementedTitle = '接口尚未接入',
  notImplementedDescription = '该页面依赖的服务端接口尚未就绪（NOT_IMPLEMENTED），当前以空数据状态展示，不编造数据。',
}: CapabilityNoticeProps) {
  if (!error) return null;
  const info = describeApiError(error);

  if (info.code === 'NOT_IMPLEMENTED') {
    return (
      <Alert
        data-testid="capability-not-implemented"
        type="info"
        showIcon
        message={notImplementedTitle}
        description={notImplementedDescription}
      />
    );
  }

  if (info.code === 'FEATURE_DISABLED') {
    const featureKey =
      typeof info.details?.feature_key === 'string' ? info.details.feature_key : undefined;
    return (
      <Alert
        data-testid="capability-feature-disabled"
        type="warning"
        showIcon
        message="功能开关未开启"
        description={
          <Space direction="vertical" size={2}>
            <Typography.Text>{info.message || '该功能暂未开放'}</Typography.Text>
            {featureKey ? (
              <Typography.Text type="secondary">功能开关：{featureKey}</Typography.Text>
            ) : null}
          </Space>
        }
      />
    );
  }

  return <ApiErrorAlert error={error} onRetry={onRetry} />;
}
