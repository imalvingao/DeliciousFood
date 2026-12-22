import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import CustomerHome from '../../src/pages/customer/home';
import CustomerProfilePage from '../../src/pages/customer/profile';
import MerchantBillsPage from '../../src/pages/merchant/bills';
import {
  bindIdentity,
  listIdentities,
  seedAccount,
  seedPasswordAccount,
  seedSession,
  state,
  unbindIdentity,
} from '../mocks/backend';
import { redirectTo, reLaunch } from '../mocks/taro';
import { renderWithAuth } from './helpers';

describe('路由守卫、登录态恢复与个人中心（组件）', () => {
  it('未登录访问顾客受保护页：跳转首页登录并携带 redirect；不渲染页面内容', async () => {
    renderWithAuth(<CustomerProfilePage />);

    const guard = await screen.findByTestId('login-required');
    expect(guard.textContent).toContain('未登录，正在前往登录');
    const link = screen.getByTestId('login-required-link') as HTMLAnchorElement;
    expect(link.getAttribute('href')).toBe(
      '/pages/customer/home/index?login=1&redirect=%2Fpages%2Fcustomer%2Fprofile%2Findex',
    );
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/customer/home/index?login=1&redirect=%2Fpages%2Fcustomer%2Fprofile%2Findex',
      });
    });
    expect(redirectTo).toHaveBeenCalledTimes(1);
    expect(screen.queryByTestId('customer-profile')).toBeNull();
  });

  it('未登录访问商户受保护页：跳转商户登录页并携带 redirect', async () => {
    renderWithAuth(<MerchantBillsPage />);

    expect(await screen.findByTestId('login-required')).toBeTruthy();
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/merchant/login/index?redirect=%2Fpages%2Fmerchant%2Fbills%2Findex',
      });
    });
    expect(screen.queryByTestId('merchant-bills-page')).toBeNull();
  });

  it('本地令牌失效（/v1/auth/me 401）：清理令牌并回到未登录态', async () => {
    const account = seedPasswordAccount('expired_user', 'Pass#12345', { nickname: '过期会话' });
    seedSession(account);
    state.meError = new ApiError({
      code: 'UNAUTHENTICATED',
      status: 401,
      message: '登录状态已失效',
    });
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('login-entry')).toBeTruthy();
    expect(screen.queryByTestId('home-auth-error')).toBeNull();
    expect(screen.queryByTestId('home-member')).toBeNull();
    expect(state.token).toBeUndefined();
  });

  it('登录态恢复网络异常：展示错误并可重试成功', async () => {
    const account = seedPasswordAccount('retry_user', 'Pass#12345', { nickname: '重试用户' });
    seedSession(account);
    state.meError = new ApiError({
      code: 'INTERNAL_ERROR',
      status: 500,
      message: '服务暂不可用',
    });
    renderWithAuth(<CustomerHome />);

    const errorCard = await screen.findByTestId('home-auth-error');
    expect(errorCard.textContent).toContain('服务暂不可用');
    expect(errorCard.textContent).toContain('错误码：INTERNAL_ERROR');

    state.meError = null;
    fireEvent.click(screen.getByTestId('home-auth-retry'));
    expect(await screen.findByTestId('home-member')).toBeTruthy();
    expect(screen.getByText('重试用户')).toBeTruthy();
  });

  it('受保护页登录态校验失败：展示错误，重试通过后渲染页面', async () => {
    const account = seedPasswordAccount('guard_retry', 'Pass#12345', { nickname: '守卫重试' });
    seedSession(account);
    state.meError = new ApiError({
      code: 'INTERNAL_ERROR',
      status: 500,
      message: '服务暂不可用',
    });
    renderWithAuth(<CustomerProfilePage />);

    const errorGuard = await screen.findByTestId('auth-error');
    expect(errorGuard.textContent).toContain('登录状态校验失败');
    expect(errorGuard.textContent).toContain('服务暂不可用');

    state.meError = null;
    fireEvent.click(screen.getByTestId('auth-retry'));
    expect(await screen.findByTestId('customer-profile')).toBeTruthy();
    expect(screen.queryByTestId('auth-error')).toBeNull();
  });

  it('个人中心：展示资料、订单/提议入口与无商户角色提示；退出登录清理会话', async () => {
    const account = seedPasswordAccount('profile_customer', 'Pass#12345', {
      nickname: '张三',
      phone_masked: '138****1234',
      roles: ['customer'],
      identities: [{ provider: 'phone', provider_uid: '13812341234' }],
    });
    seedSession(account);
    renderWithAuth(<CustomerProfilePage />);

    expect(await screen.findByTestId('customer-profile')).toBeTruthy();
    expect(screen.getByTestId('profile-nickname').textContent).toBe('张三');
    expect(screen.getByTestId('profile-phone').textContent).toBe('138****1234');
    expect(screen.getByTestId('profile-info').textContent).toContain('正常');
    expect(screen.getByTestId('profile-roles').textContent).toBe('顾客');

    expect(screen.getByTestId('profile-orders-entry').getAttribute('href')).toBe(
      '/pages/customer/bookings/index',
    );
    expect(screen.getByTestId('profile-ideas-entry').getAttribute('href')).toBe(
      '/pages/customer/ideas/index',
    );
    expect(screen.getByTestId('profile-home-entry').getAttribute('href')).toBe(
      '/pages/customer/home/index',
    );
    expect(screen.getByTestId('profile-merchant-hint').textContent).toContain('申请入驻');
    expect(screen.queryByTestId('profile-merchant-entry')).toBeNull();

    // 身份列表：账号密码 + 手机号（脱敏展示），两种方式允许解绑
    const list = await screen.findByTestId('identity-list');
    expect(list.textContent).toContain('账号密码');
    expect(screen.getByTestId('identity-item-phone').textContent).toContain('138****1234');
    expect(screen.getByTestId('identity-unbind-password').getAttribute('data-disabled')).toBe(
      'false',
    );
    expect(screen.queryByTestId('last-identity-notice')).toBeNull();

    fireEvent.click(screen.getByTestId('logout-button'));
    await waitFor(() => {
      expect(reLaunch).toHaveBeenCalledWith({ url: '/pages/customer/home/index' });
    });
    expect(state.calls.some((call) => call.name === 'logout')).toBe(true);
    expect(state.token).toBeUndefined();
  });

  it('个人中心：具备商户权限时展示工作台入口；仅剩一种登录方式时禁止解绑', async () => {
    const account = seedPasswordAccount('profile_owner', 'Pass#12345', {
      nickname: '商户老板',
      roles: ['merchant_owner', 'customer'],
      merchant_context: {
        merchant_id: 'm-1',
        merchant_name: '测试商户',
        role: 'merchant_owner',
      },
    });
    seedSession(account);
    renderWithAuth(<CustomerProfilePage />);

    expect(await screen.findByTestId('customer-profile')).toBeTruthy();
    expect(screen.getByTestId('profile-merchant-entry').getAttribute('href')).toBe(
      '/pages/merchant/dashboard/index',
    );
    expect(screen.queryByTestId('profile-merchant-hint')).toBeNull();
    expect(screen.getByTestId('profile-roles').textContent).toBe('商户老板 / 顾客');

    expect(await screen.findByTestId('last-identity-notice')).toBeTruthy();
    expect(screen.getByTestId('last-identity-notice').textContent).toContain(
      '至少需要保留一种登录方式',
    );
    const unbind = screen.getByTestId('identity-unbind-password');
    expect(unbind.getAttribute('data-disabled')).toBe('true');
    fireEvent.click(unbind);
    expect(screen.queryByTestId('identity-unbind-prompt')).toBeNull();
    expect(unbindIdentity).not.toHaveBeenCalled();
  });

  it('显式绑定：未勾选确认不发请求；勾选后提交 confirm_merge=true 并刷新列表', async () => {
    const account = seedPasswordAccount('bind_phone_user', 'Pass#12345', { nickname: '绑定用户' });
    seedSession(account);
    renderWithAuth(<CustomerProfilePage />);

    await screen.findByTestId('identity-list');
    fireEvent.change(screen.getByTestId('bind-phone-input'), {
      target: { value: '13812345678' },
    });
    fireEvent.click(screen.getByTestId('bind-submit'));

    expect(await screen.findByTestId('bind-confirm-error')).toBeTruthy();
    expect(screen.getByTestId('bind-confirm-error').textContent).toBe('绑定身份需用户显式确认');
    expect(bindIdentity).not.toHaveBeenCalled();

    const checkbox = screen.getByTestId('bind-confirm-checkbox');
    expect(checkbox.getAttribute('aria-checked')).toBe('false');
    fireEvent.click(checkbox);
    expect(checkbox.getAttribute('aria-checked')).toBe('true');

    fireEvent.click(screen.getByTestId('bind-submit'));
    const success = await screen.findByTestId('bind-success');
    expect(success.textContent).toContain('绑定成功：手机号');
    expect(bindIdentity).toHaveBeenCalledWith({
      provider: 'phone',
      phone: '13812345678',
      confirm_merge: true,
    });
    expect(await screen.findByTestId('identity-item-phone')).toBeTruthy();
  });

  it('显式绑定：身份已被其他账号绑定 / 已绑定当前账号时展示服务端 409 文案', async () => {
    seedAccount({
      nickname: '其他账号',
      roles: ['customer'],
      identities: [{ provider: 'phone', provider_uid: '13900001111' }],
    });
    const main = seedPasswordAccount('bind_conflict_user', 'Pass#12345', {
      nickname: '主账号',
      identities: [{ provider: 'phone', provider_uid: '13800002222' }],
    });
    seedSession(main);
    renderWithAuth(<CustomerProfilePage />);
    await screen.findByTestId('identity-list');

    fireEvent.change(screen.getByTestId('bind-phone-input'), {
      target: { value: '13900001111' },
    });
    fireEvent.click(screen.getByTestId('bind-confirm-checkbox'));
    fireEvent.click(screen.getByTestId('bind-submit'));

    const otherError = await screen.findByTestId('bind-error');
    expect(otherError.textContent).toContain(
      '该身份已绑定到其他账号，不会自动合并；请由用户显式操作',
    );
    expect(otherError.textContent).toContain('错误码：CONFLICT');
    expect(screen.queryByTestId('identity-item-phone')?.textContent).not.toContain('13900001111');

    fireEvent.change(screen.getByTestId('bind-phone-input'), {
      target: { value: '13800002222' },
    });
    fireEvent.click(screen.getByTestId('bind-submit'));
    // 上一次失败后确认框可能保留；如被重置则重新勾选
    if (screen.queryByTestId('bind-confirm-checkbox')?.getAttribute('aria-checked') !== 'true') {
      fireEvent.click(screen.getByTestId('bind-confirm-checkbox'));
      fireEvent.click(screen.getByTestId('bind-submit'));
    }
    await waitFor(() => {
      const notice = screen.getByTestId('bind-error');
      expect(notice.textContent).toContain('该登录方式已绑定到当前账号');
    });
  });

  it('显式绑定微信小程序：缺少参数时本地校验；补齐后携带 confirm_merge=true 提交', async () => {
    const account = seedPasswordAccount('bind_wechat_user', 'Pass#12345', { nickname: '微信绑定' });
    seedSession(account);
    renderWithAuth(<CustomerProfilePage />);
    await screen.findByTestId('identity-list');

    fireEvent.click(screen.getByTestId('bind-provider-wechat_miniapp'));
    fireEvent.click(screen.getByTestId('bind-confirm-checkbox'));
    fireEvent.click(screen.getByTestId('bind-submit'));

    expect(await screen.findByTestId('bind-appid-error')).toBeTruthy();
    expect(screen.getByTestId('bind-code-error').textContent).toContain('绑定参数不完整');
    expect(bindIdentity).not.toHaveBeenCalled();

    fireEvent.change(screen.getByTestId('bind-appid-input'), { target: { value: 'wx-bind-app' } });
    fireEvent.change(screen.getByTestId('bind-code-input'), { target: { value: 'wx-bind-code' } });
    fireEvent.click(screen.getByTestId('bind-submit'));

    const success = await screen.findByTestId('bind-success');
    expect(success.textContent).toContain('绑定成功：微信小程序');
    expect(bindIdentity).toHaveBeenCalledWith({
      provider: 'wechat_miniapp',
      app_id: 'wx-bind-app',
      code: 'wx-bind-code',
      confirm_merge: true,
    });
    expect(screen.getByTestId('identity-item-wechat_miniapp').textContent).toContain('wx-bind-app');
  });

  it('显式解绑：二次确认后可取消；确认后解绑并刷新，仅剩一种方式时禁用解绑', async () => {
    const account = seedPasswordAccount('unbind_user', 'Pass#12345', {
      nickname: '解绑用户',
      identities: [{ provider: 'phone', provider_uid: '13812345678' }],
    });
    seedSession(account);
    const phoneIdentityId = account.identities.find((item) => item.provider === 'phone')?.id;
    renderWithAuth(<CustomerProfilePage />);
    await screen.findByTestId('identity-list');

    fireEvent.click(screen.getByTestId('identity-unbind-phone'));
    expect(await screen.findByTestId('identity-unbind-prompt')).toBeTruthy();
    fireEvent.click(screen.getByTestId('identity-unbind-cancel'));
    expect(screen.queryByTestId('identity-unbind-prompt')).toBeNull();
    expect(unbindIdentity).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('identity-unbind-phone'));
    fireEvent.click(await screen.findByTestId('identity-unbind-confirm'));

    const success = await screen.findByTestId('identity-action-success');
    expect(success.textContent).toContain('解绑成功');
    expect(unbindIdentity).toHaveBeenCalledWith(phoneIdentityId);
    await waitFor(() => {
      expect(screen.queryByTestId('identity-item-phone')).toBeNull();
    });
    expect(screen.getByTestId('last-identity-notice')).toBeTruthy();
    expect(screen.getByTestId('identity-unbind-password').getAttribute('data-disabled')).toBe(
      'true',
    );
  });

  it('显式解绑：服务端 409（至少保留一种登录方式）原样展示且不误删列表', async () => {
    const account = seedPasswordAccount('unbind_conflict', 'Pass#12345', {
      nickname: '解绑冲突',
      identities: [{ provider: 'phone', provider_uid: '13812345678' }],
    });
    seedSession(account);
    unbindIdentity.mockRejectedValueOnce(
      new ApiError({ code: 'CONFLICT', status: 409, message: '至少需要保留一种登录方式' }),
    );
    renderWithAuth(<CustomerProfilePage />);
    await screen.findByTestId('identity-list');

    fireEvent.click(screen.getByTestId('identity-unbind-phone'));
    fireEvent.click(await screen.findByTestId('identity-unbind-confirm'));

    const error = await screen.findByTestId('identity-action-error');
    expect(error.textContent).toContain('至少需要保留一种登录方式');
    expect(error.textContent).toContain('错误码：CONFLICT');
    expect(screen.getByTestId('identity-item-phone')).toBeTruthy();
    expect(screen.getByTestId('identity-item-password')).toBeTruthy();
  });

  it('身份列表加载失败可重试；会话失效（401）时清理登录态并跳转登录', async () => {
    const account = seedPasswordAccount('identities_retry', 'Pass#12345', {
      nickname: '身份重试',
      identities: [{ provider: 'phone', provider_uid: '13812345678' }],
    });
    seedSession(account);
    state.identitiesError = new ApiError({
      code: 'INTERNAL_ERROR',
      status: 500,
      message: '登录方式列表加载失败',
    });
    const first = renderWithAuth(<CustomerProfilePage />);

    const errorBox = await screen.findByTestId('identities-error');
    expect(errorBox.textContent).toContain('登录方式列表加载失败');
    state.identitiesError = null;
    fireEvent.click(screen.getByTestId('identities-retry'));
    expect(await screen.findByTestId('identity-list')).toBeTruthy();
    expect(listIdentities).toHaveBeenCalled();
    first.unmount();

    state.identitiesError = new ApiError({
      code: 'UNAUTHENTICATED',
      status: 401,
      message: '登录状态已失效',
    });
    renderWithAuth(<CustomerProfilePage />);
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({
        url: '/pages/customer/home/index?login=1&redirect=%2Fpages%2Fcustomer%2Fprofile%2Findex',
      });
    });
    expect(state.token).toBeUndefined();
    expect(await screen.findByTestId('login-required')).toBeTruthy();
  });
});
