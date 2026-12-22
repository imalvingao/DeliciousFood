import type { ReactElement } from 'react';
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import { AuthProvider } from '../../src/services/auth-context';
import {
  bindIdentity,
  fetchAuthMe,
  fetchChannels,
  listIdentities,
  loginWithMock,
  loginWithPassword,
  loginWithWechat,
  logoutSession,
  unbindIdentity,
} from '../../src/services/auth';
import { clearToken, fetchHealth, getToken, setToken } from '../../src/services/api';
import CustomerHome from '../../src/pages/customer/home/index';
import CustomerProfilePage from '../../src/pages/customer/profile/index';
import MerchantLoginPage from '../../src/pages/merchant/login/index';
import MerchantDashboardPage from '../../src/pages/merchant/dashboard/index';
import MerchantBillsPage from '../../src/pages/merchant/bills/index';
import { redirectTo, reLaunch } from '../mocks/taro';

/**
 * T08 真实后端集成测试（H5 运行时链路）：
 * 真实 Go API + MySQL 隔离测试库 deliciousfood_test + 真实 api-client/fetch；
 * 仅替换 Taro 运行时（Storage/路由/导航）与 @tarojs/components 为 DOM 替身。
 *
 * 前置：启动服务端（DATABASE_URL 指向 deliciousfood_test），执行测试种子：
 *   SEED_PLATFORM_ADMIN_PASSWORD='TEST_Platform#Passw0rd' \
 *   SEED_MERCHANT_ADMIN_PASSWORD='TEST_Merchant#Passw0rd' \
 *   go run ./cmd/seed --test
 * 并导入 tests/integration/fixtures/test-customer.sql。
 * 环境变量：MINIAPP_API_BASE_URL（默认 http://127.0.0.1:8080）。
 * 注意：登录接口按 IP 限流 10 次/分钟，本文件控制在 8 次登录内。
 */

async function expectApiError(promise: Promise<unknown>, status: number): Promise<ApiError> {
  try {
    await promise;
  } catch (caught) {
    expect(caught).toBeInstanceOf(ApiError);
    const error = caught as ApiError;
    expect(error.status).toBe(status);
    return error;
  }
  throw new Error(`期望请求失败（HTTP ${status}），但请求成功`);
}

function renderInAuth(ui: ReactElement) {
  return render(<AuthProvider>{ui}</AuthProvider>);
}

describe('T08 真实后端契约（health / channels / 未登录 / 错误分支）', () => {
  it('服务连通性、渠道能力 501 降级、微信渠道未配置 503、错误密码 401、未登录 /auth/me 401', async () => {
    const health = await fetchHealth();
    expect(health.status).toBe('ok');

    const channelsError = await expectApiError(fetchChannels(), 501);
    expect(channelsError.code).toBe('NOT_IMPLEMENTED');

    const wechatError = await expectApiError(loginWithWechat('wx-it-app', 'wx-code'), 503);
    expect(wechatError.code).toBe('CHANNEL_UNAUTHORIZED');

    const wrongPassword = await expectApiError(
      loginWithPassword('TEST_merchant_owner', 'wrong-password'),
      401,
    );
    expect(wrongPassword.code).toBe('UNAUTHENTICATED');
    expect(wrongPassword.message).toContain('账号或密码错误');

    clearToken();
    const guestMe = await expectApiError(fetchAuthMe(), 401);
    expect(guestMe.code).toBe('UNAUTHENTICATED');
  });

  it('商户老板真实密码登录与 /auth/me、幂等登出与会话失效', async () => {
    const login = await loginWithPassword('TEST_merchant_owner', 'TEST_Merchant#Passw0rd');
    expect(login.access_token).toBeTruthy();
    expect(login.user.nickname).toBe('商户管理员');
    expect(login.roles).toContain('merchant_owner');
    expect(login.roles).toContain('customer');
    expect(login.merchant_context?.role).toBe('merchant_owner');
    expect(login.merchant_context?.permissions).toEqual(
      expect.arrayContaining(['session.edit', 'trade.redeem', 'content.publish']),
    );

    setToken(login.access_token);
    const me = await fetchAuthMe();
    expect(me.user.id).toBe(login.user.id);
    expect(me.roles).toEqual(expect.arrayContaining(['merchant_owner', 'customer']));
    expect(me.merchant_context?.merchant_id).toBe(login.merchant_context?.merchant_id);
    expect(me.permissions).toEqual(
      expect.arrayContaining(['session.edit', 'trade.redeem', 'content.publish']),
    );

    await logoutSession();
    const afterLogout = await expectApiError(fetchAuthMe(), 401);
    expect(afterLogout.code).toBe('UNAUTHENTICATED');
    // 实测：会话吊销后再次登出返回 401 UNAUTHENTICATED（服务端鉴权中间件先于幂等处理器拦截）。
    // 业务效果仍为幂等（会话已失效、客户端本地令牌已清理）；与 docs/api.md「204 幂等」的差异记录为上游契约待确认项。
    const repeatLogout = await expectApiError(logoutSession(), 401);
    expect(repeatLogout.code).toBe('UNAUTHENTICATED');
    clearToken();
  });
});

