import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import MerchantOrdersPage from '../../src/pages/merchant/orders';
import MerchantRedeemPage from '../../src/pages/merchant/redeem';
import { merchantState } from '../mocks/merchant-state';
import {
  cancelBooking,
  confirmMerchantOrder,
  getPrepSummary,
  listMerchantOrders,
  redeemMerchant,
  updateTimeSlots,
} from '../mocks/merchant-trade-service';
import { redirectTo } from '../mocks/taro';
import { renderWithAuth } from './helpers';
import { loginAsOwner, seedOrderMock, seedSessionMock, seedTimeSlotMock } from './merchant-helpers';

// 与后端 redeem_token 实际长度一致：base64url 负载 + "." + 64 位十六进制签名 = 145 字符。
const LONG_REDEEM_TOKEN = `${'p'.repeat(80)}.${'a'.repeat(64)}`;

function changeInput(label: string, value: string): void {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

describe('商户订单管理页（组件）', () => {
  it('订单列表渲染、状态筛选、接单确认与取消订单（含退款提示）', async () => {
    loginAsOwner();
    seedSessionMock();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK0001', status: 'paid' });
    seedOrderMock({ id: 'booking-2', booking_no: 'BK0002', status: 'confirmed' });
    renderWithAuth(<MerchantOrdersPage />);

    const list = await screen.findByTestId('orders-list');
    expect(list.textContent).toContain('BK0001');
    expect(list.textContent).toContain('BK0002');
    expect(list.textContent).toContain('测试烤串×2');

    fireEvent.click(screen.getByTestId('confirm-order-booking-1'));
    await waitFor(() => {
      expect(screen.getByTestId('order-booking-1').textContent).toContain('已确认');
    });
    expect(confirmMerchantOrder).toHaveBeenCalledWith('booking-1');
    expect((await screen.findByTestId('orders-success')).textContent).toContain('已接单确认');

    fireEvent.click(screen.getByTestId('cancel-order-booking-2'));
    await waitFor(() => {
      expect(screen.getByTestId('order-booking-2').textContent).toContain('已取消');
    });
    expect(cancelBooking).toHaveBeenCalledWith('booking-2', { reason: '商户取消订单' });
    const success = await screen.findByTestId('orders-success');
    expect(success.textContent).toContain('已发起退款');
    expect(success.textContent).toContain('11.20 元');

    fireEvent.click(screen.getByTestId('order-filter-redeemed'));
    await waitFor(() => {
      expect(listMerchantOrders).toHaveBeenCalledWith(
        expect.objectContaining({ page: 1, page_size: 50, status: 'redeemed' }),
      );
    });
  });

  it('订单详情展示支付、退款记录与顾客待确认地点变更', async () => {
    loginAsOwner();
    seedSessionMock();
    const order = seedOrderMock({ id: 'booking-1', booking_no: 'BK0001', status: 'paid' });
    merchantState.bookingDetails.set('booking-1', {
      booking: order,
      payment: { id: 'pay-1', booking_id: 'booking-1', provider: 'mock', amount_fen: 1120, status: 'paid' },
      refunds: [
        {
          id: 'refund-1',
          booking_id: 'booking-1',
          payment_id: 'pay-1',
          amount_fen: 500,
          reason: '部分退款',
          status: 'succeeded',
        },
      ],
      redemption: null,
      change_acknowledgement_required: true,
    });
    renderWithAuth(<MerchantOrdersPage />);

    await screen.findByTestId('orders-list');
    fireEvent.click(screen.getByTestId('order-detail-booking-1'));

    const panel = await screen.findByTestId('order-detail-panel-booking-1');
    expect(panel.textContent).toContain('顾客待确认地点变更');
    expect(panel.textContent).toContain('退款');
    expect(panel.textContent).toContain('5.00 元');
    expect(panel.textContent).toContain('部分退款');
    expect(panel.textContent).toContain('mock · paid');
  });

  it('备菜汇总与时段管理：展示菜品/时段汇总并更新容量与关闭时段', async () => {
    loginAsOwner();
    seedSessionMock({
      slots: [seedTimeSlotMock({ id: 'slot-1', capacity: 20, booked_count: 4 })],
    });
    merchantState.prepSummaries.set('session-1', {
      session_id: 'session-1',
      session_item_summary: [{ name: '测试烤串', sold_qty: 8, total_qty: 20 }],
      slot_summary: [{ slot_id: 'slot-1', party_count: 4, booking_count: 2 }],
      generated_at: '2026-12-22T10:00:00Z',
    });
    renderWithAuth(<MerchantOrdersPage />);

    const prep = await screen.findByTestId('prep-summary');
    expect(prep.textContent).toContain('测试烤串');
    expect(prep.textContent).toContain('备菜数量 8');
    expect(prep.textContent).toContain('合计就餐人数 4');
    expect(screen.getByTestId('prep-slot-slot-1').textContent).toContain('就餐人数 4');

    changeInput('调整时段容量 slot-1', '30');
    fireEvent.click(screen.getByTestId('order-slot-save-slot-1'));
    await waitFor(() => {
      expect(updateTimeSlots).toHaveBeenCalledWith([{ id: 'slot-1', capacity: 30 }]);
    });
    await waitFor(() => {
      expect(screen.getByTestId('order-slot-slot-1').textContent).toContain('容量 30');
    });

    fireEvent.click(screen.getByTestId('order-slot-toggle-slot-1'));
    await waitFor(() => {
      expect(updateTimeSlots).toHaveBeenCalledWith([{ id: 'slot-1', status: 'closed' }]);
    });
    await waitFor(() => {
      expect(screen.getByTestId('order-slot-slot-1').textContent).toContain('已关闭');
    });
    expect(getPrepSummary).toHaveBeenCalledWith('session-1');
  });

  it('快速核销：成功提示核销成功；重复核销展示 ALREADY_REDEEMED；支持单个点号凭证', async () => {
    loginAsOwner();
    seedSessionMock();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_REDEEM_1', status: 'confirmed' });
    seedOrderMock({ id: 'booking-2', booking_no: 'BK_REDEEM_2', status: 'confirmed' });
    merchantState.redeemTokens.set('token.sig', 'BK_REDEEM_2');
    renderWithAuth(<MerchantOrdersPage />);
    await screen.findByTestId('orders-list');

    changeInput('核销码或订单号', 'BK_REDEEM_1');
    fireEvent.click(screen.getByTestId('redeem-submit'));
    const success = await screen.findByTestId('orders-redeem-success');
    expect(success.textContent).toContain('核销成功');
    expect(redeemMerchant).toHaveBeenCalledWith({ booking_no: 'BK_REDEEM_1' });

    fireEvent.click(screen.getByTestId('redeem-submit'));
    const duplicate = await screen.findByTestId('orders-redeem-duplicate');
    expect(duplicate.textContent).toContain('已核销');
    expect(duplicate.textContent).toContain('ALREADY_REDEEMED');

    changeInput('核销码或订单号', 'token.sig');
    fireEvent.click(screen.getByTestId('redeem-submit'));
    await waitFor(() => {
      expect(redeemMerchant).toHaveBeenCalledWith({ redeem_token: 'token.sig' });
    });
  });

  it('快速核销：145 字符 redeem_token 输入不被截断并完整提交', async () => {
    loginAsOwner();
    seedSessionMock();
    seedOrderMock({ id: 'booking-long', booking_no: 'BK_LONG_TOKEN', status: 'confirmed' });
    merchantState.redeemTokens.set(LONG_REDEEM_TOKEN, 'BK_LONG_TOKEN');
    renderWithAuth(<MerchantOrdersPage />);
    await screen.findByTestId('orders-list');

    const input = screen.getByLabelText('核销码或订单号') as HTMLInputElement;
    expect(LONG_REDEEM_TOKEN).toHaveLength(145);
    expect(input.maxLength).toBeGreaterThanOrEqual(LONG_REDEEM_TOKEN.length);

    changeInput('核销码或订单号', LONG_REDEEM_TOKEN);
    expect(input.value).toBe(LONG_REDEEM_TOKEN);

    fireEvent.click(screen.getByTestId('redeem-submit'));
    const success = await screen.findByTestId('orders-redeem-success');
    expect(success.textContent).toContain('核销成功');
    expect(redeemMerchant).toHaveBeenCalledWith({ redeem_token: LONG_REDEEM_TOKEN });
  });
});

describe('商户核销页（组件）', () => {
  it('按订单号核销成功，展示订单与核销记录信息', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_REDEEM_3', status: 'confirmed' });
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');

    changeInput('订单号或核销凭证', ' BK_REDEEM_3 ');
    fireEvent.click(screen.getByTestId('redeem-submit'));

    const card = await screen.findByTestId('redeem-success-card');
    expect(card.textContent).toContain('核销成功');
    expect(card.textContent).toContain('BK_REDEEM_3');
    expect(card.textContent).toContain('核销记录');
    expect(redeemMerchant).toHaveBeenCalledWith({ booking_no: 'BK_REDEEM_3' });
  });

  it('核销凭证（含单个点号）按 redeem_token 提交，并可查询订单可核销状态', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_TOKEN_TARGET', status: 'confirmed' });
    merchantState.redeemTokens.set('tok.sig', 'BK_TOKEN_TARGET');
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');

    changeInput('订单号或核销凭证', 'tok.sig');
    fireEvent.click(screen.getByTestId('redeem-lookup'));
    const lookupCard = await screen.findByTestId('redeem-lookup-card');
    expect(lookupCard.textContent).toContain('可核销');
    expect(screen.getByTestId('redeem-lookup-can-redeem').textContent).toBe('可核销');

    fireEvent.click(screen.getByTestId('redeem-submit'));
    await screen.findByTestId('redeem-success-card');
    expect(redeemMerchant).toHaveBeenLastCalledWith({ redeem_token: 'tok.sig' });
  });

  it('145 字符 redeem_token 输入不被截断，查询与核销均完整提交', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-long', booking_no: 'BK_LONG_TOKEN', status: 'confirmed' });
    merchantState.redeemTokens.set(LONG_REDEEM_TOKEN, 'BK_LONG_TOKEN');
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');

    const input = screen.getByLabelText('订单号或核销凭证') as HTMLInputElement;
    expect(LONG_REDEEM_TOKEN).toHaveLength(145);
    expect(input.maxLength).toBeGreaterThanOrEqual(LONG_REDEEM_TOKEN.length);

    changeInput('订单号或核销凭证', LONG_REDEEM_TOKEN);
    expect(input.value).toBe(LONG_REDEEM_TOKEN);

    fireEvent.click(screen.getByTestId('redeem-lookup'));
    const lookupCard = await screen.findByTestId('redeem-lookup-card');
    expect(lookupCard.textContent).toContain('BK_LONG_TOKEN');

    fireEvent.click(screen.getByTestId('redeem-submit'));
    await screen.findByTestId('redeem-success-card');
    expect(redeemMerchant).toHaveBeenLastCalledWith({ redeem_token: LONG_REDEEM_TOKEN });
  });

  it('重复核销：409 ALREADY_REDEEMED 展示已核销提示', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_DUP', status: 'redeemed' });
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');

    changeInput('订单号或核销凭证', 'BK_DUP');
    fireEvent.click(screen.getByTestId('redeem-submit'));

    const notice = await screen.findByTestId('redeem-duplicate-notice');
    expect(notice.textContent).toContain('该订单已核销，不可重复核销');
    expect(notice.textContent).toContain('ALREADY_REDEEMED');
    expect(screen.queryByTestId('redeem-success-card')).toBeNull();
  });

  it('并发重复提交保护：首次请求未返回时再次点击不重复调用接口并提示请勿重复提交', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_SLOW', status: 'confirmed' });
    let resolveRedeem: (value: unknown) => void = () => undefined;
    const pending = new Promise((resolve) => {
      resolveRedeem = resolve;
    });
    redeemMerchant.mockImplementationOnce(() => pending as never);
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');

    changeInput('订单号或核销凭证', 'BK_SLOW');
    const submit = screen.getByTestId('redeem-submit');
    fireEvent.click(submit);
    fireEvent.click(submit);

    const notice = await screen.findByTestId('redeem-concurrency-notice');
    expect(notice.textContent).toContain('正在核销，请勿重复提交');
    expect(redeemMerchant).toHaveBeenCalledTimes(1);

    resolveRedeem({
      booking: { ...merchantState.orders[0], status: 'redeemed', redeemed_at: '2026-12-22T11:00:00Z' },
      redemption: {
        id: 'redemption-1',
        booking_id: 'booking-1',
        redeemed_by: 'user-1',
        redeemed_at: '2026-12-22T11:00:00Z',
      },
    });
    expect(await screen.findByTestId('redeem-success-card')).toBeTruthy();
  });

  it('空输入校验与会话失效跳转', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');
    fireEvent.click(screen.getByTestId('redeem-submit'));
    expect((await screen.findByTestId('redeem-error')).textContent).toContain('请输入订单号或核销凭证');
    expect(redeemMerchant).not.toHaveBeenCalled();

    redeemMerchant.mockRejectedValueOnce(
      new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '登录状态已失效' }),
    );
    changeInput('订单号或核销凭证', 'BK_ANY');
    fireEvent.click(screen.getByTestId('redeem-submit'));
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/merchant/login/index?redirect=%2Fpages%2Fmerchant%2Fredeem%2Findex',
      });
    });
    expect(await screen.findByTestId('login-required')).toBeTruthy();
  });
});
