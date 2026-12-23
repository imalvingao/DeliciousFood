import { useMemo } from 'react';
import { View, Text, Image } from '@tarojs/components';
import qrcode from 'qrcode-generator';
import './QrCode.css';

export interface QrCodeProps {
  /** 服务端下发的二维码内容（qr_payload）；为空或生成失败时展示错误占位，绝不伪造二维码 */
  value?: string | null;
  size?: number;
  testId?: string;
  label?: string;
}

export function buildQrDataUrl(value?: string | null, cellSize = 4, margin = 4): string | null {
  const text = (value ?? '').trim();
  if (!text) {
    return null;
  }
  try {
    const qr = qrcode(0, 'M');
    qr.addData(text, 'Byte');
    qr.make();
    return qr.createDataURL(cellSize, margin);
  } catch {
    return null;
  }
}

export default function QrCode({ value, size = 220, testId = 'qr-code', label = '核销二维码' }: QrCodeProps) {
  const dataUrl = useMemo(() => buildQrDataUrl(value), [value]);
  if (!dataUrl) {
    return (
      <View className="qr-code qr-code--error" data-testid={`${testId}-error`} role="img" aria-label={label}>
        <Text className="qr-code__error-text">二维码生成失败，请点击刷新重试</Text>
      </View>
    );
  }
  return (
    <View
      className="qr-code"
      data-testid={testId}
      data-qr-value={value ?? ''}
      role="img"
      aria-label={label}
      style={{ width: `${size}px`, height: `${size}px` }}
    >
      <Image className="qr-code__image" src={dataUrl} aria-label={label} data-testid={`${testId}-image`} />
    </View>
  );
}