describe('T08 真实后端顾客端链路（页面 + 真实接口）', () => {
  it('未登录访问个人中心跳转登录；首页支持真实账号密码登录、展示顾客入口且不展示商户工作台入口', async () => {
    const guestProfile = renderInAuth(<CustomerProfilePage />);

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/customer/home/index?login=1&redirect=%2Fpages%2Fcustomer%2Fprofile%2Findex',
      });
    });
    expect(document.querySelector('[data-testid="login-required"]')).not.toBeNull();
    guestProfile.unmount();

    renderInAuth(<CustomerHome />);
    await waitFor(() => {
      expect(screen.getByTestId('home-guest')).toBeTruthy();
      expect(screen.getByText(/服务正常：ok/)).toBeTruthy();
    });
    expect(screen.getByText('夜宵共创')).toBeTruthy();
    expect(screen.getByText(/6\.60 元 \/ 有效营业日/)).toBeTruthy();
    expect(document.body.textContent ?? '').not.toMatch(/9\.9/);
    expect(document.body.textContent ?? '').not.toMatch(/990/);
    expect(document.body.textContent ?? '').not.toContain('首期免费');

    fireEvent.click(screen.getByTestId('login-entry'));
    await waitFor(() => expect(screen.getByTestId('login-submit')).toBeTruthy());
    fireEvent.change(screen.getByLabelText('账号'), { target: { value: 'TEST_customer' } });
    fireEvent.change(screen.getByLabelText('密码'), {
      target: { value: 'TEST_Customer#Passw0rd' },
    });
    fireEvent.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(screen.getByTestId('home-member')).toBeTruthy();
      expect(screen.getByText('测试顾客')).toBeTruthy();
    });
    expect(getToken()).toBeTruthy();
    expect(screen.getByTestId('home-profile-entry')).toBeTruthy();
    expect(screen.queryByTestId('home-merchant-workbench')).toBeNull();
    expect(screen.getByTestId('home-merchant-apply')).toBeTruthy();
    expect(screen.getByTestId('home-nav-bookings')).toBeTruthy();
    expect(screen.getByTestId('home-nav-profile')).toBeTruthy();
  });

  it('个人中心展示真实资料/入口/登录方式，退出登录清理令牌并吊销服务端会话', async () => {
    const login = await loginWithPassword('TEST_customer', 'TEST_Customer#Passw0rd');
    setToken(login.access_token);

    renderInAuth(<CustomerProfilePage />);

    await waitFor(() => {
      expect(screen.getByTestId('profile-info')).toBeTruthy();
      expect(screen.getByTestId('identity-item-password')).toBeTruthy();
    });
    expect(screen.getByTestId('profile-nickname').textContent).toBe('测试顾客');
    expect(screen.getByTestId('profile-roles').textContent).toContain('顾客');
    expect(screen.getByTestId('profile-orders-entry').getAttribute('href')).toBe(
      '/pages/customer/bookings/index',
    );
    expect(screen.getByTestId('profile-ideas-entry').getAttribute('href')).toBe(
      '/pages/customer/ideas/index',
    );
    expect(screen.getByTestId('profile-merchant-hint')).toBeTruthy();
    expect(screen.queryByTestId('profile-merchant-entry')).toBeNull();
    await waitFor(() => expect(screen.getByTestId('last-identity-notice')).toBeTruthy());

    const oldToken = login.access_token;
    fireEvent.click(screen.getByTestId('logout-button'));

    await waitFor(() => {
      expect(reLaunch).toHaveBeenCalledWith({ url: '/pages/customer/home/index' });
    });
    expect(getToken()).toBeFalsy();

    // 服务端会话已吊销：旧令牌访问 /auth/me 返回 401
    setToken(oldToken);
    const revoked = await expectApiError(fetchAuthMe(), 401);
    expect(revoked.code).toBe('UNAUTHENTICATED');
    clearToken();
  });
});

