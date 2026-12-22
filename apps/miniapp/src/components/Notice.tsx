import { View, Text } from '@tarojs/components';
import type { ApiErrorDisplay } from '../services/errors';
import './Notice.css';

type NoticeVariant = 'info' | 'success' | 'warning' | 'error';

interface NoticeProps {
  variant?: NoticeVariant;
  title?: string;
  message?: string;
  /** 服务端错误码（展示为“错误码：XXX”，便于联调与自动化断言） */
  code?: string;
  testId?: string;
}

export default function Notice({
  variant = 'info',
  title,
  message,
  code,
  testId,
}: NoticeProps) {
  return (
    <View className={`notice notice--${variant}`} data-testid={testId} role="status">
      {title ? <Text className="notice__title">{title}</Text> : null}
      {message ? <Text className="notice__message">{message}</Text> : null}
      {code ? <Text className="notice__code">错误码：{code}</Text> : null}
    </View>
  );
}

/** 由 ApiErrorDisplay 渲染错误提示（含错误码与可选附加说明）。 */
export function ApiErrorNotice({
  display,
  message,
  testId,
  title,
}: {
  display: ApiErrorDisplay;
  message?: string;
  testId?: string;
  title?: string;
}) {
  return (
    <Notice
      variant="error"
      title={title ?? '操作失败'}
      message={message ?? display.message}
      code={display.code}
      testId={testId}
    />
  );
}
