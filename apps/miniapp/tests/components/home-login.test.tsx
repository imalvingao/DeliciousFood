import { describe, expect, it } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { ApiError } from 'api-client';
import CustomerHome from '../../src/pages/customer/home';
import { CHANNEL_DISABLED_NOTICE, CHANNELS_UNAVAILABLE_NOTICE } from '../../src/config/auth-flow';
import { MERCHANT_LOGIN_ROUTE_PATH } from '../../src/config/routes';
import { loginWithRequest, seedPasswordAccount, state } from '../mocks/backend';
import { clearToken } from '../mocks/api-service';
import { redirectTo, reLaunch, setRouterParams } from '../mocks/taro';
import { clickLogin, expectNoLegacyFeeText, fillPasswordForm, renderWithAuth } from './helpers';

const CUSTOMER_USERNAME = 'TEST_customer';
const CUSTOMER_PASSWORD = 'TEST_Customer#Passw0rd';

describe('顾客端首页与登录（组件）', () => {
  it('访客首页展示产品名、SaaS 日费新口径与登录入口，不含旧口径文案', async () => {
    const { container } = renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('customer-home')).toBeTruthy();
    expect(screen.getByText('夜宵共创')).toBeTruthy();
    expect(screen.getByText(/6\.60 元 \/ 有效营业日/)).toBeTruthy();
    expect(screen.getByText(/660 分/)).toBeTruthy();
    expectNoLegacyFeeText(container);

    expect(screen.getByTestId('login-entry')).toBeTruthy();
    expect(screen.getByTestId('home-guest')).toBeTruthy();
    const merchantLogin = screen.getByTestId('home-merchant-login') as HTMLAnchorElement;
    expect(merchantLogin.getAttribute('href')).toBe(`/${MERCHANT_LOGIN_ROUTE_PATH}`);
    expect(screen.queryByTestId('home-member')).toBeNull();

    // 健康检查走 services/api（mock 返回 ok）
    expect(await screen.findByText('服务正常：ok')).toBeTruthy();
  });

  it('账号密码登录成功：展示用户资料、顾客端入口与无商户角色提示', async () => {
    seedPasswordAccount(CUSTOMER_USERNAME, CUSTOMER_PASSWORD, {
      nickname: '测试顾客',
      phone_masked: '138****0001',
      roles: ['customer'],
      identities: [],
    });
    renderWithAuth(<CustomerHome />);

    fireEvent.click(await screen.findByTestId('login-entry'));
    expect(await screen.findByTestId('login-panel')).toBeTruthy();
    expect(screen.queryByRole('button', { name: '登录' })).toBeTruthy();

    fillPasswordForm(CUSTOMER_USERNAME, CUSTOMER_PASSWORD);
    clickLogin();

    expect(await screen.findByTestId('home-member')).toBeTruthy();
    expect(screen.getByText('测试顾客')).toBeTruthy();
    expect(screen.getByText('138****0001')).toBeTruthy();
    expect(screen.queryByTestId('login-panel')).toBeNull();

    expect(loginWithRequest).toHaveBeenCalledWith({
      provider: 'password',
      username: CUSTOMER_USERNAME,
      password: CUSTOMER_PASSWORD,
    });

    // 顾客端入口：除首页外的 5 条顾客路由均可访问
    expect(screen.getByTestId('home-customer-nav')).toBeTruthy();
    for (const name of ['booking', 'bookings', 'review', 'ideas', 'profile']) {
      expect(screen.getByTestId(`home-nav-${name}`)).toBeTruthy();
    }
    expect(screen.getByTestId('home-profile-entry').getAttribute('href')).toBe(
      '/pages/customer/profile/index',
    );

    // 无商户角色：仅提示申请入驻，不展示工作台入口
    expect(screen.getByTestId('home-merchant-apply').textContent).toContain('申请入驻');
    expect(screen.queryByTestId('home-merchant-workbench')).toBeNull();
    expectNoLegacyFeeText(document.body);
  });

  it('登录表单空值校验不发请求；401 展示服务端 message 与错误码', async () => {
    seedPasswordAccount(CUSTOMER_USERNAME, CUSTOMER_PASSWORD, { nickname: '测试顾客' });
    renderWithAuth(<CustomerHome />);

    fireEvent.click(await screen.findByTestId('login-entry'));
    clickLogin();

    expect(await screen.findByTestId('login-username-error')).toBeTruthy();
    expect(screen.getByTestId('login-password-error').textContent).toBe('请输入密码');
    expect(loginWithRequest).not.toHaveBeenCalled();

    fillPasswordForm(CUSTOMER_USERNAME, 'wrong-password');
    clickLogin();

    const notice = await screen.findByTestId('login-error');
    expect(notice.textContent).toContain('账号或密码错误');
    expect(notice.textContent).toContain('错误码：UNAUTHENTICATED');
    expect(screen.queryByTestId('home-member')).toBeNull();
    expect(state.token).toBeUndefined();
  });

  it('429 限流提示附带等待秒数', async () => {
    seedPasswordAccount(CUSTOMER_USERNAME, CUSTOMER_PASSWORD, { nickname: '测试顾客' });
    loginWithRequest.mockRejectedValueOnce(
      new ApiError({
        code: 'RATE_LIMITED',
        status: 429,
        message: '登录尝试过于频繁',
        details: { retry_after_seconds: 300 },
      }),
    );
    renderWithAuth(<CustomerHome />);

    fireEvent.click(await screen.findByTestId('login-entry'));
    fillPasswordForm(CUSTOMER_USERNAME, CUSTOMER_PASSWORD);
    clickLogin();

    const notice = await screen.findByTestId('login-error');
    expect(notice.textContent).toContain('登录尝试过于频繁（约 300 秒后可重试）');
    expect(notice.textContent).toContain('错误码：RATE_LIMITED');
  });

  it('Mock 授权登录创建并复用同一身份；渠道能力 501 时展示降级提示；退出登录清理会话', async () => {
    renderWithAuth(<CustomerHome />);

    fireEvent.click(await screen.findByTestId('login-entry'));
    fireEvent.click(screen.getByTestId('login-mode-mock'));

    const channelNotice = await screen.findByTestId('channel-notice');
    expect(channelNotice.textContent).toBe(CHANNELS_UNAVAILABLE_NOTICE);

    fireEvent.change(screen.getByLabelText('Mock 授权码'), { target: { value: 'smoke-code' } });
    clickLogin();

    expect(await screen.findByTestId('home-member')).toBeTruthy();
    expect(screen.getByText('Mock 用户')).toBeTruthy();
    expect(loginWithRequest).toHaveBeenCalledWith({ provider: 'mock', code: 'smoke-code' });
    expect(state.accounts).toHaveLength(1);

    // 退出登录：调用 logout 并 reLaunch 回首页
    fireEvent.click(screen.getByTestId('logout-button'));
    await waitFor(() => {
      expect(reLaunch).toHaveBeenCalledWith({ url: '/pages/customer/home/index' });
    });
    expect(await screen.findByTestId('login-entry')).toBeTruthy();
    expect(state.token).toBeUndefined();
    expect(state.accounts).toHaveLength(1);

    // 再次使用同一授权码登录：复用同一账号，不重复创建
    fireEvent.click(screen.getByTestId('login-entry'));
    fireEvent.click(await screen.findByTestId('login-mode-mock'));
    await screen.findByTestId('channel-notice');
    fireEvent.change(screen.getByLabelText('Mock 授权码'), { target: { value: 'smoke-code' } });
    clickLogin();

    expect(await screen.findByTestId('home-member')).toBeTruthy();
    expect(state.accounts).toHaveLength(1);
    expect(state.credentials).toHaveLength(0);
  });

  it('微信授权：本地必填校验、503 CHANNEL_UNAUTHORIZED 原样展示', async () => {
    renderWithAuth(<CustomerHome />);

    fireEvent.click(await screen.findByTestId('login-entry'));
    fireEvent.click(screen.getByTestId('login-mode-wechat'));
    clickLogin();

    expect(await screen.findByTestId('login-appid-error')).toBeTruthy();
    expect(screen.getByTestId('login-code-error').textContent).toBe('请输入授权码');
    expect(loginWithRequest).not.toHaveBeenCalled();

    fireEvent.change(screen.getByLabelText('AppID'), { target: { value: 'wx-test-app' } });
    fireEvent.change(screen.getByLabelText('授权码'), { target: { value: 'wx-code-1' } });
    clickLogin();

    const notice = await screen.findByTestId('login-error');
    expect(notice.textContent).toContain('渠道暂未授权或配置缺失');
    expect(notice.textContent).toContain('错误码：CHANNEL_UNAUTHORIZED');
    expect(loginWithRequest).toHaveBeenCalledWith({
      provider: 'wechat_miniapp',
      app_id: 'wx-test-app',
      code: 'wx-code-1',
    });
  });

  it('渠道停用：展示停用提示并阻止提交；渠道可用时展示能力说明', async () => {
    state.channels = [
      {
        code: 'wechat_miniapp',
        name: '微信小程序',
        enabled: false,
        status: 'disabled',
        capabilities: { login: false },
      },
    ];
    const { unmount } = renderWithAuth(<CustomerHome />);

    fireEvent.click(await screen.findByTestId('login-entry'));
    fireEvent.click(screen.getByTestId('login-mode-wechat'));
    expect(await screen.findByTestId('channel-disabled-notice')).toBeTruthy();
    expect(screen.getByTestId('channel-disabled-notice').textContent).toBe(CHANNEL_DISABLED_NOTICE);
    expect(screen.getByTestId('login-submit').getAttribute('data-disabled')).toBe('true');

    fireEvent.change(screen.getByLabelText('AppID'), { target: { value: 'wx-test-app' } });
    fireEvent.change(screen.getByLabelText('授权码'), { target: { value: 'wx-code-1' } });
    clickLogin();

    expect(screen.getByTestId('login-submit').getAttribute('data-disabled')).toBe('true');
    expect(loginWithRequest).not.toHaveBeenCalled();
    unmount();

    state.channels = [
      {
        code: 'wechat_miniapp',
        name: '微信小程序',
        enabled: true,
        status: 'active',
        note: '需服务端配置微信参数',
        capabilities: { login: true },
      },
    ];
    renderWithAuth(<CustomerHome />);
    fireEvent.click(await screen.findByTestId('login-entry'));
    fireEvent.click(screen.getByTestId('login-mode-wechat'));

    expect(await screen.findByTestId('channel-capability-note')).toBeTruthy();
    expect(screen.getByTestId('channel-capability-note').textContent).toBe('需服务端配置微信参数');
    expect(screen.queryByTestId('channel-disabled-notice')).toBeNull();
    expect(screen.getByTestId('login-submit').getAttribute('data-disabled')).toBe('false');
  });

  it('顾客端登录按 redirect 白名单回跳；非法 redirect 被忽略并留在首页', async () => {
    seedPasswordAccount(CUSTOMER_USERNAME, CUSTOMER_PASSWORD, { nickname: '测试顾客' });
    setRouterParams({ redirect: '/pages/customer/profile/index' });
    const { unmount } = renderWithAuth(<CustomerHome />);

    fireEvent.click(await screen.findByTestId('login-entry'));
    fillPasswordForm(CUSTOMER_USERNAME, CUSTOMER_PASSWORD);
    clickLogin();

    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({ url: '/pages/customer/profile/index' });
    });
    expect(redirectTo).toHaveBeenCalledTimes(1);
    unmount();

    clearToken();
    redirectTo.mockClear();
    setRouterParams({ redirect: 'https://evil.example/pages/customer/profile/index' });
    renderWithAuth(<CustomerHome />);
    fireEvent.click(await screen.findByTestId('login-entry'));
    fillPasswordForm(CUSTOMER_USERNAME, CUSTOMER_PASSWORD);
    clickLogin();

    expect(await screen.findByTestId('home-member')).toBeTruthy();
    expect(redirectTo).not.toHaveBeenCalled();
  });

  it('已登录访问带 redirect 的首页直接回跳；login=1 直接展示登录面板', async () => {
    const account = seedPasswordAccount(CUSTOMER_USERNAME, CUSTOMER_PASSWORD, {
      nickname: '测试顾客',
    });
    state.token = `token-${account.user.id}`;
    state.sessions.set(state.token, account.user.id);
    setRouterParams({ redirect: '/pages/customer/profile/index' });

    const { unmount } = renderWithAuth(<CustomerHome />);
    await waitFor(() => {
      expect(redirectTo).toHaveBeenCalledWith({ url: '/pages/customer/profile/index' });
    });
    expect(redirectTo).toHaveBeenCalledTimes(1);
    unmount();

    redirectTo.mockClear();
    state.token = undefined;
    state.sessions.clear();
    setRouterParams({ login: '1' });
    renderWithAuth(<CustomerHome />);
    expect(await screen.findByTestId('login-panel')).toBeTruthy();
    expect(screen.queryByTestId('login-entry')).toBeNull();
  });
});