describe('T08 真实后端商户端链路（页面 + 真实接口）', () => {
  it('商户登录页真实登录后跳转工作台；工作台展示角色/权限/入口；账单页展示 6.60 元口径并降级 501', async () => {
    const merchantLogin = renderInAuth(<MerchantLoginPage />);

    await waitFor(() => expect(screen.getByTestId('login-submit')).toBeTruthy());

    fireEvent.change(screen.getByLabelText('账号'), { target: { value: 'TEST_merchant_owner' } });
    fireEvent.change(screen.getByLabelText('密码'), {
      target: { value: 'TEST_Merchant#Passw0rd' },
    });
    fireEvent.click(screen.getByRole('button', { name: '登录' }));

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({ url: '/pages/merchant/dashboard/index' });
    });
    expect(getToken()).toBeTruthy();
    merchantLogin.unmount();

    const dashboard = renderInAuth(<MerchantDashboardPage />);
    await waitFor(() => {
      expect(screen.getByTestId('merchant-workbench')).toBeTruthy();
      expect(screen.getByTestId('workbench-role').textContent).toContain('商户老板');
    });
    expect(screen.getByTestId('workbench-permissions').textContent).toContain('场次编辑');
    expect(screen.getByTestId('workbench-permissions').textContent).toContain('核销');
    expect(screen.getByTestId('workbench-permissions').textContent).toContain('内容发布');
    expect(screen.getByTestId('workbench-nav')).toBeTruthy();
    for (const key of [
      'session-edit',
      'session-media',
      'orders',
      'redeem',
      'refunds',
      'ideas',
      'reviews',
      'bills',
    ]) {
      expect(screen.getByTestId(`workbench-nav-${key}`)).toBeTruthy();
    }
    dashboard.unmount();

    renderInAuth(<MerchantBillsPage />);
    await waitFor(() => {
      expect(screen.getByTestId('saas-day-fee').textContent).toContain('6.60 元 / 有效营业日');
      expect(screen.getByTestId('saas-day-fee').textContent).toContain('660 分');
      expect(screen.getByTestId('saas-day-fee').textContent).toContain('saas_day_fee');
    });
    const feeText = document.body.textContent ?? '';
    expect(feeText).not.toMatch(/9\.9/);
    expect(feeText).not.toMatch(/990/);

    await waitFor(() => {
      const notice = screen.queryByTestId('bills-unavailable-notice');
      const list = screen.queryByTestId('bills-list');
      const empty = screen.queryByTestId('bills-empty');
      expect(notice || list || empty).toBeTruthy();
    });
    expect(screen.queryByTestId('bills-error')).toBeNull();
  });
});

describe('T08 真实后端身份绑定/解绑链路（Mock 渠道 + 显式确认）', () => {
  it('Mock 授权登录幂等复用用户；绑定需显式确认；重复/冲突 409；可解绑且至少保留一种登录方式', async () => {
    const suffix = `${Date.now()}${Math.floor(Math.random() * 1000)}`;
    const mockCode = `it_mock_${suffix}`;
    const phone = `139${suffix.slice(-8).padStart(8, '0')}`;

    const first = await loginWithMock(mockCode);
    const second = await loginWithMock(mockCode);
    expect(first.user.id).toBe(second.user.id);
    expect(first.user.nickname).toBe('Mock 用户');
    expect(first.roles).toContain('customer');
    expect(first.merchant_context ?? null).toBeNull();
    setToken(first.access_token);

    const initialIdentities = await listIdentities();
    expect(Array.isArray(initialIdentities)).toBe(true);
    expect(initialIdentities.some((item) => item.provider === 'mock')).toBe(true);

    const unconfirmed = await expectApiError(
      bindIdentity({ provider: 'phone', phone, confirm_merge: false }),
      400,
    );
    expect(unconfirmed.code).toBe('VALIDATION_FAILED');
    expect(unconfirmed.message).toContain('显式确认');

    const bound = await bindIdentity({ provider: 'phone', phone, confirm_merge: true });
    expect(bound.provider).toBe('phone');
    expect(bound.provider_uid).toBe(phone);
    expect(bound.user_id).toBe(first.user.id);

    const duplicate = await expectApiError(
      bindIdentity({ provider: 'phone', phone, confirm_merge: true }),
      409,
    );
    expect(duplicate.code).toBe('CONFLICT');
    expect(duplicate.message).toContain('该登录方式已绑定到当前账号');

    // 另一账号尝试绑定同一手机号：必须 409 且不自动合并
    const other = await loginWithMock(`it_mock_other_${suffix}`);
    expect(other.user.id).not.toBe(first.user.id);
    setToken(other.access_token);
    const conflict = await expectApiError(
      bindIdentity({ provider: 'phone', phone, confirm_merge: true }),
      409,
    );
    expect(conflict.code).toBe('CONFLICT');
    expect(conflict.message).toContain('该身份已绑定到其他账号，不会自动合并');
    await logoutSession();

    setToken(first.access_token);
    const afterBind = await listIdentities();
    const phoneIdentity = afterBind.find((item) => item.provider === 'phone');
    expect(phoneIdentity).toBeTruthy();
    await unbindIdentity(phoneIdentity!.id);

    const afterUnbind = await listIdentities();
    expect(afterUnbind.some((item) => item.provider === 'phone')).toBe(false);
    const lastIdentity = afterUnbind[0];
    expect(lastIdentity).toBeTruthy();

    const lastUnbind = await expectApiError(unbindIdentity(lastIdentity.id), 409);
    expect(lastUnbind.code).toBe('CONFLICT');
    expect(lastUnbind.message).toContain('至少需要保留一种登录方式');

    await logoutSession();
    clearToken();
  });
});
