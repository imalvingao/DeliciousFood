import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import MerchantLoginPage from '../../src/pages/merchant/login';
import MerchantDashboardPage from '../../src/pages/merchant/dashboard';
import MerchantBillsPage from '../../src/pages/merchant/bills';
import MerchantRefundsPage from '../../src/pages/merchant/refunds';
import MerchantReviewsPage from '../../src/pages/merchant/reviews';
import MerchantOrdersPage from '../../src/pages/merchant/orders';
import {
  fetchMerchantBills,
  loginWithRequest,
  seedAccount,
  seedPasswordAccount,
  seedSession,
  state,
} from '../mocks/backend';
import { redirectTo, reLaunch, setRouterParams } from '../mocks/taro';
import { clickLogin, expectNoLegacyFeeText, fillPasswordForm, renderWithAuth } from './helpers';

const OWNER_USERNAME = 'TEST_merchant_owner';
const OWNER_PASSWORD = 'TEST_Merchant#Passw0rd';

function ownerAccountInput(permissions?: string[]) {
  return {
    nickname: '测试老板',
    roles: ['merchant_owner', 'customer'],
    merchant_context: {
      merchant_id: 'm-1',
      merchant_name: '测试商户',
      role: 'merchant_owner' as const,
      permissions,
    },
  };
}

