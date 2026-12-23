import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import MerchantLoginPage from '../../src/pages/merchant/login';
import MerchantDashboardPage from '../../src/pages/merchant/dashboard';
import MerchantOrdersPage from '../../src/pages/merchant/orders';
import MerchantRedeemPage from '../../src/pages/merchant/redeem';
import { buildRedeemConfirmPath } from '../../src/config/routes';
import { seedPasswordAccount, seedSession } from '../mocks/backend';
import {
  confirmMerchantOrder,
  redeemMerchant,
} from '../mocks/merchant-trade-service';
import { navigateTo, redirectTo, scanCode, setRouterParams } from '../mocks/taro';
import { clickLogin, fillPasswordForm, renderWithAuth } from './helpers';
import { loginAsOwner, loginAsStaff, seedOrderMock } from './merchant-helpers';

const TOKEN = 'rdm_entry.sig';
const LANDING_URL = `https://shop.example.com${buildRedeemConfirmPath(TOKEN)}`;

function changeInput(label: string, value: string): void {
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
}

async function waitScanIdle(testId = 'dashboard-scan'): Promise<void> {
  await waitFor(() => {
    expect(screen.getByTestId(testId).getAttribute('data-disabled')).toBe('false');
  });
}

describe('商户核销入口（工作台 / 订单 / 手工核销 / 登录回跳）组件', () => {
  it('工作台扫码识别 HTTPS 落地链接后仅跳转核对确认页，不直接调用核销接口', async () => {
    loginAsOwner();
    scanCode.mockResolvedValueOnce({ result: LANDING_URL });
    renderWithAuth(<MerchantDashboardPage />);
    await screen.findByTestId('merchant-workbench');

    expect(screen.getByTestId('dashboard-scan-panel').textContent).toContain('仅查看，不会自动核销');
    expect(screen.getByTestId('dashboard-manual-entry').getAttribute('href')).toBe('/pages/merchant/redeem/index');
    fireEvent.click(screen.getByTestId('dashboard-scan'));

    await waitFor(() => {
      expect(navigateTo).toHaveBeenCalledWith({ url: buildRedeemConfirmPath(TOKEN) });
    });
    expect(redeemMerchant).not.toHaveBeenCalled();
    expect(confirmMerchantOrder).not.toHaveBeenCalled();
  });

  it('工作台扫码：支持 dfredeem:// 与裸订单号；非法链接、取消、相机失败均提示且不跳转', async () => {
    loginAsOwner();
    renderWithAuth(<MerchantDashboardPage />);
    await screen.findByTestId('merchant-workbench');

    scanCode.mockResolvedValueOnce({ result: `dfredeem://${TOKEN}` });
    fireEvent.click(screen.getByTestId('dashboard-scan'));
    await waitFor(() => {
      expect(navigateTo).toHaveBeenCalledWith({ url: buildRedeemConfirmPath(TOKEN) });
    });
    await waitScanIdle();
    navigateTo.mockClear();

    scanCode.mockResolvedValueOnce({ result: 'BK_PAID_DIRECT' });
    fireEvent.click(screen.getByTestId('dashboard-scan'));
    await waitFor(() => {
      expect(navigateTo).toHaveBeenCalledWith({ url: buildRedeemConfirmPath('BK_PAID_DIRECT') });
    });
    await waitScanIdle();
    navigateTo.mockClear();

    scanCode.mockResolvedValueOnce({ result: 'https://evil.example.com/other?code=bad' });
    fireEvent.click(screen.getByTestId('dashboard-scan'));
    const invalid = await screen.findByTestId('dashboard-action-notice');
    expect(invalid.textContent).toContain('未识别到有效核销码');
    expect(navigateTo).not.toHaveBeenCalled();
    await waitScanIdle();

    scanCode.mockRejectedValueOnce({ errMsg: 'scanCode:fail cancel' });
    fireEvent.click(screen.getByTestId('dashboard-scan'));
    await waitFor(() => {
      expect(screen.getByTestId('dashboard-action-notice').textContent).toContain('已取消扫码');
    });
    expect(navigateTo).not.toHaveBeenCalled();
    await waitScanIdle();

    scanCode.mockRejectedValueOnce({ errMsg: 'scanCode:fail camera denied' });
    fireEvent.click(screen.getByTestId('dashboard-scan'));
    await waitFor(() => {
      expect(screen.getByTestId('dashboard-action-notice').textContent).toContain('当前环境无法调用扫码');
    });
    expect(navigateTo).not.toHaveBeenCalled();
    expect(redeemMerchant).not.toHaveBeenCalled();
  });

  it('工作台待接单与待到店订单来自真实列表；接单不会自动核销，提供核对确认入口', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'paid-1', booking_no: 'BK_PAID_1', status: 'paid' });
    seedOrderMock({ id: 'conf-1', booking_no: 'BK_CONF_1', status: 'confirmed' });
    renderWithAuth(<MerchantDashboardPage />);

    const paidCard = await screen.findByTestId('dashboard-paid-orders');
    expect(paidCard.textContent).toContain('BK_PAID_1');
    expect(paidCard.textContent).toContain('不会自动确认或核销');
    expect(paidCard.textContent).toContain('已支付·待接单');
    expect(screen.getByTestId('dashboard-redeem-link-paid-1').getAttribute('href')).toBe(
      buildRedeemConfirmPath('BK_PAID_1'),
    );
    expect(screen.getByTestId('dashboard-confirm-order-paid-1').textContent).toContain('确认接单');

    const upcoming = await screen.findByTestId('dashboard-upcoming');
    expect(upcoming.textContent).toContain('BK_CONF_1');
    expect(screen.getByTestId('dashboard-upcoming-redeem-conf-1').getAttribute('href')).toBe(
      buildRedeemConfirmPath('BK_CONF_1'),
    );

    fireEvent.click(screen.getByTestId('dashboard-confirm-order-paid-1'));
    await waitFor(() => {
      expect(confirmMerchantOrder).toHaveBeenCalledWith('paid-1');
    });
    expect(redeemMerchant).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(screen.queryByTestId('dashboard-paid-paid-1')).toBeNull();
    });
    expect(screen.getByTestId('dashboard-upcoming-paid-1')).toBeTruthy();
    expect(screen.getByTestId('dashboard-action-notice').textContent).toContain('到店后仍需扫码并点击确认核销');
  });

  it('工作台金额口径：列表展示合计 88.00 / 订金 17.60 / 到店余款 70.40，待接单订金合计使用 deposit_amount_fen', async () => {
    loginAsOwner();
    seedOrderMock({
      id: 'paid-88',
      booking_no: 'BK_PAID_88',
      status: 'paid',
      party_size: 2,
      items_amount_fen: 8800,
      deposit_amount_fen: 1760,
      payable_amount_fen: 7040,
    });
    seedOrderMock({
      id: 'conf-88',
      booking_no: 'BK_CONF_88',
      status: 'confirmed',
      party_size: 2,
      items_amount_fen: 8800,
      deposit_amount_fen: 1760,
      payable_amount_fen: 7040,
    });
    renderWithAuth(<MerchantDashboardPage />);

    const paidMeta = await screen.findByTestId('dashboard-paid-paid-88-meta');
    expect(paidMeta.textContent).toContain('合计 88.00 元');
    expect(paidMeta.textContent).toContain('订金 17.60 元');
    expect(paidMeta.textContent).toContain('到店余款 70.40 元');
    expect(paidMeta.textContent).not.toContain('订金 70.40 元');

    const upcomingMeta = await screen.findByTestId('dashboard-upcoming-conf-88-meta');
    expect(upcomingMeta.textContent).toContain('合计 88.00 元');
    expect(upcomingMeta.textContent).toContain('订金 17.60 元');
    expect(upcomingMeta.textContent).toContain('到店余款 70.40 元');
    expect(upcomingMeta.textContent).not.toContain('订金 70.40 元');

    const total = screen.getByTestId('dashboard-paid-deposit-total');
    expect(total.textContent).toContain('待接单订金合计 17.60 元');
    expect(total.textContent).not.toContain('待接单订金合计 70.40 元');
  });

  it('工作台无核销权限不展示扫码面板；看板 501 降级不影响扫码与真实订单入口', async () => {
    loginAsStaff(['content.publish']);
    const first = renderWithAuth(<MerchantDashboardPage />);
    await screen.findByTestId('merchant-workbench');
    expect(screen.queryByTestId('dashboard-scan-panel')).toBeNull();
    expect(screen.queryByTestId('dashboard-manual-entry')).toBeNull();
    expect(screen.queryByTestId('workbench-nav-redeem')).toBeNull();
    first.unmount();

    loginAsOwner();
    seedOrderMock({ id: 'paid-1', booking_no: 'BK_PAID_2', status: 'paid' });
    renderWithAuth(<MerchantDashboardPage />);
    const unavailable = await screen.findByTestId('dashboard-unavailable-notice');
    expect(unavailable.textContent).toContain('功能开发中，敬请期待');
    expect(screen.getByTestId('dashboard-scan-panel')).toBeTruthy();
    expect(await screen.findByTestId('dashboard-paid-paid-1')).toBeTruthy();
    expect(screen.queryByTestId('metric-fake')).toBeNull();
  });

  it('订单页待接单/已确认订单提供核对确认入口；直接核销待接单订单不自动接单并引导确认页', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'paid-1', booking_no: 'BK_ORDER_PAID', status: 'paid' });
    seedOrderMock({ id: 'conf-1', booking_no: 'BK_ORDER_CONF', status: 'confirmed' });
    renderWithAuth(<MerchantOrdersPage />);
    await screen.findByTestId('orders-list');

    expect(screen.getByTestId('order-redeem-link-paid-1').getAttribute('href')).toBe(
      buildRedeemConfirmPath('BK_ORDER_PAID'),
    );
    expect(screen.getByTestId('order-redeem-link-conf-1').getAttribute('href')).toBe(
      buildRedeemConfirmPath('BK_ORDER_CONF'),
    );

    changeInput('核销码或订单号', 'BK_ORDER_PAID');
    fireEvent.click(screen.getByTestId('redeem-submit'));
    const error = await screen.findByTestId('orders-redeem-error');
    expect(error.textContent).toContain('不会自动确认');
    expect(screen.getByTestId('orders-redeem-confirm-link').getAttribute('href')).toBe(
      buildRedeemConfirmPath('BK_ORDER_PAID'),
    );
    expect(confirmMerchantOrder).not.toHaveBeenCalled();
    expect(redeemMerchant).toHaveBeenCalledWith({ booking_no: 'BK_ORDER_PAID' });
    expect(screen.queryByTestId('orders-redeem-success')).toBeNull();
  });

  it('手工核销页扫码仅跳转确认页；查询待接单订单展示引导入口', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'paid-1', booking_no: 'BK_REDEEM_PAID', status: 'paid' });
    scanCode.mockResolvedValueOnce({ result: LANDING_URL });
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');

    fireEvent.click(screen.getByTestId('redeem-scan'));
    await waitFor(() => {
      expect(navigateTo).toHaveBeenCalledWith({ url: buildRedeemConfirmPath(TOKEN) });
    });
    expect(redeemMerchant).not.toHaveBeenCalled();

    changeInput('订单号或核销凭证', 'BK_REDEEM_PAID');
    fireEvent.click(screen.getByTestId('redeem-lookup'));
    const lookup = await screen.findByTestId('redeem-lookup-card');
    expect(lookup.textContent).toContain('已支付·待接单');
    expect(screen.getByTestId('redeem-lookup-can-redeem').textContent).toContain('不可核销');
    const guidance = screen.getByTestId('redeem-lookup-paid-guidance');
    expect(guidance.textContent).toContain('不会自动确认');
    expect(screen.getByTestId('redeem-lookup-confirm-link').getAttribute('href')).toBe(
      buildRedeemConfirmPath('BK_REDEEM_PAID'),
    );
    expect(redeemMerchant).not.toHaveBeenCalled();
    expect(confirmMerchantOrder).not.toHaveBeenCalled();
  });

  it('手工核销页直接核销待接单订单：不自动接单，错误提示并给出确认页入口', async () => {
    loginAsOwner();
    seedOrderMock({ id: 'paid-1', booking_no: 'BK_REDEEM_PAID2', status: 'paid' });
    renderWithAuth(<MerchantRedeemPage />);
    await screen.findByTestId('merchant-redeem-page');

    changeInput('订单号或核销凭证', 'BK_REDEEM_PAID2');
    fireEvent.click(screen.getByTestId('redeem-submit'));
    const error = await screen.findByTestId('redeem-error');
    expect(error.textContent).toContain('不会自动确认');
    expect(screen.getByTestId('redeem-error-confirm-link').getAttribute('href')).toBe(
      buildRedeemConfirmPath('BK_REDEEM_PAID2'),
    );
    expect(confirmMerchantOrder).not.toHaveBeenCalled();
    expect(redeemMerchant).toHaveBeenCalledWith({ booking_no: 'BK_REDEEM_PAID2' });
    expect(screen.queryByTestId('redeem-success-card')).toBeNull();
  });

  it('微信扫码未登录进入商户登录：展示核销上下文，登录后回跳原确认页并保留 code', async () => {
    const landing = buildRedeemConfirmPath(TOKEN);
    setRouterParams({ redirect: landing });
    seedPasswordAccount('TEST_redeem_owner', 'Redeem#Passw0rd', {
      nickname: '核销老板',
      roles: ['merchant_owner'],
      merchant_context: {
        merchant_id: 'm-1',
        merchant_name: '测试商户',
        role: 'merchant_owner',
        permissions: ['trade.redeem'],
      },
    });
    renderWithAuth(<MerchantLoginPage />);

    const context = await screen.findByTestId('merchant-login-redeem-context');
    expect(context.textContent).toContain('你正在查看订单核销确认页');
    expect(context.textContent).toContain('登录后会自动回到刚才的订单，无需重新扫码');
    expect(context.textContent).toContain('请使用具备本商户核销权限的账号登录，核对信息后再确认核销');
    expect(await screen.findByTestId('login-panel')).toBeTruthy();

    fillPasswordForm('TEST_redeem_owner', 'Redeem#Passw0rd');
    clickLogin();
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({ url: landing });
    });
    expect(redirectTo).toHaveBeenCalledTimes(1);
  });

  it('普通商户登录 redirect 不展示核销上下文；已登录商户访问核销 redirect 展示上下文与工作台入口', async () => {
    seedPasswordAccount('TEST_normal_owner', 'Normal#Passw0rd', {
      nickname: '普通老板',
      roles: ['merchant_owner'],
      merchant_context: { merchant_id: 'm-1', role: 'merchant_owner' },
    });
    setRouterParams({ redirect: '/pages/merchant/bills/index' });
    const first = renderWithAuth(<MerchantLoginPage />);
    expect(await screen.findByTestId('login-panel')).toBeTruthy();
    expect(screen.queryByTestId('merchant-login-redeem-context')).toBeNull();
    first.unmount();

    const account = seedPasswordAccount('TEST_redeem_owner', 'Redeem#Passw0rd', {
      nickname: '核销老板',
      roles: ['merchant_owner'],
      merchant_context: {
        merchant_id: 'm-1',
        merchant_name: '测试商户',
        role: 'merchant_owner',
        permissions: ['trade.redeem'],
      },
    });
    seedSession(account);
    const landing = buildRedeemConfirmPath(TOKEN);
    setRouterParams({ redirect: landing });
    renderWithAuth(<MerchantLoginPage />);
    expect(await screen.findByTestId('merchant-login-authenticated')).toBeTruthy();
    expect(screen.getByTestId('merchant-login-redeem-context')).toBeTruthy();
    expect(screen.getByTestId('merchant-login-enter-workbench').getAttribute('href')).toBe(
      '/pages/merchant/dashboard/index',
    );
    expect(redirectTo).not.toHaveBeenCalled();
  });
});
