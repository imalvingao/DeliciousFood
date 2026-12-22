// 统一 API 错误提示：展示 code 标签 + 中文提示（含 FEATURE_DISABLED / WHITELIST_REQUIRED / FORBIDDEN）
// + 字段校验错误 + request_id，并支持重试。

import { Alert, Button, Space, Tag, Typography } from 'antd';
import { describeApiError } from '@/lib/errors';

export interface ApiErrorAlertProps {
  error: unknown;
  title?: string;
  onRetry?: () => void;
  style?: React.CSSProperties;
}

export default function ApiErrorAlert({ error, title, onRetry, style }: ApiErrorAlertProps) {
  const info = describeApiError(error);
  const featureKey =
    typeof info.details?.feature_key === 'string'
      ? info.details.feature_key
      : typeof (info.details?.error as { feature_key?: unknown } | undefined)?.feature_key === 'string'
        ? String((info.details?.error as { feature_key: string }).feature_key)
        : undefined;

  const description = (
    <Space direction="vertical" size={4}>
      {title ? <Typography.Text>{info.message}</Typography.Text> : null}
      {featureKey ? <Typography.Text type="secondary">功能开关：{featureKey}</Typography.Text> : null}
      {info.fieldErrors.length > 0 ? (
        <ul style={{ margin: 0, paddingLeft: 18 }}>
          {info.fieldErrors.map((fieldError) => (
            <li key={`${fieldError.field}:${fieldError.message}`}>
              {fieldError.field}：{fieldError.message}
            </li>
          ))}
        </ul>
      ) : null}
      {info.requestId ? <Typography.Text type="secondary">请求 ID：{info.requestId}</Typography.Text> : null}
    </Space>
  );

  return (
    <Alert
      data-testid="api-error-alert"
      style={style}
      type="error"
      showIcon
      message={
        <Space wrap size={8}>
          <span>{title ?? info.message}</span>
          <Tag color="red" data-testid="api-error-code">
            {info.code}
          </Tag>
        </Space>
      }
      description={description}
      action={
        onRetry ? (
          <Button size="small" onClick={onRetry}>
            重试
          </Button>
        ) : undefined
      }
    />
  );
}