describe('商户登录、角色分流与工作台（组件）', () => {
  it('商户老板账号密码登录后按角色分流跳转商户工作台', async () => {
    seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    renderWithAuth(<MerchantLoginPage />);

    expect(await screen.findByTestId('login-panel')).toBeTruthy();
    expect(screen.getByText('商户工作台登录')).toBeTruthy();

    fillPasswordForm(OWNER_USERNAME, OWNER_PASSWORD);
    clickLogin();

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({ url: '/pages/merchant/dashboard/index' });
    });
    expect(loginWithRequest).toHaveBeenCalledWith({
      provider: 'password',
      username: OWNER_USERNAME,
      password: OWNER_PASSWORD,
    });
    expect(redirectTo).toHaveBeenCalledTimes(1);
  });

  it('商户登录带合法 redirect 时回跳到原目标页', async () => {
    seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    setRouterParams({ redirect: '/pages/merchant/bills/index' });
    renderWithAuth(<MerchantLoginPage />);

    await screen.findByTestId('login-panel');
    fillPasswordForm(OWNER_USERNAME, OWNER_PASSWORD);
    clickLogin();

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({ url: '/pages/merchant/bills/index' });
    });
    expect(redirectTo).toHaveBeenCalledTimes(1);
  });

  it('无商户角色账号登录商户端：仅展示申请入驻提示，不跳转工作台、不展示工作台入口', async () => {
    seedPasswordAccount('TEST_customer_no_merchant', 'Pass#12345', {
      nickname: '纯顾客',
      roles: ['customer'],
      identities: [],
    });
    renderWithAuth(<MerchantLoginPage />);

    await screen.findByTestId('login-panel');
    fillPasswordForm('TEST_customer_no_merchant', 'Pass#12345');
    clickLogin();

    const notice = await screen.findByTestId('merchant-apply-notice');
    expect(notice.textContent).toContain('尚未开通商户角色，可申请入驻');
    expect(notice.textContent).toContain('merchant_owner');
    expect(notice.textContent).toContain('merchant_staff');
    expect(screen.queryByTestId('merchant-login-authenticated')).toBeNull();
    expect(screen.queryByTestId('merchant-login-enter-workbench')).toBeNull();
    expect(redirectTo).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('merchant-apply-home'));
    await waitFor(() => {
      expect(reLaunch).toHaveBeenCalledWith({ url: '/pages/customer/home/index' });
    });
  });

  it('已登录商户访问商户登录页：展示账号、角色与进入工作台入口', async () => {
    const account = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    seedSession(account);
    renderWithAuth(<MerchantLoginPage />);

    const card = await screen.findByTestId('merchant-login-authenticated');
    expect(card.textContent).toContain('测试老板');
    expect(card.textContent).toContain('商户老板');
    expect(card.textContent).toContain('测试商户');
    expect(screen.getByTestId('merchant-login-enter-workbench').getAttribute('href')).toBe(
      '/pages/merchant/dashboard/index',
    );
    expect(screen.queryByTestId('login-panel')).toBeNull();
  });

  it('商户老板访问工作台：展示商户上下文、默认权限与全部入口', async () => {
    const account = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    seedSession(account);
    renderWithAuth(<MerchantDashboardPage />);

    expect(await screen.findByTestId('merchant-workbench')).toBeTruthy();
    expect(screen.getByTestId('workbench-merchant-id').textContent).toContain('m-1');
    expect(screen.getByTestId('workbench-role').textContent).toContain('商户老板');
    expect(screen.getByTestId('workbench-role').textContent).toContain('测试老板');
    expect(screen.getByTestId('workbench-permissions').textContent).toBe(
      '生效权限：场次编辑、核销、内容发布',
    );

    for (const name of [
      'session-edit',
      'session-media',
      'orders',
      'redeem',
      'refunds',
      'ideas',
      'reviews',
      'bills',
    ]) {
      expect(screen.getByTestId(`workbench-nav-${name}`)).toBeTruthy();
    }
    expect(screen.queryByTestId('workbench-nav-login')).toBeNull();
    expect(screen.queryByTestId('workbench-nav-dashboard')).toBeNull();
    expect(screen.getByTestId('switch-to-customer').getAttribute('href')).toBe(
      '/pages/customer/home/index',
    );
    expect(screen.getByTestId('logout-button')).toBeTruthy();
  });

  it('商户员工默认仅 trade.redeem：菜单仅展示已授权入口；显式权限覆盖默认权限', async () => {
    const staff = seedAccount({
      nickname: '测试员工',
      roles: ['merchant_staff'],
      merchant_context: {
        merchant_id: 'm-1',
        merchant_name: '测试商户',
        role: 'merchant_staff',
      },
    });
    seedSession(staff);
    const { unmount } = renderWithAuth(<MerchantDashboardPage />);

    expect(await screen.findByTestId('merchant-workbench')).toBeTruthy();
    expect(screen.getByTestId('workbench-permissions').textContent).toBe('生效权限：核销');
    for (const name of ['orders', 'redeem', 'bills']) {
      expect(screen.getByTestId(`workbench-nav-${name}`)).toBeTruthy();
    }
    for (const name of ['session-edit', 'session-media', 'refunds', 'ideas', 'reviews']) {
      expect(screen.queryByTestId(`workbench-nav-${name}`)).toBeNull();
    }
    unmount();

    // 显式权限配置覆盖员工默认权限：只保留 content.publish
    const staffWithOverride = seedAccount({
      nickname: '测试员工2',
      roles: ['merchant_staff'],
      merchant_context: {
        merchant_id: 'm-1',
        merchant_name: '测试商户',
        role: 'merchant_staff',
        permissions: ['content.publish'],
      },
    });
    seedSession(staffWithOverride);
    renderWithAuth(<MerchantDashboardPage />);

    expect(await screen.findByTestId('merchant-workbench')).toBeTruthy();
    expect(screen.getByTestId('workbench-permissions').textContent).toBe('生效权限：内容发布');
    for (const name of ['orders', 'session-media', 'reviews', 'bills']) {
      expect(screen.getByTestId(`workbench-nav-${name}`)).toBeTruthy();
    }
    for (const name of ['session-edit', 'redeem', 'refunds', 'ideas']) {
      expect(screen.queryByTestId(`workbench-nav-${name}`)).toBeNull();
    }
  });

  it('页面守卫：无权限商户页展示无权限提示，有权限占位页正常渲染，非商户展示申请入驻', async () => {
    const staff = seedAccount({
      nickname: '测试员工',
      roles: ['merchant_staff'],
      merchant_context: { merchant_id: 'm-1', role: 'merchant_staff' },
    });
    seedSession(staff);
    const first = renderWithAuth(<MerchantRefundsPage />);

    const denied = await screen.findByTestId('permission-denied');
    expect(denied.textContent).toContain('无权限访问「退款处理」');
    expect(screen.getByTestId('permission-denied-back-workbench').getAttribute('href')).toBe(
      '/pages/merchant/dashboard/index',
    );
    expect(screen.queryByText('页面骨架已就绪（T03），业务功能由后续任务交付。')).toBeNull();
    first.unmount();

    renderWithAuth(<MerchantReviewsPage />);
    expect((await screen.findByTestId('permission-denied')).textContent).toContain(
      '无权限访问「评价回复」',
    );
  });

  it('有权限的商户页面可访问（owner 访问订单管理，T13 已接入真实功能页）', async () => {
    const owner = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    seedSession(owner);
    renderWithAuth(<MerchantOrdersPage />);

    expect(await screen.findByTestId('merchant-orders-page')).toBeTruthy();
    expect(screen.queryByTestId('permission-denied')).toBeNull();
    expect(screen.queryByText('页面骨架已就绪（T03），业务功能由后续任务交付。')).toBeNull();
  });

  it('非商户账号访问商户页显示申请入驻；缺少商户上下文时提示商户信息待完善', async () => {
    const customer = seedAccount({ nickname: '纯顾客', roles: ['customer'] });
    seedSession(customer);
    const first = renderWithAuth(<MerchantBillsPage />);

    expect(await screen.findByTestId('merchant-apply-notice')).toBeTruthy();
    expect(screen.queryByTestId('merchant-bills-page')).toBeNull();
    first.unmount();

    const brokenOwner = seedAccount({
      nickname: '缺上下文老板',
      roles: ['merchant_owner'],
      merchant_context: null,
    });
    seedSession(brokenOwner);
    renderWithAuth(<MerchantDashboardPage />);

    const missing = await screen.findByTestId('merchant-context-missing');
    expect(missing.textContent).toContain('商户信息待完善');
    expect(screen.queryByTestId('merchant-workbench')).toBeNull();
  });

  it('营业日账单：展示 6.60 元 / 660 分新口径与 501 降级提示，不含旧口径', async () => {
    const owner = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    seedSession(owner);
    const { container } = renderWithAuth(<MerchantBillsPage />);

    expect(await screen.findByTestId('merchant-bills-page')).toBeTruthy();
    const feeCard = screen.getByTestId('saas-day-fee');
    expect(feeCard.textContent).toContain('6.60 元 / 有效营业日');
    expect(feeCard.textContent).toContain('660 分');
    expect(feeCard.textContent).toContain('saas_day_fee');
    expect(feeCard.textContent).toContain('tariff_version');
    expectNoLegacyFeeText(container);

    const notice = await screen.findByTestId('bills-unavailable-notice');
    expect(notice.textContent).toContain('账单明细暂未开放');
    expect(notice.textContent).toContain('错误码：NOT_IMPLEMENTED');
    expect(screen.getByTestId('bills-back-workbench').getAttribute('href')).toBe(
      '/pages/merchant/dashboard/index',
    );
  });

  it('营业日账单：接口可用时渲染明细（应付金额 / 状态 / 费率版本）', async () => {
    const owner = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    seedSession(owner);
    state.bills = {
      items: [
        {
          id: 'bill-1',
          bill_no: 'B20261220',
          merchant_id: 'm-1',
          business_day: '2026-12-20',
          fee_type: 'saas_day_fee',
          tariff_version: 2,
          amount_fen: 660,
          payable_fen: 660,
          status: 'confirmed',
        },
      ],
      page: 1,
      page_size: 20,
      total: 1,
    };
    renderWithAuth(<MerchantBillsPage />);

    const list = await screen.findByTestId('bills-list');
    expect(list.textContent).toContain('共 1 条');
    const row = screen.getByTestId('bill-2026-12-20');
    expect(row.textContent).toContain('已确认');
    expect(row.textContent).toContain('saas_day_fee');
    expect(row.textContent).toContain('6.60 元（660 分）');
    expect(row.textContent).toContain('费率版本 v2');
    expectNoLegacyFeeText(list);
  });

  it('营业日账单：500 错误可重试回到 501 降级提示', async () => {
    const owner = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    seedSession(owner);
    fetchMerchantBills.mockRejectedValueOnce(
      new ApiError({ code: 'INTERNAL_ERROR', status: 500, message: '服务器内部错误' }),
    );
    renderWithAuth(<MerchantBillsPage />);

    const errorBox = await screen.findByTestId('bills-error');
    expect(errorBox.textContent).toContain('服务器内部错误');
    expect(errorBox.textContent).toContain('错误码：INTERNAL_ERROR');

    fireEvent.click(screen.getByTestId('bills-retry'));
    expect(await screen.findByTestId('bills-unavailable-notice')).toBeTruthy();
  });

  it('营业日账单：接口返回 401 时清理会话并回到商户登录页（带 redirect）', async () => {
    const owner = seedPasswordAccount(OWNER_USERNAME, OWNER_PASSWORD, ownerAccountInput());
    seedSession(owner);
    fetchMerchantBills.mockRejectedValueOnce(
      new ApiError({ code: 'UNAUTHENTICATED', status: 401, message: '登录状态已失效' }),
    );
    renderWithAuth(<MerchantBillsPage />);

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/merchant/login/index?redirect=%2Fpages%2Fmerchant%2Fbills%2Findex',
      });
    });
    expect(await screen.findByTestId('login-required')).toBeTruthy();
    expect(state.token).toBeUndefined();
  });
});
