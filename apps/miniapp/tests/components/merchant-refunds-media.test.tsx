import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import MerchantRefundsPage from '../../src/pages/merchant/refunds';
import MerchantSessionMediaPage from '../../src/pages/merchant/session-media';
import { merchantState } from '../mocks/merchant-state';
import {
  createContent,
  createShareCard,
  listMerchantContents,
  uploadMediaAsset,
} from '../mocks/merchant-content-service';
import { requestBookingRefund } from '../mocks/merchant-trade-service';
import { renderWithAuth } from './helpers';
import { loginAsOwner, seedOrderMock, seedSessionMock } from './merchant-helpers';

function changeInput(label: string, value: string): void {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe('商户退款处理页（组件）', () => {
  it('按订单提交部分退款：金额转分、原因、幂等键随请求提交并展示退款单状态', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_REF_1', status: 'paid' });
    renderWithAuth(<MerchantRefundsPage />);

    await screen.findByTestId('merchant-refunds-page');
    const card = await screen.findByTestId('refund-order-booking-1');
    expect(card.textContent).toContain('BK_REF_1');
    expect(card.textContent).toContain('已支付');

    changeInput('退款金额(元) BK_REF_1', '5.5');
    changeInput('退款原因 BK_REF_1', '顾客申请');
    fireEvent.click(screen.getByTestId('refund-submit-booking-1'));

    const result = await screen.findByTestId('refund-result-booking-1');
    expect(result.textContent).toContain('5.50 元');
    expect(result.textContent).toContain('待处理');
    const success = await screen.findByTestId('refund-success');
    expect(success.textContent).toContain('退款申请已提交');
    expect(requestBookingRefund).toHaveBeenCalledTimes(1);
    const call = requestBookingRefund.mock.calls[0];
    expect(call[0]).toBe('booking-1');
    expect(call[1]).toEqual(
      expect.objectContaining({ amount_fen: 550, reason: '顾客申请', idempotency_key: expect.any(String) }),
    );
    expect(call[2]).toBe(call[1]?.idempotency_key);
    await waitFor(() => {
      expect(screen.getByTestId('refund-order-booking-1').textContent).toContain('退款中');
    });
  });

  it('留空金额按全额退款；金额非法时本地校验不发请求', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_FULL', status: 'confirmed' });
    renderWithAuth(<MerchantRefundsPage />);
    await screen.findByTestId('refund-order-booking-1');

    changeInput('退款金额(元) BK_FULL', '-1');
    fireEvent.click(screen.getByTestId('refund-submit-booking-1'));
    expect((await screen.findByTestId('refund-error')).textContent).toContain('退款金额必须为大于 0 的数字');
    expect(requestBookingRefund).not.toHaveBeenCalled();

    changeInput('退款金额(元) BK_FULL', '');
    fireEvent.click(screen.getByTestId('refund-submit-booking-1'));
    const result = await screen.findByTestId('refund-result-booking-1');
    expect(result.textContent).toContain('11.20 元');
    const body = requestBookingRefund.mock.calls[0]?.[1];
    expect(body).toBeTruthy();
    expect('amount_fen' in (body as Record<string, unknown>)).toBe(false);
  });

  it('已核销订单提交退款展示服务端 403 提示（仅平台管理员可退款）', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_REDEEMED', status: 'redeemed' });
    renderWithAuth(<MerchantRefundsPage />);

    await screen.findByTestId('refund-order-booking-1');
    expect(screen.getByTestId('refund-redeemed-hint').textContent).toContain('仅平台管理员可退款');
    fireEvent.click(screen.getByTestId('refund-submit-booking-1'));

    const errorBox = await screen.findByTestId('refund-error');
    expect(errorBox.textContent).toContain('已核销订单仅平台管理员可退款');
    expect(errorBox.textContent).toContain('FORBIDDEN');
  });

  it('查看订单退款记录与状态筛选', async () => {
    loginAsOwner();
    const order = seedOrderMock({ id: 'booking-1', booking_no: 'BK_HISTORY', status: 'refunded' });
    merchantState.bookingDetails.set('booking-1', {
      booking: order,
      payment: null,
      refunds: [
        {
          id: 'refund-h1',
          booking_id: 'booking-1',
          payment_id: 'pay-1',
          amount_fen: 1120,
          reason: '商户取消',
          status: 'succeeded',
          refunded_at: '2026-12-22T12:00:00Z',
        },
      ],
      redemption: null,
    });
    seedOrderMock({ id: 'booking-2', booking_no: 'BK_PAID', status: 'paid' });
    renderWithAuth(<MerchantRefundsPage />);
    await screen.findByTestId('refunds-list');

    fireEvent.click(screen.getByTestId('refund-filter-refunded'));
    expect(screen.getByTestId('refund-order-booking-1')).toBeTruthy();
    expect(screen.queryByTestId('refund-order-booking-2')).toBeNull();

    fireEvent.click(screen.getByTestId('refund-filter-all'));
    fireEvent.click(screen.getByTestId('refund-history-booking-1'));
    const panel = await screen.findByTestId('refund-history-panel-booking-1');
    expect(panel.textContent).toContain('refund-h1');
    expect(panel.textContent).toContain('11.20 元');
    expect(panel.textContent).toContain('已退款');
    expect(panel.textContent).toContain('商户取消');
    expect(screen.getByTestId('refund-record-refund-h1')).toBeTruthy();
  });
});

