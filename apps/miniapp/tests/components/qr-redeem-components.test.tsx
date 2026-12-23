import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import QrCode, { buildQrDataUrl } from '../../src/components/QrCode';
import RedeemCodeCard from '../../src/components/RedeemCodeCard';

const FUTURE = '2099-01-01T00:00:00Z';
const PAST = '2020-01-01T00:00:00Z';

describe('QrCode 与核销码卡片（组件）', () => {
  it('buildQrDataUrl 为有效内容生成真实二维码 data URL，空值返回 null', () => {
    const first = buildQrDataUrl('https://shop.example.com/pages/merchant/redeem-confirm/index?code=abc');
    const second = buildQrDataUrl('dfredeem://token-2');
    expect(first).toMatch(/^data:image\/(gif|png);base64,/);
    expect(second).toMatch(/^data:image\/(gif|png);base64,/);
    expect(first).not.toBe(second);
    expect(buildQrDataUrl('')).toBeNull();
    expect(buildQrDataUrl('   ')).toBeNull();
    expect(buildQrDataUrl(null)).toBeNull();
  });

  it('QrCode 渲染服务端内容且不含伪造图；内容为空时展示错误占位', () => {
    const { unmount } = render(<QrCode value="https://shop.example.com/landing?code=t" testId="test-qr" />);
    const qr = screen.getByTestId('test-qr');
    expect(qr.getAttribute('data-qr-value')).toBe('https://shop.example.com/landing?code=t');
    const image = screen.getByTestId('test-qr-image') as HTMLImageElement;
    expect(image.getAttribute('src')).toMatch(/^data:image\/(gif|png);base64,/);
    expect(screen.queryByTestId('test-qr-error')).toBeNull();
    unmount();

    render(<QrCode value="" testId="broken-qr" />);
    expect(screen.getByTestId('broken-qr-error').textContent).toContain('二维码生成失败');
    expect(screen.queryByTestId('broken-qr-image')).toBeNull();
    expect(document.querySelectorAll('img')).toHaveLength(0);
  });

  it('RedeemCodeCard 展示加载/错误、服务端二维码、倒计时与刷新回调', () => {
    const onRefresh = vi.fn();
    const { rerender } = render(
      <RedeemCodeCard token={null} loading error={null} onRefresh={onRefresh} testId="card" />,
    );
    expect(screen.getByTestId('card')).toBeTruthy();
    expect(screen.getByTestId('redeem-code-loading')).toBeTruthy();
    expect(screen.getByTestId('card').textContent).toContain('正在获取核销码');
    expect(screen.queryByTestId('redeem-qr')).toBeNull();

    rerender(
      <RedeemCodeCard
        token={null}
        loading={false}
        error={{ code: 'NETWORK_ERROR', message: '网络连接失败', fieldErrors: [], retryable: true }}
        onRefresh={onRefresh}
        testId="card"
      />,
    );
    expect(screen.getByTestId('card').textContent).toContain('获取核销码失败');
    expect(screen.getByTestId('card').textContent).toContain('NETWORK_ERROR');
    expect(screen.queryByTestId('redeem-qr')).toBeNull();

    rerender(
      <RedeemCodeCard
        token={{
          redeem_token: 'rdm_token.sig',
          expires_at: FUTURE,
          qr_payload: 'https://shop.example.com/pages/merchant/redeem-confirm/index?code=rdm_token.sig',
        }}
        loading={false}
        error={null}
        onRefresh={onRefresh}
        statusLabel="待接单"
        testId="card"
      />,
    );
    expect(screen.getByTestId('redeem-qr').getAttribute('data-qr-value')).toContain(
      'https://shop.example.com/pages/merchant/redeem-confirm/index?code=rdm_token.sig',
    );
    expect(screen.getByTestId('redeem-qr-image')).toBeTruthy();
    expect(screen.getByTestId('card-status').textContent).toBe('待接单');
    expect(screen.getByTestId('redeem-countdown').textContent).toContain('后自动刷新');
    // D5：默认不展示完整 token / 落地 URL 明文，仅保留二维码、倒计时、有效期与订单号备用提示
    expect(screen.queryByTestId('redeem-token')).toBeNull();
    expect(screen.queryByTestId('redeem-qr-payload')).toBeNull();
    expect(screen.getByTestId('card').textContent).not.toContain('rdm_token.sig');
    expect(screen.getByTestId('card').textContent).toContain('有效期至');
    const backupHint = screen.getByTestId('card-backup-hint');
    expect(backupHint.textContent).toContain('订单号');
    expect(backupHint.textContent).toContain('10 分钟');

    fireEvent.click(screen.getByTestId('redeem-code-refresh'));
    expect(onRefresh).toHaveBeenCalledTimes(1);
  });

  it('RedeemCodeCard 过期提示刷新，刷新中禁用按钮，默认隐藏原始凭证', () => {
    const onRefresh = vi.fn();
    const { rerender } = render(
      <RedeemCodeCard
        token={{ redeem_token: 'expired.token', expires_at: PAST, qr_payload: 'https://shop.example.com/x?code=expired.token' }}
        onRefresh={onRefresh}
        loading={false}
      />,
    );
    expect(screen.getByTestId('redeem-countdown').textContent).toContain('核销码已过期');
    expect(screen.queryByTestId('redeem-token')).toBeNull();
    expect(screen.queryByTestId('redeem-qr-payload')).toBeNull();
    expect(screen.getByTestId('redeem-qr')).toBeTruthy();
    expect(screen.getByTestId('redeem-code-backup-hint').textContent).toContain('订单号');
    expect(screen.getByTestId('redeem-code').textContent).not.toContain('expired.token');

    rerender(
      <RedeemCodeCard
        token={{ redeem_token: 'expired.token', expires_at: PAST, qr_payload: 'https://shop.example.com/x?code=expired.token' }}
        onRefresh={onRefresh}
        loading
      />,
    );
    const refresh = screen.getByTestId('redeem-code-refresh');
    expect(refresh.getAttribute('data-disabled')).toBe('true');
    expect(refresh.textContent).toContain('刷新中');
    fireEvent.click(refresh);
    expect(onRefresh).not.toHaveBeenCalled();
  });
});
