import { Typography } from 'antd';
import { formatJson } from '@/lib/format';

export interface JsonBlockProps {
  value: unknown;
  maxHeight?: number;
}

export default function JsonBlock({ value, maxHeight = 240 }: JsonBlockProps) {
  return (
    <pre
      style={{
        margin: 0,
        padding: 12,
        background: '#fafafa',
        border: '1px solid #f0f0f0',
        borderRadius: 6,
        fontSize: 12,
        lineHeight: 1.5,
        overflow: 'auto',
        maxHeight,
        whiteSpace: 'pre-wrap',
        wordBreak: 'break-all',
      }}
    >
      {formatJson(value)}
    </pre>
  );
}

export function JsonInline({ value }: { value: unknown }) {
  const text = formatJson(value);
  if (text === '-') {
    return <Typography.Text type="secondary">-</Typography.Text>;
  }
  const singleLine = text.replace(/\s+/g, ' ');
  return (
    <Typography.Text code style={{ whiteSpace: 'normal', wordBreak: 'break-all' }}>
      {singleLine.length > 120 ? `${singleLine.slice(0, 120)}…` : singleLine}
    </Typography.Text>
  );
}