describe('商户场次素材页（组件）', () => {
  it('完整流程：选择图片上传素材 → 发布内容 → 删除内容 → 生成分享卡', async () => {
    loginAsOwner();
    seedSessionMock();
    renderWithAuth(<MerchantSessionMediaPage />);

    await screen.findByTestId('merchant-session-media-page');
    await waitFor(() => expect(listMerchantContents).toHaveBeenCalled());

    fireEvent.click(screen.getByTestId('media-pick-image'));
    await waitFor(() => {
      expect((screen.getByLabelText('素材文件地址') as HTMLInputElement).value).toContain('data:image/png');
    });
    changeInput('素材文件名', 'TEST_photo.png');
    fireEvent.click(screen.getByTestId('media-upload'));

    const assetRow = await screen.findByTestId('media-asset-media-1');
    expect(assetRow.textContent).toContain('ready');
    expect(uploadMediaAsset).toHaveBeenCalledWith(
      expect.objectContaining({
        mediaType: 'image',
        mimeType: 'image/png',
        filename: 'TEST_photo.png',
      }),
    );
    await waitFor(() => {
      expect((screen.getByLabelText('媒体 URL（逗号分隔）') as HTMLInputElement).value).toContain('https://example.test/media/');
    });

    changeInput('内容标题', 'TEST_夜宵上新');
    changeInput('内容正文', '今晚有新品');
    fireEvent.click(screen.getByTestId('content-create'));
    const content = await screen.findByTestId('content-content-1');
    expect(content.textContent).toContain('TEST_夜宵上新');
    expect(content.textContent).toContain('note');
    expect(content.textContent).toContain('待审核');
    expect(createContent).toHaveBeenCalledWith(
      expect.objectContaining({
        type: 'note',
        title: 'TEST_夜宵上新',
        body: '今晚有新品',
        media_urls: [expect.stringContaining('https://example.test/media/')],
        draft: false,
      }),
    );

    fireEvent.click(screen.getByTestId('content-delete-content-1'));
    await waitFor(() => {
      expect(screen.queryByTestId('content-content-1')).toBeNull();
    });

    fireEvent.click(screen.getByTestId('share-card-create'));
    const card = await screen.findByTestId('share-card-result');
    expect(card.textContent).toContain('落地页');
    expect(card.textContent).toContain('https://example.test/share/share-card-');
    expect(card.textContent).toContain('海报');
    expect(createShareCard).toHaveBeenCalledWith(
      expect.objectContaining({
        merchant_id: 'm-1',
        session_id: 'session-1',
        channel: 'wechat',
      }),
    );
  });

  it('内容标题为空时本地校验；素材上传 FEATURE_DISABLED 时展示功能关闭降级提示', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantSessionMediaPage />);
    await screen.findByTestId('merchant-session-media-page');

    fireEvent.click(screen.getByTestId('content-create'));
    expect((await screen.findByTestId('session-media-error')).textContent).toContain('请填写内容标题');
    expect(createContent).not.toHaveBeenCalled();

    changeInput('素材文件地址', 'data:image/png;base64,AAAA');
    uploadMediaAsset.mockRejectedValueOnce(
      new ApiError({
        code: 'FEATURE_DISABLED',
        status: 403,
        message: '内容发布功能未开启',
        details: { feature_key: 'content.creation' },
      }),
    );
    fireEvent.click(screen.getByTestId('media-upload'));
    const unavailable = await screen.findByTestId('session-media-unavailable');
    expect(unavailable.textContent).toContain('功能开关可能未开启');
    expect(unavailable.textContent).toContain('FEATURE_DISABLED');
  });

  it('初始化接口 501 时展示不可用降级且不阻断页面渲染', async () => {
    loginAsOwner();
    listMerchantContents.mockRejectedValueOnce(
      new ApiError({ code: 'NOT_IMPLEMENTED', status: 501, message: '功能开发中，敬请期待' }),
    );
    renderWithAuth(<MerchantSessionMediaPage />);

    const unavailable = await screen.findByTestId('session-media-unavailable');
    expect(unavailable.textContent).toContain('内容/素材能力暂不可用');
    expect(unavailable.textContent).toContain('NOT_IMPLEMENTED');
    expect(screen.getByTestId('media-upload-card')).toBeTruthy();
    expect(screen.getByTestId('share-card-section')).toBeTruthy();
  });

  it('会话失效（401）清理会话并跳转商户登录', async () => {
    loginAsOwner();
    listMerchantContents.mockRejectedValueOnce(
      new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '登录状态已失效' }),
    );
    renderWithAuth(<MerchantSessionMediaPage />);
    expect(await screen.findByTestId('login-required')).toBeTruthy();
  });
});
