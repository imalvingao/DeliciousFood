import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import MerchantRedeemConfirmPage from '../../src/pages/merchant/redeem-confirm';
import { buildRedeemConfirmPath, MERCHANT_LOGIN_ROUTE_PATH } from '../../src/config/routes';
import {
  confirmMerchantOrder,
  getBookingDetail,
  lookupRedemption,
  redeemMerchant,
} from '../mocks/merchant-trade-service';
import { navigateTo, redirectTo, scanCode, setRouterParams } from '../mocks/taro';
import { renderWithAuth } from './helpers';
import { loginAsOwner, loginAsStaff, seedOrderMock } from './merchant-helpers';
import { merchantState } from '../mocks/merchant-state';

const TOKEN = 'rdm_payload.sig';

function openConfirmWithCode(token = TOKEN, bookingNo?: string): void {
  if (bookingNo) {
    merchantState.redeemTokens.set(token, bookingNo);
  }
  setRouterParams({ code: token });
  renderWithAuth(<MerchantRedeemConfirmPage />);
}

describe('扫码核销确认页（组件）', () => {
  it('未登录扫码打开：跳转商户登录并完整保留 redirect 中的 code 路径', async () => {
    seedOrderMock({ id: 'booking-1', booking_no: 'BK001', status: 'confirmed' });
    openConfirmWithCode();

    expect(await screen.findByTestId('login-required')).toBeTruthy();
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: `/${MERCHANT_LOGIN_ROUTE_PATH}?redirect=${encodeURIComponent(buildRedeemConfirmPath(TOKEN))}`,
      });
    });
    expect(lookupRedemption).not.toHaveBeenCalled();
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('无 trade.redeem 权限商户被拒绝，不查询也不核销', async () => {
    loginAsStaff(['session.edit']);
    seedOrderMock({ id: 'booking-1', booking_no: 'BK001', status: 'confirmed' });
    openConfirmWithCode();

    const denied = await screen.findByTestId('permission-denied');
    expect(denied.textContent).toContain('无权限访问「核销确认」');
    expect(lookupRedemption).not.toHaveBeenCalled();
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('confirmed 订单：仅展示核对信息，不自动核销；显式点击确认核销后成功并更新状态', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_CONFIRMED', status: 'confirmed' });
    openConfirmWithCode(TOKEN, 'BK_CONFIRMED');

    const card = await screen.findByTestId('redeem-confirm-result');
    expect(card.textContent).toContain('BK_CONFIRMED');
    expect(screen.getByTestId('redeem-confirm-status').textContent).toBe('已确认');
    expect(screen.getByTestId('redeem-confirm-deposit').textContent).toContain('11.20 元');
    expect(screen.getByTestId('redeem-confirm-balance').textContent).toContain('44.80 元');
    expect(screen.getByTestId('redeem-confirm-total').textContent).toContain('56.00 元');
    expect(screen.getByTestId('redeem-confirm-customer').textContent).toContain('测**');
    expect(screen.getByTestId('redeem-confirm-safety-note').textContent).toContain('扫码不会自动核销');
    expect(screen.getByTestId('redeem-confirm-check-status').textContent).toContain('订单已接单');
    expect(lookupRedemption).toHaveBeenCalledWith(TOKEN);
    expect(redeemMerchant).not.toHaveBeenCalled();
    expect(confirmMerchantOrder).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    const success = await screen.findByTestId('redeem-confirm-success');
    expect(success.textContent).toContain('核销成功');
    expect(screen.getByTestId('redeem-confirm-success-method').textContent).toBe('扫码确认核销');
    expect(redeemMerchant).toHaveBeenCalledWith({ redeem_token: TOKEN });
  });

  it('paid 待接单订单：不自动接单、不带 confirm_order 不核销；显式确认接单并核销后成功', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-paid', booking_no: 'BK_PAID', status: 'paid' });
    openConfirmWithCode(TOKEN, 'BK_PAID');

    const card = await screen.findByTestId('redeem-confirm-result');
    expect(card.textContent).toContain('BK_PAID');
    expect(screen.getByTestId('redeem-confirm-status').textContent).toBe('已支付·待接单');
    expect(screen.getByTestId('redeem-confirm-requires-order').textContent).toContain('需显式确认接单');
    expect(screen.getByTestId('redeem-confirm-check-status').textContent).toContain('尚未接单');
    expect(screen.getByTestId('redeem-confirm-submit').textContent).toContain('确认接单并核销');
    expect(screen.getByTestId('redeem-confirm-accept-only')).toBeTruthy();
    expect(confirmMerchantOrder).not.toHaveBeenCalled();
    expect(redeemMerchant).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    await screen.findByTestId('redeem-confirm-success');
    expect(redeemMerchant).toHaveBeenCalledWith({ redeem_token: TOKEN, confirm_order: true });
    expect(confirmMerchantOrder).not.toHaveBeenCalled();
    expect(screen.getByTestId('redeem-confirm-success-method').textContent).toBe('确认接单并核销');
  });

  it('paid 待接单订单仅确认接单：不自动核销，后续显式核销不再携带 confirm_order', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-paid', booking_no: 'BK_PAID', status: 'paid' });
    openConfirmWithCode(TOKEN, 'BK_PAID');
    await screen.findByTestId('redeem-confirm-result');

    fireEvent.click(screen.getByTestId('redeem-confirm-accept-only'));
    const accepted = await screen.findByTestId('redeem-confirm-accepted');
    expect(accepted.textContent).toContain('已确认接单，尚未核销');
    expect(confirmMerchantOrder).toHaveBeenCalledWith('booking-paid');
    expect(redeemMerchant).not.toHaveBeenCalled();
    expect(screen.getByTestId('redeem-confirm-status').textContent).toBe('已确认');
    expect(screen.getByTestId('redeem-confirm-submit').textContent).toContain('确认核销');
    expect(screen.queryByTestId('redeem-confirm-accept-only')).toBeNull();

    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    await screen.findByTestId('redeem-confirm-success');
    expect(redeemMerchant).toHaveBeenCalledWith({ redeem_token: TOKEN });
  });

  it('扫码只解析并查询，不自动核销；非法扫码显示提示', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-1', booking_no: 'BK_SCAN', status: 'confirmed' });
    merchantState.redeemTokens.set(TOKEN, 'BK_SCAN');
    scanCode.mockResolvedValueOnce({ result: `https://shop.example.com${buildRedeemConfirmPath(TOKEN)}` });
    renderWithAuth(<MerchantRedeemConfirmPage />);
    await screen.findByTestId('redeem-confirm-entry');

    fireEvent.click(screen.getByTestId('redeem-confirm-scan'));
    const card = await screen.findByTestId('redeem-confirm-result');
    expect(card.textContent).toContain('BK_SCAN');
    expect(lookupRedemption).toHaveBeenCalledWith(TOKEN);
    expect(redeemMerchant).not.toHaveBeenCalled();

    scanCode.mockResolvedValueOnce({ result: 'https://evil.example.com/other' });
    fireEvent.click(screen.getByTestId('redeem-confirm-rescan'));
    const notice = await screen.findByTestId('redeem-confirm-scan-notice');
    expect(notice.textContent).toContain('未识别到有效的核销码');
    expect(lookupRedemption).toHaveBeenCalledTimes(1);
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('取消扫码与扫码失败均给出明确提示且不核销', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantRedeemConfirmPage />);
    await screen.findByTestId('redeem-confirm-entry');

    scanCode.mockRejectedValueOnce({ errMsg: 'scanCode:fail cancel' });
    fireEvent.click(screen.getByTestId('redeem-confirm-scan'));
    expect((await screen.findByTestId('redeem-confirm-scan-notice')).textContent).toContain('已取消扫码');

    scanCode.mockRejectedValueOnce({ errMsg: 'scanCode:fail camera denied' });
    fireEvent.click(screen.getByTestId('redeem-confirm-scan'));
    expect((await screen.findByTestId('redeem-confirm-scan-notice')).textContent).toContain('扫码失败');
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('重复核销 409：展示已核销提示，不展示成功、不重复调用', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'booking-dup', booking_no: 'BK_DUP', status: 'confirmed' });
    openConfirmWithCode(TOKEN, 'BK_DUP');
    redeemMerchant.mockRejectedValueOnce(
      new ApiError({ code: 'ALREADY_REDEEMED', status: 409, message: '订单已核销，不可重复核销' }),
    );
    await screen.findByTestId('redeem-confirm-result');

    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    const notice = await screen.findByTestId('redeem-confirm-redeemed-notice');
    expect(notice.textContent).toContain('该订单已核销，不可重复核销');
    expect(notice.textContent).toContain('ALREADY_REDEEMED');
    expect(screen.queryByTestId('redeem-confirm-success')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-submit')).toBeNull();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
  });

  it('重复扫描已核销订单：仅展示已核销，不展示核销按钮', async () => {
    loginAsOwner();
    seedOrderMock({
      id: 'booking-redeemed',
      booking_no: 'BK_DONE',
      status: 'redeemed',
      redeemed_at: '2026-12-22T11:30:00Z',
    });
    openConfirmWithCode(TOKEN, 'BK_DONE');

    const notice = await screen.findByTestId('redeem-confirm-redeemed-notice');
    expect(notice.textContent).toContain('该订单已核销');
    expect(notice.textContent).toContain('BK_DONE');
    expect(screen.queryByTestId('redeem-confirm-submit')).toBeNull();
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('退款中/已退款/已取消订单不可核销，无确认按钮', async () => {
    loginAsOwner();
    const cases = [
      ['refund_pending', '退款中'],
      ['refunded', '已退款'],
      ['cancelled', '已取消'],
      ['pending_payment', '未支付'],
    ] as const;
    for (const [status, fragment] of cases) {
      const id = `booking-${status}`;
      const bookingNo = `BK_${status}`;
      seedOrderMock({ id, booking_no: bookingNo, status });
      setRouterParams({ code: bookingNo });
      const view = renderWithAuth(<MerchantRedeemConfirmPage />);
      const blocked = await screen.findByTestId('redeem-confirm-blocked');
      expect(blocked.textContent).toContain(fragment);
      expect(screen.queryByTestId('redeem-confirm-submit')).toBeNull();
      expect(screen.queryByTestId('redeem-confirm-accept-only')).toBeNull();
      expect(redeemMerchant).not.toHaveBeenCalled();
      view.unmount();
    }
  });

  it('过期/无效/无权限订单查询错误展示明确提示并可重试，不展示核销入口', async () => {
    loginAsOwner();
    lookupRedemption.mockRejectedValueOnce(
      new ApiError({ code: 'GONE', status: 410, message: '核销凭证已过期，请顾客刷新后重试' }),
    );
    openConfirmWithCode('expired.token');

    const error = await screen.findByTestId('redeem-confirm-error');
    expect(error.textContent).toContain('核销凭证已过期');
    expect(error.textContent).toContain('GONE');
    expect(screen.queryByTestId('redeem-confirm-submit')).toBeNull();
    expect(screen.getByTestId('redeem-confirm-retry')).toBeTruthy();

    lookupRedemption.mockRejectedValueOnce(
      new ApiError({ code: 'NOT_FOUND', status: 404, message: '订单不存在或不属于当前商户' }),
    );
    fireEvent.click(screen.getByTestId('redeem-confirm-retry'));
    const notFound = await screen.findByTestId('redeem-confirm-error');
    expect(notFound.textContent).toContain('不属于当前商户');
    expect(notFound.textContent).toContain('NOT_FOUND');
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('查询网络异常：展示网络错误提示，不展示成功也不核销', async () => {
    loginAsOwner();
    lookupRedemption.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    openConfirmWithCode();

    const error = await screen.findByTestId('redeem-confirm-error');
    expect(error.textContent).toContain('网络异常，无法查询订单');
    expect(screen.queryByTestId('redeem-confirm-submit')).toBeNull();
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('核销响应网络不确定：自动核实失败后手动重查确认为本次核销成功，清理旧错误且不重复提交', async () => {
    const owner = loginAsOwner();
    const booking = seedOrderMock({ id: 'booking-net', booking_no: 'BK_NET', status: 'confirmed' });
    redeemMerchant.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    openConfirmWithCode(TOKEN, 'BK_NET');
    await screen.findByTestId('redeem-confirm-result');

    // 自动核实查询也网络失败：保持不确定态，不展示成功，提供重新查询入口。
    lookupRedemption.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));

    expect(await screen.findByTestId('redeem-confirm-uncertain')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByTestId('redeem-confirm-action-error').textContent).toContain('请稍后点击');
    });
    expect(screen.queryByTestId('redeem-confirm-success')).toBeNull();
    expect(screen.getByTestId('redeem-confirm-verify-retry')).toBeTruthy();

    const redeemedAt = new Date(Date.now() - 1000).toISOString();
    const redeemedBooking = { ...booking, status: 'redeemed' as const, redeemed_at: redeemedAt };
    lookupRedemption.mockResolvedValueOnce({
      booking: redeemedBooking,
      can_redeem: false,
      requires_order_confirm: false,
      reason: '订单已核销，不可重复核销',
    });
    getBookingDetail.mockResolvedValueOnce({
      booking: redeemedBooking,
      payment: null,
      refunds: [],
      redemption: {
        id: 'red-own',
        booking_id: booking.id,
        redeemed_by: owner.user.id,
        redeemed_at: redeemedAt,
      },
    } as never);

    fireEvent.click(screen.getByTestId('redeem-confirm-verify-retry'));
    const success = await screen.findByTestId('redeem-confirm-success');
    expect(success.textContent).toContain('核销成功');
    expect(screen.getByTestId('redeem-confirm-success-notice').textContent).toContain('响应丢失');
    expect(screen.getByTestId('redeem-confirm-success-method').textContent).toContain(
      '扫码确认核销（响应丢失，经重新查询确认）',
    );
    expect(screen.getByTestId('redeem-confirm-verified-note').textContent).toContain('未重复提交');
    // 旧失败/核实中/已核销提示均被清理
    expect(screen.queryByTestId('redeem-confirm-action-error')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-uncertain')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-redeemed-notice')).toBeNull();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
    expect(getBookingDetail).toHaveBeenCalledWith(booking.id);
  });

  it('核销响应不确定：手动重查发现已在操作前核销，不以本次成功展示且不重复提交', async () => {
    loginAsOwner();
    const booking = seedOrderMock({ id: 'booking-net-old', booking_no: 'BK_NET_OLD', status: 'confirmed' });
    redeemMerchant.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    openConfirmWithCode(TOKEN, 'BK_NET_OLD');
    await screen.findByTestId('redeem-confirm-result');

    lookupRedemption.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    expect(await screen.findByTestId('redeem-confirm-uncertain')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByTestId('redeem-confirm-action-error').textContent).toContain('请稍后点击');
    });

    lookupRedemption.mockResolvedValueOnce({
      booking: { ...booking, status: 'redeemed', redeemed_at: '2026-12-22T11:40:00Z' },
      can_redeem: false,
      requires_order_confirm: false,
      reason: '订单已核销，不可重复核销',
    });
    // 即使详情读取失败，核销时间明显早于本次尝试仍可判定“操作前已核销”。
    getBookingDetail.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    fireEvent.click(screen.getByTestId('redeem-confirm-verify-retry'));
    const redeemed = await screen.findByTestId('redeem-confirm-redeemed-notice');
    expect(redeemed.textContent).toContain('该订单已核销');
    expect(redeemed.textContent).toContain('本次操作前完成核销');
    expect(screen.queryByTestId('redeem-confirm-success')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-action-error')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-uncertain')).toBeNull();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
  });

  it('D3 边界：他人刚核销且订单详情读取失败时仅展示中性待确认，不判本次成功、不补当前用户为操作人，重查查明且不重提', async () => {
    const owner = loginAsOwner();
    const booking = seedOrderMock({
      id: 'booking-net-detail-fail',
      booking_no: 'BK_NET_DETAIL_FAIL',
      status: 'confirmed',
    });
    redeemMerchant.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    openConfirmWithCode(TOKEN, 'BK_NET_DETAIL_FAIL');
    await screen.findByTestId('redeem-confirm-result');

    const redeemedAt = new Date(Date.now() - 1000).toISOString();
    const redeemedBooking = { ...booking, status: 'redeemed' as const, redeemed_at: redeemedAt };
    lookupRedemption.mockResolvedValueOnce({
      booking: redeemedBooking,
      can_redeem: false,
      requires_order_confirm: false,
      reason: '订单已核销，不可重复核销',
    });
    getBookingDetail.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );

    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    const neutral = await screen.findByTestId('redeem-confirm-operator-unconfirmed');
    expect(screen.getByTestId('redeem-confirm-operator-unconfirmed-notice').textContent).toContain(
      '订单已核销、操作人待确认',
    );
    expect(neutral.textContent).not.toContain('核销成功');
    expect(neutral.textContent).not.toContain(owner.user.nickname);
    expect(screen.queryByTestId('redeem-confirm-success')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-success-operator')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-redeemed-notice')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-uncertain')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-submit')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-action-error')).toBeNull();
    expect(screen.getByTestId('redeem-confirm-verify-retry')).toBeTruthy();
    expect(screen.getByTestId('redeem-confirm-operator-unconfirmed-orders')).toBeTruthy();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
    // 初始查询 1 次 + 响应丢失后自动核实 1 次
    expect(lookupRedemption).toHaveBeenCalledTimes(2);
    expect(getBookingDetail).toHaveBeenCalledWith(booking.id);
    expect(getBookingDetail).toHaveBeenCalledTimes(1);

    // 允许继续查明：重新查询读取到详情后确认由同商户其他成员核销，始终不再次提交核销
    lookupRedemption.mockResolvedValueOnce({
      booking: redeemedBooking,
      can_redeem: false,
      requires_order_confirm: false,
      reason: '订单已核销，不可重复核销',
    });
    getBookingDetail.mockResolvedValueOnce({
      booking: redeemedBooking,
      payment: null,
      refunds: [],
      redemption: {
        id: 'red-other-staff',
        booking_id: booking.id,
        redeemed_by: 'user-someone-else',
        redeemed_at: redeemedAt,
      },
    } as never);
    fireEvent.click(screen.getByTestId('redeem-confirm-verify-retry'));
    const redeemed = await screen.findByTestId('redeem-confirm-redeemed-notice');
    expect(redeemed.textContent).toContain('同商户其他成员');
    expect(redeemed.textContent).toContain('本次不会重复核销');
    expect(screen.queryByTestId('redeem-confirm-operator-unconfirmed')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-success')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-action-error')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-uncertain')).toBeNull();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
    expect(lookupRedemption).toHaveBeenCalledTimes(3);
    expect(getBookingDetail).toHaveBeenCalledTimes(2);
  });

  it('核销响应不确定：手动重查发现由同商户其他成员核销，提示其他成员且不计为本次成功', async () => {
    loginAsOwner();
    const booking = seedOrderMock({ id: 'booking-net-other', booking_no: 'BK_NET_OTHER', status: 'confirmed' });
    redeemMerchant.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    openConfirmWithCode(TOKEN, 'BK_NET_OTHER');
    await screen.findByTestId('redeem-confirm-result');

    lookupRedemption.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    expect(await screen.findByTestId('redeem-confirm-uncertain')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByTestId('redeem-confirm-action-error').textContent).toContain('请稍后点击');
    });

    const redeemedAt = new Date(Date.now() - 1000).toISOString();
    const redeemedBooking = { ...booking, status: 'redeemed' as const, redeemed_at: redeemedAt };
    lookupRedemption.mockResolvedValueOnce({
      booking: redeemedBooking,
      can_redeem: false,
      requires_order_confirm: false,
      reason: '订单已核销，不可重复核销',
    });
    getBookingDetail.mockResolvedValueOnce({
      booking: redeemedBooking,
      payment: null,
      refunds: [],
      redemption: {
        id: 'red-other',
        booking_id: booking.id,
        redeemed_by: 'user-someone-else',
        redeemed_at: redeemedAt,
      },
    } as never);

    fireEvent.click(screen.getByTestId('redeem-confirm-verify-retry'));
    const redeemed = await screen.findByTestId('redeem-confirm-redeemed-notice');
    expect(redeemed.textContent).toContain('同商户其他成员');
    expect(redeemed.textContent).toContain('本次不会重复核销');
    expect(screen.queryByTestId('redeem-confirm-success')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-action-error')).toBeNull();
    expect(screen.queryByTestId('redeem-confirm-uncertain')).toBeNull();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
  });

  it('核销响应网络不确定但自动核实仍未核销：不展示成功，允许商户再次确认', async () => {
    loginAsOwner();
    const booking = seedOrderMock({ id: 'booking-net2', booking_no: 'BK_NET2', status: 'confirmed' });
    redeemMerchant.mockRejectedValueOnce(
      new ApiError({ code: 'NETWORK_ERROR', status: 0, message: '网络连接失败' }),
    );
    openConfirmWithCode(TOKEN, 'BK_NET2');
    await screen.findByTestId('redeem-confirm-result');

    lookupRedemption.mockResolvedValueOnce({
      booking,
      can_redeem: true,
      requires_order_confirm: false,
    });
    fireEvent.click(screen.getByTestId('redeem-confirm-submit'));
    const error = await screen.findByTestId('redeem-confirm-action-error');
    expect(error.textContent).toContain('重新查询后订单仍未核销');
    expect(screen.queryByTestId('redeem-confirm-success')).toBeNull();
    expect(screen.getByTestId('redeem-confirm-submit')).toBeTruthy();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
  });

  it('并发重复点击：仅提交一次并提示请勿重复提交', async () => {
    loginAsOwner();
    const booking = seedOrderMock({ id: 'booking-slow', booking_no: 'BK_SLOW', status: 'confirmed' });
    let resolveRedeem: (value: unknown) => void = () => undefined;
    const pending = new Promise((resolve) => {
      resolveRedeem = resolve;
    });
    redeemMerchant.mockImplementationOnce(() => pending as never);
    openConfirmWithCode(TOKEN, 'BK_SLOW');
    await screen.findByTestId('redeem-confirm-result');

    const submit = screen.getByTestId('redeem-confirm-submit');
    fireEvent.click(submit);
    fireEvent.click(submit);
    expect(redeemMerchant).toHaveBeenCalledTimes(1);

    resolveRedeem({
      booking: { ...booking, status: 'redeemed', redeemed_at: '2026-12-22T11:40:00Z' },
      redemption: {
        id: 'redemption-slow',
        booking_id: 'booking-slow',
        redeemed_by: 'user-1',
        redeemed_at: '2026-12-22T11:40:00Z',
      },
    });
    expect(await screen.findByTestId('redeem-confirm-success')).toBeTruthy();
    expect(redeemMerchant).toHaveBeenCalledTimes(1);
  });

  it('缺少 code 时展示入口：可扫码或进入手工输入备用入口', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantRedeemConfirmPage />);
    await screen.findByTestId('redeem-confirm-entry');
    expect(lookupRedemption).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('redeem-confirm-manual'));
    expect(navigateTo).toHaveBeenCalledWith({ url: '/pages/merchant/redeem/index' });
    expect(redeemMerchant).not.toHaveBeenCalled();
  });
});
