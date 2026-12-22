import { useState } from 'react';
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import FieldInput from '../../src/components/FieldInput';
import { REDEEM_CODE_MAX_LENGTH } from '../../src/config/merchant';

// 与后端 redeem_token 实际长度一致：base64url 负载（80）+ "." + 64 位十六进制签名 = 145 字符。
const LONG_REDEEM_TOKEN = `${'p'.repeat(80)}.${'a'.repeat(64)}`;

function Harness({ maxLength }: { maxLength?: number }) {
  const [value, setValue] = useState('');
  return (
    <>
      <FieldInput label="测试输入" value={value} onChange={setValue} maxLength={maxLength} />
      <span data-testid="field-value">{value}</span>
    </>
  );
}

describe('FieldInput（组件）', () => {
  it('默认不传 maxLength 时沿用 Taro 140 字符上限，其他表单字段行为不变', () => {
    render(<Harness />);
    const input = screen.getByLabelText('测试输入') as HTMLInputElement;
    expect(input.maxLength).toBe(140);

    fireEvent.change(input, { target: { value: 'x'.repeat(145) } });
    expect(screen.getByTestId('field-value').textContent).toHaveLength(140);
  });

  it('透传 maxLength 后可完整保留并回传 145 字符核销凭证', () => {
    render(<Harness maxLength={REDEEM_CODE_MAX_LENGTH} />);
    const input = screen.getByLabelText('测试输入') as HTMLInputElement;
    expect(LONG_REDEEM_TOKEN).toHaveLength(145);
    expect(input.maxLength).toBeGreaterThanOrEqual(LONG_REDEEM_TOKEN.length);

    fireEvent.change(input, { target: { value: LONG_REDEEM_TOKEN } });
    expect(input.value).toBe(LONG_REDEEM_TOKEN);
    expect(screen.getByTestId('field-value').textContent).toBe(LONG_REDEEM_TOKEN);
  });
});
