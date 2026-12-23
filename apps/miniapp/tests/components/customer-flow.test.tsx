import { describe, expect, it, vi } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { ApiError } from 'api-client';
import CustomerHome from '../../src/pages/customer/home';
import CustomerBooking from '../../src/pages/customer/booking';
import CustomerBookings from '../../src/pages/customer/bookings';
import CustomerReview from '../../src/pages/customer/review';
import CustomerIdeas from '../../src/pages/customer/ideas';
import {
  MOCK_BOOKING,
  MOCK_PAYMENT,
  MOCK_RULE_SNAPSHOT,
  MOCK_SESSION,
  customerMockState,
} from '../mocks/customer-service';
import { seedAccount, seedPasswordAccount, seedSession } from '../mocks/backend';
import { navigateTo, setClipboardData, setRouterParams } from '../mocks/taro';
import * as customerService from '../../src/services/customer';
import type { MerchantTodayResponse } from '../../src/services/customer';
import { clickLogin, fillPasswordForm, renderWithAuth } from './helpers';

function signInCustomer(): void {
  const account = seedAccount({ nickname: '测试顾客', roles: ['customer'] });
  seedSession(account);
}

describe('商户专属主页（T12 组件）', () => {
  it('通过分享卡进入：解析分享卡、上报浏览事件、展示今日场次/规则快照/共创预览；未登录预约引导登录', async () => {
    setRouterParams({ share_token: 'tok_share_1' });
    customerMockState.today.contents = [
      { id: 'ct_1', title: 'TEST_商户动态标题', body: 'TEST_商户动态内容' },
    ];
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-card')).toBeTruthy();
    await waitFor(() => {
      expect(customerService.resolveShareCard).toHaveBeenCalledWith('tok_share_1');
      expect(customerService.fetchMerchantToday).toHaveBeenCalledWith('m_test_1');
    });
    expect(screen.getByTestId('merchant-name').textContent).toBe('TEST_夜宵小馆');
    expect(screen.getByTestId('today-sessions')).toBeTruthy();
    expect(screen.getByTestId('session-card').textContent).toContain('TEST_冬至夜宵场');
    expect(screen.getByTestId('sold-out-notice')).toBeTruthy();
    expect(screen.getAllByTestId('menu-preview-item').length).toBeGreaterThan(0);
    expect(screen.getByTestId('merchant-login-guidance').textContent).toContain('登录后可预约下单');
    expect(screen.getByTestId('merchant-ideas-preview').textContent).toContain('TEST_增加低辣锅底');
    expect(screen.getByTestId('merchant-contents')).toBeTruthy();
    expect(screen.getByTestId('share-card')).toBeTruthy();
    expect(screen.getByTestId('share-link').textContent).toContain('share_token=tok_share_1');

    // 今日场次规则快照与后端字段一致
    const snapshot = screen.getByTestId('home-rule-snapshot');
    expect(snapshot.textContent).toContain(MOCK_RULE_SNAPSHOT.refund_policy_text);
    expect(snapshot.textContent).toContain(MOCK_RULE_SNAPSHOT.missed_policy_text);
    expect(snapshot.textContent).toContain('20%（2000 bp）');
    expect(snapshot.textContent).toContain('规则版本：v1');

    await waitFor(() => {
      expect(customerService.reportShareEvent).toHaveBeenCalledWith(
        expect.objectContaining({
          share_card_token: 'tok_share_1',
          event_type: 'view',
          merchant_id: 'm_test_1',
          session_id: 's_test_1',
        }),
      );
    });

    // 未登录点击预约：回到首页登录面板并保留商户/分享上下文
    fireEvent.click(screen.getByTestId('booking-entry'));
    expect(navigateTo).toHaveBeenCalledWith({
      url: '/pages/customer/home/index?login=1&merchant_id=m_test_1&session_id=s_test_1&share_token=tok_share_1',
    });
  });

  it('分享卡无效：展示提示且不加载商户主页', async () => {
    customerMockState.shareResolve = { valid: false };
    setRouterParams({ share_token: 'tok_expired' });
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('share-card-invalid')).toBeTruthy();
    expect(screen.queryByTestId('merchant-card')).toBeNull();
    expect(customerService.fetchMerchantToday).not.toHaveBeenCalled();
  });

  it('商户上下文未登录：旧门户/角色申请/健康检查卡片均不渲染，账户与登录入口整合进商户主页', async () => {
    setRouterParams({ merchant_id: 'm_test_1' });
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-card')).toBeTruthy();
    expect(screen.getByTestId('merchant-account')).toBeTruthy();
    expect(screen.getByTestId('merchant-login-guidance')).toBeTruthy();
    expect(screen.getByTestId('merchant-login-entry')).toBeTruthy();
    expect(screen.getByTestId('merchant-workbench-login').getAttribute('href')).toBe(
      '/pages/merchant/login/index',
    );
    expect(screen.queryByTestId('home-guest')).toBeNull();
    expect(screen.queryByTestId('login-entry')).toBeNull();
    expect(screen.queryByTestId('home-member')).toBeNull();
    expect(screen.queryByTestId('home-customer-nav')).toBeNull();
    expect(screen.queryByTestId('home-merchant-section')).toBeNull();
    expect(screen.queryByTestId('home-merchant-apply')).toBeNull();
    expect(screen.queryByTestId('home-auth-checking')).toBeNull();
    expect(screen.queryByTestId('home-auth-error')).toBeNull();
    expect(screen.getByTestId('customer-home').textContent).not.toContain('服务连通性');
  });

  it('today 延迟返回时账户卡保持单一挂载：已填写的登录表单不丢失，today 返回后可直接提交登录（I74-186 D6）', async () => {
    const username = 'TEST_delayed_login';
    const password = 'TEST_Delayed#Passw0rd';
    seedPasswordAccount(username, password, { nickname: '延迟登录顾客', roles: ['customer'] });
    let resolveToday: (value: MerchantTodayResponse) => void = () => undefined;
    const pendingToday = new Promise<MerchantTodayResponse>((resolve) => {
      resolveToday = resolve;
    });
    vi.mocked(customerService.fetchMerchantToday).mockImplementationOnce(() => pendingToday);
    setRouterParams({ merchant_id: 'm_test_1', login: '1' });
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-home-loading')).toBeTruthy();
    await waitFor(() => {
      expect(customerService.fetchMerchantToday).toHaveBeenCalledWith('m_test_1');
    });
    expect(await screen.findByTestId('login-panel')).toBeTruthy();
    const accountCard = screen.getByTestId('merchant-account');
    fillPasswordForm(username, password);
    const usernameInput = screen.getByLabelText('账号') as HTMLInputElement;
    expect(usernameInput.value).toBe(username);
    expect((screen.getByLabelText('密码') as HTMLInputElement).value).toBe(password);

    resolveToday(customerMockState.today as unknown as MerchantTodayResponse);
    expect(await screen.findByTestId('merchant-card')).toBeTruthy();
    // 同一 DOM 节点且输入值保留：today 返回引发重渲染但未重挂载账户卡/登录面板
    expect(screen.getByTestId('merchant-account')).toBe(accountCard);
    expect(screen.getByLabelText('账号')).toBe(usernameInput);
    expect(usernameInput.value).toBe(username);
    expect((screen.getByLabelText('密码') as HTMLInputElement).value).toBe(password);

    clickLogin();
    expect(await screen.findByTestId('merchant-account-links')).toBeTruthy();
    expect(screen.queryByTestId('merchant-login-panel')).toBeNull();
    expect(screen.queryByTestId('merchant-login-guidance')).toBeNull();
    expect(screen.getByTestId('merchant-card')).toBeTruthy();
  });

  it('商户上下文已登录：账户卡整合订单/共创/个人中心入口，无商户角色不展示工作台入口与申请提示', async () => {
    signInCustomer();
    setRouterParams({ merchant_id: 'm_test_1' });
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-account')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByTestId('merchant-account-bookings').getAttribute('href')).toBe(
        '/pages/customer/bookings/index',
      );
      expect(screen.getByTestId('merchant-account-profile').getAttribute('href')).toBe(
        '/pages/customer/profile/index',
      );
    });
    expect(screen.getByTestId('merchant-account-ideas')).toBeTruthy();
    expect(screen.queryByTestId('merchant-account-workbench')).toBeNull();
    expect(screen.queryByTestId('home-merchant-section')).toBeNull();
    expect(screen.queryByTestId('home-customer-nav')).toBeNull();
    expect(screen.queryByTestId('home-member')).toBeNull();
    expect(screen.queryByTestId('home-merchant-apply')).toBeNull();
    expect(screen.getByTestId('customer-home').textContent).not.toContain('服务连通性');
    expect(screen.getByTestId('customer-home').textContent).not.toContain('申请入驻');
  });

  it('商户上下文已登录且具备商户角色：账户卡提供工作台入口，保留商户主页与预约/共创能力', async () => {
    const account = seedAccount({
      nickname: '测试商户老板',
      roles: ['customer', 'merchant_owner'],
      merchant_context: { merchant_id: 'm_test_1', merchant_name: 'TEST_夜宵小馆', role: 'merchant_owner' },
    });
    seedSession(account);
    setRouterParams({ merchant_id: 'm_test_1' });
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-card')).toBeTruthy();
    await waitFor(() => {
      expect(screen.getByTestId('merchant-account-workbench').getAttribute('href')).toBe(
        '/pages/merchant/dashboard/index',
      );
    });
    expect(screen.getByTestId('merchant-account-bookings')).toBeTruthy();
    expect(screen.getByTestId('merchant-account-ideas')).toBeTruthy();
    expect(screen.getByTestId('merchant-account-profile')).toBeTruthy();
    expect(screen.queryByTestId('merchant-login-guidance')).toBeNull();
    expect(screen.queryByTestId('home-merchant-section')).toBeNull();
    expect(screen.queryByTestId('home-customer-nav')).toBeNull();
  });

  it('已登录：关注/取消关注、生成分享链接并上报分享事件、进入预约页与共创页', async () => {
    signInCustomer();
    setRouterParams({ share_token: 'tok_share_2' });
    renderWithAuth(<CustomerHome />);

    expect(await screen.findByTestId('merchant-card')).toBeTruthy();
    expect(await screen.findByTestId('follow-button')).toBeTruthy();

    fireEvent.click(screen.getByTestId('follow-button'));
    expect(await screen.findByTestId('merchant-action-success')).toBeTruthy();
    expect(customerService.followMerchant).toHaveBeenCalledWith('m_test_1');
    expect(screen.getByTestId('merchant-action-success').textContent).toContain('已关注商户');

    fireEvent.click(screen.getByTestId('follow-button'));
    await waitFor(() => {
      expect(customerService.unfollowMerchant).toHaveBeenCalledWith('m_test_1');
    });
    expect(await screen.findByTestId('merchant-action-success')).toBeTruthy();
    expect(screen.getByTestId('merchant-action-success').textContent).toContain('已取消关注商户');

    fireEvent.click(screen.getByTestId('share-action'));
    await waitFor(() => {
      expect(setClipboardData).toHaveBeenCalledWith({
        data: expect.stringContaining('share_token=tok_share_2'),
      });
      expect(customerService.reportShareEvent).toHaveBeenCalledWith(
        expect.objectContaining({
          share_card_token: 'tok_share_2',
          event_type: 'share',
          merchant_id: 'm_test_1',
        }),
      );
    });
    expect((await screen.findByTestId('share-status')).textContent).toContain('分享链接已准备');

    navigateTo.mockClear();
    fireEvent.click(screen.getByTestId('booking-entry'));
    expect(navigateTo).toHaveBeenCalledWith({
      url: '/pages/customer/booking/index?merchant_id=m_test_1&session_id=s_test_1&share_token=tok_share_2',
    });

    navigateTo.mockClear();
    fireEvent.click(screen.getByTestId('ideas-entry'));
    expect(navigateTo).toHaveBeenCalledWith({ url: '/pages/customer/ideas/index?merchant_id=m_test_1' });
  });

  it('FEATURE_DISABLED / WHITELIST_REQUIRED 错误提示映射到稳定 testid', async () => {
    setRouterParams({ merchant_id: 'm_test_1' });
    vi.mocked(customerService.fetchMerchantToday).mockRejectedValueOnce(
      new ApiError({ code: 'FEATURE_DISABLED', status: 403, message: 'raw' }),
    );
    const first = renderWithAuth(<CustomerHome />);
    expect(await screen.findByTestId('feature-disabled-notice')).toBeTruthy();
    expect(screen.getByTestId('feature-disabled-notice').textContent).toContain('当前功能暂未开放');
    first.unmount();

    vi.mocked(customerService.fetchMerchantToday).mockRejectedValueOnce(
      new ApiError({ code: 'WHITELIST_REQUIRED', status: 403, message: 'raw' }),
    );
    renderWithAuth(<CustomerHome />);
    expect(await screen.findByTestId('whitelist-required-notice')).toBeTruthy();
    expect(screen.getByTestId('whitelist-required-notice').textContent).toContain('邀请制试点');
  });
});

describe('预约与规则确认（T12 组件）', () => {
  function setupBooking(): void {
    signInCustomer();
    setRouterParams({ merchant_id: 'm_test_1', session_id: 's_test_1' });
  }

  async function fillValidSelection(): Promise<void> {
    expect(await screen.findByTestId('booking-session-info')).toBeTruthy();
    // 选择可用时段（full 时段不可选）
    const slotOptions = await screen.findAllByTestId('slot-option');
    const activeSlot = slotOptions.find((node) => node.getAttribute('data-disabled') === 'false');
    expect(activeSlot).toBeTruthy();
    fireEvent.click(activeSlot!);

    // 售罄菜品不可添加
    expect(screen.getByTestId('dish-sold-out')).toBeTruthy();
    fireEvent.click(screen.getAllByTestId('dish-add')[0]!);
    expect(screen.getAllByTestId('dish-qty-value')[0]!.textContent).toBe('1');

    fireEvent.change(screen.getByTestId('contact-name-input'), { target: { value: '张三' } });
    fireEvent.change(screen.getByTestId('contact-phone-input'), { target: { value: '13800000000' } });
    fireEvent.change(screen.getByTestId('remark-input'), { target: { value: '少辣' } });
  }

  it('全链路：选时段/人数/菜品 → 规则确认页展示 rule_snapshot 全部字段与抵扣说明 → Mock 支付 → 预订成功', async () => {
    setupBooking();
    renderWithAuth(<CustomerBooking />);

    await fillValidSelection();
    expect(screen.getByTestId('selection-total').textContent).toContain('88.00 元');

    // 满时段禁用且不可选中
    const fullSlot = screen
      .getAllByTestId('slot-option')
      .find((node) => node.getAttribute('data-slot-status') === 'full');
    expect(fullSlot?.getAttribute('data-disabled')).toBe('true');
    expect(screen.getByTestId('slot-full-hint')).toBeTruthy();
    fireEvent.click(fullSlot!);

    fireEvent.click(screen.getByTestId('booking-next'));
    expect(await screen.findByTestId('booking-rules-step')).toBeTruthy();

    // 规则确认页：金额试算与 rule_snapshot 文本完全一致
    expect(screen.getByTestId('booking-items-amount').textContent).toContain('88.00 元');
    expect(screen.getByTestId('booking-deposit-amount').textContent).toContain('17.60 元');
    expect(screen.getByTestId('booking-balance-amount').textContent).toContain('70.40 元');
    const ruleCard = screen.getByTestId('rule-snapshot');
    expect(ruleCard.textContent).toContain(MOCK_RULE_SNAPSHOT.refund_policy_text);
    expect(ruleCard.textContent).toContain(MOCK_RULE_SNAPSHOT.missed_policy_text);
    expect(within(ruleCard).getByTestId('rule-deposit-ratio').textContent).toContain('20%（2000 bp）');
    expect(within(ruleCard).getByTestId('rule-cancel-cutoff').textContent).toContain('不设开席前取消截止时间');
    expect(within(ruleCard).getByTestId('rule-version').textContent).toBe('规则版本：v1');
    expect(within(ruleCard).getByTestId('rule-deduction-note').textContent).toContain('抵扣');
    expect(within(ruleCard).getByTestId('rule-refund-policy').textContent).toContain(
      MOCK_RULE_SNAPSHOT.refund_policy_text,
    );
    expect(within(ruleCard).getByTestId('rule-missed-policy').textContent).toContain(
      MOCK_RULE_SNAPSHOT.missed_policy_text,
    );

    fireEvent.click(screen.getByTestId('booking-submit'));
    expect(await screen.findByTestId('payment-step')).toBeTruthy();

    expect(customerService.createBooking).toHaveBeenCalledTimes(1);
    const [body, key] = vi.mocked(customerService.createBooking).mock.calls[0]!;
    expect(key).toBeTruthy();
    expect(body).toMatchObject({
      session_id: 's_test_1',
      slot_id: 'slot_1',
      party_size: 2,
      contact_name: '张三',
      contact_phone: '13800000000',
      remark: '少辣',
      items: [{ session_menu_item_id: 'mi_1', qty: 1 }],
      idempotency_key: key,
    });

    expect(screen.getByTestId('payment-provider').textContent).toContain('Mock 支付');
    expect(screen.getByTestId('payment-amount').textContent).toContain('17.60 元');

    fireEvent.click(screen.getByTestId('mock-pay-confirm'));
    expect(await screen.findByTestId('booking-success')).toBeTruthy();
    expect(customerService.mockConfirmPayment).toHaveBeenCalledWith('pay_test_1');
    expect(screen.getByText('预订成功')).toBeTruthy();
    expect(screen.getByTestId('booking-paid-hint').textContent).toContain('核销码');
    // 支付成功立即提供核销码（paid 待接单亦可出示，绝不伪造二维码）
    expect(await screen.findByTestId('booking-redeem-code')).toBeTruthy();
    expect(customerService.fetchRedeemToken).toHaveBeenCalledWith('b_test_1');
    const qr = screen.getByTestId('booking-redeem-qr');
    expect(qr.getAttribute('data-qr-value')).toContain('dfredeem://rdm_test_token_123');
    expect(screen.getByTestId('booking-redeem-qr-image')).toBeTruthy();
    expect(screen.getByTestId('booking-redeem-countdown')).toBeTruthy();
    // 成功页仍展示订单 rule_snapshot
    expect(screen.getByTestId('booking-order-rule-snapshot').textContent).toContain(
      MOCK_RULE_SNAPSHOT.refund_policy_text,
    );

    fireEvent.click(screen.getByTestId('view-order-detail'));
    expect(navigateTo).toHaveBeenCalledWith({
      url: '/pages/customer/bookings/index?booking_id=b_test_1',
    });
  });

  it('选品校验：未选时段/菜品/联系方式时阻止进入规则确认页', async () => {
    setupBooking();
    renderWithAuth(<CustomerBooking />);
    expect(await screen.findByTestId('booking-session-info')).toBeTruthy();

    fireEvent.click(screen.getByTestId('booking-next'));
    expect(await screen.findByTestId('field-error-slot_id')).toBeTruthy();
    expect(screen.getByTestId('field-error-items')).toBeTruthy();
    expect(screen.getByTestId('field-error-contact_name')).toBeTruthy();
    expect(screen.getByTestId('field-error-contact_phone')).toBeTruthy();
    expect(screen.queryByTestId('booking-rules-step')).toBeNull();
    expect(customerService.createBooking).not.toHaveBeenCalled();

    // 售罄菜品无添加按钮
    expect(screen.getAllByTestId('dish-item')).toHaveLength(2);
    expect(screen.getAllByTestId('dish-add')).toHaveLength(1);
  });

  it.each([
    ['STOCK_INSUFFICIENT', 'stock-insufficient-notice', '库存不足'],
    ['SLOT_FULL', 'slot-full-notice', '该时段已满'],
    ['BOOKING_EXPIRED', 'booking-expired-notice', '订单已超时关闭'],
    ['FEATURE_DISABLED', 'feature-disabled-notice', '当前功能暂未开放'],
    ['WHITELIST_REQUIRED', 'whitelist-required-notice', '邀请制试点'],
  ])('提交订单错误 %s 展示固定提示 %s 并可返回修改选择', async (code, testId, message) => {
    setupBooking();
    vi.mocked(customerService.createBooking).mockRejectedValueOnce(
      new ApiError({ code, status: code === 'BOOKING_EXPIRED' ? 410 : 409, message: '服务端原始文案' }),
    );
    renderWithAuth(<CustomerBooking />);

    await fillValidSelection();
    fireEvent.click(screen.getByTestId('booking-next'));
    await screen.findByTestId('booking-rules-step');
    fireEvent.click(screen.getByTestId('booking-submit'));

    const notice = await screen.findByTestId(testId);
    expect(notice.textContent).toContain(message);
    expect(notice.textContent).toContain(`错误码：${code}`);
    expect(screen.getByTestId('booking-back-from-error')).toBeTruthy();

    // STOCK/SLOT/BOOKING_EXPIRED 会刷新场次详情，回到选择步骤后可重新提交
    fireEvent.click(screen.getByTestId('booking-back-from-error'));
    expect(await screen.findByTestId('booking-slots')).toBeTruthy();
  });

  it('支付超时：Mock 支付返回 expired 时展示 BOOKING_EXPIRED 提示；重复提交具幂等保护', async () => {
    setupBooking();
    renderWithAuth(<CustomerBooking />);

    await fillValidSelection();
    fireEvent.click(screen.getByTestId('booking-next'));
    await screen.findByTestId('booking-rules-step');

    fireEvent.click(screen.getByTestId('booking-submit'));
    expect(await screen.findByTestId('payment-step')).toBeTruthy();
    expect(customerService.createBooking).toHaveBeenCalledTimes(1);

    vi.mocked(customerService.mockConfirmPayment).mockResolvedValueOnce({
      ...MOCK_PAYMENT,
      status: 'expired',
    } as never);
    vi.mocked(customerService.waitForPaymentStatus).mockResolvedValueOnce({
      ...MOCK_PAYMENT,
      status: 'expired',
    } as never);
    fireEvent.click(screen.getByTestId('mock-pay-confirm'));
    expect(await screen.findByTestId('booking-expired-notice')).toBeTruthy();
    expect(screen.getByTestId('booking-expired-notice').textContent).toContain('订单已超时关闭，请重新下单');
  });

  it('支付接口返回待支付时轮询查询；网络异常可刷新重试；Mock 支付幂等', async () => {
    setupBooking();
    renderWithAuth(<CustomerBooking />);
    await fillValidSelection();
    fireEvent.click(screen.getByTestId('booking-next'));
    await screen.findByTestId('booking-rules-step');
    fireEvent.click(screen.getByTestId('booking-submit'));
    expect(await screen.findByTestId('payment-step')).toBeTruthy();

    vi.mocked(customerService.mockConfirmPayment).mockResolvedValueOnce({
      ...MOCK_PAYMENT,
      status: 'pending',
    } as never);
    vi.mocked(customerService.waitForPaymentStatus).mockResolvedValueOnce({
      ...MOCK_PAYMENT,
      status: 'pending',
    } as never);
    fireEvent.click(screen.getByTestId('mock-pay-confirm'));
    expect(await screen.findByTestId('payment-hint')).toBeTruthy();
    expect(customerService.waitForPaymentStatus).toHaveBeenCalledWith('pay_test_1', {
      attempts: 3,
      intervalMs: 100,
    });

    // 手动刷新支付状态后成功
    vi.mocked(customerService.waitForPaymentStatus).mockResolvedValueOnce({
      ...MOCK_PAYMENT,
      status: 'paid',
    } as never);
    fireEvent.click(screen.getByTestId('refresh-payment'));
    expect(await screen.findByTestId('booking-success')).toBeTruthy();
  });

  it('订单详情展示的 rule_snapshot 与规则确认页一致', async () => {
    setupBooking();
    const bookingView = renderWithAuth(<CustomerBooking />);
    await fillValidSelection();
    fireEvent.click(screen.getByTestId('booking-next'));
    await screen.findByTestId('booking-rules-step');
    const confirmText = screen.getByTestId('rule-snapshot').textContent;
    bookingView.unmount();

    setRouterParams({ booking_id: 'b_test_1' });
    renderWithAuth(<CustomerBookings />);
    expect(await screen.findByTestId('booking-detail')).toBeTruthy();
    const orderCard = screen.getByTestId('order-rule-snapshot');
    const orderText = orderCard.textContent ?? '';
    for (const value of [
      MOCK_RULE_SNAPSHOT.refund_policy_text,
      MOCK_RULE_SNAPSHOT.missed_policy_text,
      '规则版本：v1',
      '20%（2000 bp）',
      '不设开席前取消截止时间',
    ]) {
      expect(confirmText).toContain(value);
      expect(orderText).toContain(value);
    }
    expect(within(orderCard).getByTestId('rule-deduction-note').textContent).toContain('抵扣');
  });
});

describe('订单列表与详情（T12 组件）', () => {
  function renderDetail(): void {
    signInCustomer();
    setRouterParams({ booking_id: 'b_test_1' });
  }

  it('订单列表：展示状态与金额；点击进入详情', async () => {
    signInCustomer();
    renderWithAuth(<CustomerBookings />);

    const item = await screen.findByTestId('booking-item');
    expect(item.textContent).toContain('BK202612220001');
    expect(screen.getByTestId('booking-item-status').textContent).toBe('待支付');
    expect(item.textContent).toContain('88.00 元');

    fireEvent.click(item);
    expect(await screen.findByTestId('booking-detail')).toBeTruthy();
    expect(screen.getByTestId('booking-status').textContent).toBe('待支付');
    expect(screen.getByTestId('order-rule-snapshot')).toBeTruthy();
  });

  it('订单列表为空时展示空态', async () => {
    signInCustomer();
    customerMockState.bookings = [];
    renderWithAuth(<CustomerBookings />);
    expect(await screen.findByTestId('bookings-empty')).toBeTruthy();
  });

  it('已确认订单可生成核销码并展示二维码内容；已核销后不再展示生成按钮', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'confirmed' };
    renderWithAuth(<CustomerBookings />);

    expect(await screen.findByTestId('booking-detail')).toBeTruthy();
    expect(screen.getByTestId('booking-status').textContent).toBe('已确认');
    expect(screen.getByTestId('booking-session-address').textContent).toContain('TEST_上海市测试路 1 号');
    expect(screen.getByTestId('booking-items-amount').textContent).toContain('88.00 元');
    expect(screen.getByTestId('booking-deposit-amount').textContent).toContain('17.60 元');
    expect(screen.getByTestId('booking-balance-amount').textContent).toContain('70.40 元');

    fireEvent.click(screen.getByTestId('redeem-code-button'));
    expect(await screen.findByTestId('redeem-code')).toBeTruthy();
    expect(screen.getByTestId('redeem-qr').getAttribute('data-qr-value')).toContain('dfredeem://rdm_test_token_123');
    expect(screen.queryByTestId('redeem-token')).toBeNull();
    expect(screen.queryByTestId('redeem-qr-payload')).toBeNull();
    expect(screen.getByTestId('redeem-code').textContent).not.toContain('rdm_test_token_123');
    expect(screen.getByTestId('redeem-code-backup-hint').textContent).toContain('订单号');
    expect(customerService.fetchRedeemToken).toHaveBeenCalledWith('b_test_1');
  });

  it('核销码已使用（410 GONE）映射为 ALREADY_REDEEMED 提示', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'confirmed' };
    vi.mocked(customerService.fetchRedeemToken).mockRejectedValueOnce(
      new ApiError({ code: 'GONE', status: 410, message: '核销码已失效' }),
    );
    renderWithAuth(<CustomerBookings />);

    await screen.findByTestId('booking-detail');
    fireEvent.click(screen.getByTestId('redeem-code-button'));
    const notice = await screen.findByTestId('customer-error-notice');
    expect(notice.textContent).toContain('该订单已核销，请勿重复核销');
    expect(notice.textContent).toContain('错误码：ALREADY_REDEEMED');
  });

  it('地点变更通知：展示变更后地址/时间，可确认知悉后关闭通知', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'paid' };
    customerMockState.bookingDetail.change_acknowledgement_required = true;
    customerMockState.session = { ...MOCK_SESSION, address: 'TEST_上海市新地址 2 号' };
    renderWithAuth(<CustomerBookings />);

    expect(await screen.findByTestId('change-notice')).toBeTruthy();
    expect(screen.getByTestId('change-notice-address').textContent).toContain('TEST_上海市新地址 2 号');
    expect(screen.getByTestId('change-notice-time').textContent).toContain('2026-12-22 19:00');
    expect(screen.getByTestId('change-notice').textContent).toContain('确认知悉');
    expect(screen.getByTestId('change-notice').textContent).toContain('申请退款');

    // 后端确认后清除待确认标记
    customerMockState.bookingDetail = {
      ...customerMockState.bookingDetail,
      change_acknowledgement_required: false,
    };
    fireEvent.click(screen.getByTestId('acknowledge-change'));
    expect(await screen.findByTestId('booking-action-success')).toBeTruthy();
    expect(screen.getByTestId('booking-action-success').textContent).toContain('已确认知悉变更');
    expect(customerService.acknowledgeBookingChange).toHaveBeenCalledWith('b_test_1');
    await waitFor(() => {
      expect(screen.queryByTestId('change-notice')).toBeNull();
    });
  });

  it('地点变更通知：点击申请退款提交幂等退款申请并刷新退款记录', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'paid' };
    customerMockState.bookingDetail.change_acknowledgement_required = true;
    const original = customerMockState.bookingDetail;
    vi.mocked(customerService.requestBookingRefund).mockImplementationOnce(async (id: string) => {
      customerMockState.bookingDetail = {
        ...original,
        booking: { ...MOCK_BOOKING, status: 'refund_pending' },
        refunds: [
          {
            id: 'rf_test_1',
            booking_id: id,
            payment_id: 'pay_test_1',
            amount_fen: 1760,
            status: 'pending',
            reason: '顾客因地点/时间变更申请退款',
          },
        ],
      };
      return {
        refund: {
          id: 'rf_test_1',
          booking_id: id,
          payment_id: 'pay_test_1',
          amount_fen: 1760,
          status: 'pending',
          reason: '顾客因地点/时间变更申请退款',
        },
        booking: { ...MOCK_BOOKING, id, status: 'refund_pending' },
      } as never;
    });

    renderWithAuth(<CustomerBookings />);
    await screen.findByTestId('change-notice');
    fireEvent.click(screen.getByTestId('request-refund'));

    await waitFor(() => {
      expect(customerService.requestBookingRefund).toHaveBeenCalledWith(
        'b_test_1',
        { reason: '顾客因地点/时间变更申请退款' },
        expect.stringContaining('refund-'),
      );
    });
    expect((await screen.findByTestId('booking-action-success')).textContent).toContain('退款申请已提交');
    expect(screen.getByTestId('booking-action-success').textContent).toContain('17.60 元');
    expect(await screen.findByTestId('refund-item')).toBeTruthy();
    expect(screen.getByTestId('refund-item').textContent).toContain('顾客因地点/时间变更申请退款');
    expect(screen.getByTestId('refund-pending-hint')).toBeTruthy();
    expect(screen.getByTestId('change-refund-processing-hint')).toBeTruthy();
  });

  it('地点变更已由后端自动发起退款：申请退款返回 409 时刷新详情并提示无需重复申请', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'paid' };
    customerMockState.bookingDetail.change_acknowledgement_required = true;
    vi.mocked(customerService.requestBookingRefund).mockRejectedValueOnce(
      new ApiError({ code: 'INVALID_STATE_TRANSITION', status: 409, message: '当前状态不允许发起退款' }),
    );
    renderWithAuth(<CustomerBookings />);
    await screen.findByTestId('change-notice');

    customerMockState.bookingDetail = {
      ...customerMockState.bookingDetail,
      booking: { ...MOCK_BOOKING, status: 'refund_pending' },
      refunds: [
        {
          id: 'rf_auto_1',
          booking_id: 'b_test_1',
          payment_id: 'pay_test_1',
          amount_fen: 1760,
          status: 'pending',
          reason: '商户变更地点自动退款',
        },
      ],
    };
    fireEvent.click(screen.getByTestId('request-refund'));

    const info = await screen.findByTestId('booking-action-info');
    expect(info.textContent).toContain('订单已进入退款处理中，无需重复申请');
    expect(await screen.findByTestId('change-refund-processing-hint')).toBeTruthy();
    expect(screen.getByTestId('refund-item').textContent).toContain('退款处理中');
    expect(screen.getByTestId('refund-pending-hint')).toBeTruthy();
  });

  it('取消订单：填写原因确认后调用取消接口并展示退款提示', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'paid' };
    vi.mocked(customerService.cancelBooking).mockResolvedValueOnce({
      booking: { ...MOCK_BOOKING, status: 'cancelled' },
      refund: {
        id: 'rf_cancel_1',
        booking_id: 'b_test_1',
        payment_id: 'pay_test_1',
        amount_fen: 1760,
        status: 'pending',
        reason: '临时有事',
      },
    } as never);
    renderWithAuth(<CustomerBookings />);
    await screen.findByTestId('booking-detail');

    fireEvent.click(screen.getByTestId('open-cancel-panel'));
    expect(await screen.findByTestId('cancel-panel')).toBeTruthy();
    fireEvent.change(screen.getByTestId('cancel-reason-input'), { target: { value: '临时有事' } });
    fireEvent.click(screen.getByTestId('cancel-booking-confirm'));

    expect(await screen.findByTestId('booking-action-success')).toBeTruthy();
    expect(customerService.cancelBooking).toHaveBeenCalledWith('b_test_1', '临时有事');
    expect(screen.getByTestId('booking-action-success').textContent).toContain('订单已取消');
    expect(screen.getByTestId('booking-action-success').textContent).toContain('17.60 元');
  });

  it('已支付待接单提示与取消入口；paid 亦可立即出示核销码', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'paid' };
    renderWithAuth(<CustomerBookings />);
    const hint = await screen.findByTestId('paid-wait-confirm-hint');
    expect(hint.textContent).toContain('待商户接单');
    expect(hint.textContent).toContain('核销码');
    expect(screen.getByTestId('open-cancel-panel')).toBeTruthy();
    const button = screen.getByTestId('redeem-code-button');
    expect(button.textContent).toContain('出示核销码');

    fireEvent.click(button);
    expect(await screen.findByTestId('redeem-code')).toBeTruthy();
    expect(customerService.fetchRedeemToken).toHaveBeenCalledWith('b_test_1');
    expect(screen.getByTestId('redeem-qr').getAttribute('data-qr-value')).toContain('dfredeem://rdm_test_token_123');
    expect(screen.queryByTestId('redeem-token')).toBeNull();
    expect(screen.queryByTestId('redeem-qr-payload')).toBeNull();
    expect(screen.getByTestId('redeem-code').textContent).not.toContain('rdm_test_token_123');
    expect(screen.getByTestId('redeem-code-backup-hint').textContent).toContain('订单号');

    fireEvent.click(screen.getByTestId('open-fullscreen-redeem'));
    expect(await screen.findByTestId('redeem-fullscreen')).toBeTruthy();
    expect(screen.getByTestId('fullscreen-redeem-qr')).toBeTruthy();
    expect(screen.getByTestId('fullscreen-order-no').textContent).toBe('BK202612220001');
    fireEvent.click(screen.getByTestId('close-fullscreen-redeem'));
    await waitFor(() => expect(screen.queryByTestId('redeem-fullscreen')).toBeNull());
  });

  it('已核销订单展示核销信息与评价入口，不展示取消按钮', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'redeemed' };
    customerMockState.bookingDetail.redemption = {
      id: 'rd_1',
      booking_id: 'b_test_1',
      code: 'rdm_test_token_123',
      redeemed_at: '2026-12-22T12:00:00Z',
    };
    renderWithAuth(<CustomerBookings />);
    expect(await screen.findByTestId('go-review')).toBeTruthy();
    expect(screen.getByTestId('redemption-info')).toBeTruthy();
    expect(screen.queryByTestId('open-cancel-panel')).toBeNull();
    fireEvent.click(screen.getByTestId('go-review'));
    expect(navigateTo).toHaveBeenCalledWith({ url: '/pages/customer/review/index?booking_id=b_test_1' });
  });

  it('待支付订单展示支付截止提示', async () => {
    renderDetail();
    customerMockState.bookingDetail.booking = {
      ...MOCK_BOOKING,
      status: 'pending_payment',
      expires_at: '2026-12-22T08:15:00Z',
    } as never;
    renderWithAuth(<CustomerBookings />);
    expect(await screen.findByTestId('pending-payment-hint')).toBeTruthy();
    expect(screen.getByTestId('pending-payment-hint').textContent).toContain('2026-12-22 16:15');
  });
});

describe('订单评价（T12 组件）', () => {
  function renderReview(): void {
    signInCustomer();
    setRouterParams({ booking_id: 'b_test_1' });
  }

  it('未核销订单不可评价', async () => {
    renderReview();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'confirmed' };
    renderWithAuth(<CustomerReview />);

    expect(await screen.findByTestId('review-not-eligible')).toBeTruthy();
    expect(screen.getByTestId('review-not-eligible').textContent).toContain('仅已核销订单可评价');
    expect(screen.queryByTestId('review-form')).toBeNull();
  });

  it('已核销订单：评分校验、提交成功并展示评价内容', async () => {
    renderReview();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'redeemed' };
    renderWithAuth(<CustomerReview />);

    expect(await screen.findByTestId('review-form')).toBeTruthy();
    fireEvent.click(screen.getByTestId('review-submit'));
    expect(await screen.findByTestId('field-error-rating')).toBeTruthy();
    expect(customerService.submitBookingReview).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTestId('rating-4'));
    fireEvent.change(screen.getByTestId('review-content-input'), { target: { value: '菜品新鲜，体验不错' } });
    fireEvent.change(screen.getByTestId('review-images-input'), {
      target: { value: 'https://img.example.com/1.png\nhttps://img.example.com/2.png' },
    });
    fireEvent.click(screen.getByTestId('review-submit'));

    expect(await screen.findByTestId('review-success')).toBeTruthy();
    expect(customerService.submitBookingReview).toHaveBeenCalledWith('b_test_1', {
      rating: 4,
      content: '菜品新鲜，体验不错',
      images: ['https://img.example.com/1.png', 'https://img.example.com/2.png'],
    });
    expect(screen.getByTestId('review-submitted-notice').textContent).toContain('评价提交成功');
    expect(screen.getByTestId('review-content-display').textContent).toContain('菜品新鲜，体验不错');
    expect(screen.queryByTestId('review-form')).toBeNull();
  });

  it('图片地址校验：非 http/https 与超过 9 张时阻止提交', async () => {
    renderReview();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'redeemed' };
    renderWithAuth(<CustomerReview />);
    await screen.findByTestId('review-form');

    fireEvent.click(screen.getByTestId('rating-5'));
    fireEvent.change(screen.getByTestId('review-images-input'), { target: { value: 'ftp://bad.example.com/a.png' } });
    fireEvent.click(screen.getByTestId('review-submit'));
    expect((await screen.findByTestId('field-error-images')).textContent).toContain('http:// 或 https://');
    expect(customerService.submitBookingReview).not.toHaveBeenCalled();

    const ten = Array.from({ length: 10 }, (_, i) => `https://img.example.com/${i}.png`).join('\n');
    fireEvent.change(screen.getByTestId('review-images-input'), { target: { value: ten } });
    fireEvent.click(screen.getByTestId('review-submit'));
    expect((await screen.findByTestId('field-error-images')).textContent).toContain('不能超过 9 张');
    expect(customerService.submitBookingReview).not.toHaveBeenCalled();
  });

  it('重复评价（DUPLICATE_REVIEW）展示提示并刷新订单已有评价', async () => {
    renderReview();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'redeemed' };
    vi.mocked(customerService.submitBookingReview).mockRejectedValueOnce(
      new ApiError({ code: 'DUPLICATE_REVIEW', status: 409, message: '该订单已评价' }),
    );
    renderWithAuth(<CustomerReview />);
    await screen.findByTestId('review-form');

    fireEvent.click(screen.getByTestId('rating-5'));
    // 提交前模拟后端已有评价，重复提交后组件刷新订单详情即可取回已有评价
    customerMockState.bookingDetail.review = {
      id: 'rev_existing',
      booking_id: 'b_test_1',
      rating: 5,
      content: '已有评价',
      images: [],
      status: 'published',
    };
    fireEvent.click(screen.getByTestId('review-submit'));
    const notice = await screen.findByTestId('customer-error-notice');
    expect(notice.textContent).toContain('该订单已评价，不能重复评价');

    expect(await screen.findByTestId('review-exists')).toBeTruthy();
    expect(screen.getByTestId('review-content-display').textContent).toContain('已有评价');
  });

  it('已有评价订单直接展示评价成功态；缺少 booking_id 展示错误', async () => {
    renderReview();
    customerMockState.bookingDetail.booking = { ...MOCK_BOOKING, status: 'redeemed' };
    customerMockState.bookingDetail.review = {
      id: 'rev_1',
      booking_id: 'b_test_1',
      rating: 5,
      content: '很好',
      images: [],
      status: 'published',
    };
    const first = renderWithAuth(<CustomerReview />);
    expect(await screen.findByTestId('review-success')).toBeTruthy();
    expect(screen.getByTestId('review-rating-display').textContent).toBe('评分：5 星');
    first.unmount();

    setRouterParams({});
    renderWithAuth(<CustomerReview />);
    expect(await screen.findByTestId('customer-error-notice')).toBeTruthy();
    expect(screen.getByText(/缺少订单信息/)).toBeTruthy();
  });
});

describe('共创提议（T12 组件）', () => {
  function renderIdeas(): void {
    signInCustomer();
    setRouterParams({ merchant_id: 'm_test_1' });
  }

  it('未登录可浏览并引导登录（保留商户参数）', async () => {
    setRouterParams({ merchant_id: 'm_test_1' });
    renderWithAuth(<CustomerIdeas />);

    expect(await screen.findByTestId('idea-item')).toBeTruthy();
    expect(screen.getByTestId('ideas-login-guidance')).toBeTruthy();
    fireEvent.click(screen.getByTestId('ideas-login-entry'));
    expect(navigateTo).toHaveBeenCalledWith({
      url: '/pages/customer/home/index?login=1&merchant_id=m_test_1',
    });
    expect(screen.getByTestId('idea-item').textContent).toContain('TEST_增加低辣锅底');
    expect(screen.getByTestId('idea-status').textContent).toBe('投票中');
    expect(screen.getByTestId('idea-progress').textContent).toContain('已上架');
  });

  it('投票/取消投票、提交评论并展示我的评论', async () => {
    renderIdeas();
    renderWithAuth(<CustomerIdeas />);
    expect(await screen.findByTestId('idea-item')).toBeTruthy();
    expect(screen.getByTestId('idea-counts').textContent).toContain('票数：3；评论：1');

    fireEvent.click(screen.getByTestId('idea-vote'));
    await waitFor(() => {
      expect(customerService.voteIdea).toHaveBeenCalledWith('idea_test_1');
    });
    expect(await screen.findByTestId('idea-action-success')).toBeTruthy();
    expect(screen.getByTestId('idea-action-success').textContent).toContain('投票成功');
    expect(screen.getByTestId('idea-counts').textContent).toContain('票数：4');
    expect(screen.getByTestId('idea-vote').textContent).toContain('已投票');

    fireEvent.click(screen.getByTestId('idea-vote'));
    await waitFor(() => {
      expect(customerService.unvoteIdea).toHaveBeenCalledWith('idea_test_1');
    });
    expect(await screen.findByTestId('idea-action-success')).toBeTruthy();
    expect(screen.getByTestId('idea-action-success').textContent).toContain('已取消投票');
    expect(screen.getByTestId('idea-counts').textContent).toContain('票数：3');

    fireEvent.click(screen.getByTestId('idea-comments-toggle'));
    expect(await screen.findByTestId('idea-comment-panel')).toBeTruthy();
    fireEvent.change(screen.getByTestId('idea-comment-input'), { target: { value: '支持这个提议' } });
    fireEvent.click(screen.getByTestId('idea-comment-submit'));
    expect(await screen.findByTestId('idea-my-comments')).toBeTruthy();
    expect(customerService.commentIdea).toHaveBeenCalledWith('idea_test_1', { content: '支持这个提议' });
    expect(screen.getByTestId('idea-my-comment').textContent).toContain('支持这个提议');
    expect(screen.getByTestId('idea-counts').textContent).toContain('评论：2');
  });

  it('提交新提议：必填校验、成功后置顶展示', async () => {
    renderIdeas();
    renderWithAuth(<CustomerIdeas />);
    await screen.findByTestId('idea-item');

    fireEvent.click(screen.getByTestId('idea-submit'));
    expect(await screen.findByTestId('field-error-title')).toBeTruthy();
    expect(screen.getByTestId('field-error-description')).toBeTruthy();
    expect(customerService.createIdea).not.toHaveBeenCalled();

    fireEvent.change(screen.getByTestId('idea-title-input'), { target: { value: '增加素食套餐' } });
    fireEvent.change(screen.getByTestId('idea-description-input'), { target: { value: '希望有更多素菜选择' } });
    fireEvent.click(screen.getByTestId('idea-submit'));

    expect(await screen.findByTestId('idea-action-success')).toBeTruthy();
    expect(screen.getByTestId('idea-action-success').textContent).toContain('提议已提交');
    expect(customerService.createIdea).toHaveBeenCalledWith({
      merchant_id: 'm_test_1',
      title: '增加素食套餐',
      description: '希望有更多素菜选择',
    });
    const items = screen.getAllByTestId('idea-item');
    expect(items).toHaveLength(2);
    expect(items[0]!.textContent).toContain('增加素食套餐');
    expect(items[0]!.textContent).toContain('已提交');
  });

  it('列表 FEATURE_DISABLED 与提交 WHITELIST_REQUIRED 错误提示', async () => {
    renderIdeas();
    vi.mocked(customerService.fetchIdeas).mockRejectedValueOnce(
      new ApiError({ code: 'FEATURE_DISABLED', status: 403, message: 'raw' }),
    );
    const first = renderWithAuth(<CustomerIdeas />);
    expect(await screen.findByTestId('feature-disabled-notice')).toBeTruthy();
    first.unmount();

    vi.mocked(customerService.createIdea).mockRejectedValueOnce(
      new ApiError({ code: 'WHITELIST_REQUIRED', status: 403, message: 'raw' }),
    );
    renderWithAuth(<CustomerIdeas />);
    await screen.findByTestId('idea-item');
    fireEvent.change(screen.getByTestId('idea-title-input'), { target: { value: '标题' } });
    fireEvent.change(screen.getByTestId('idea-description-input'), { target: { value: '说明' } });
    fireEvent.click(screen.getByTestId('idea-submit'));
    expect(await screen.findByTestId('whitelist-required-notice')).toBeTruthy();
    expect(screen.getByTestId('whitelist-required-notice').textContent).toContain('邀请制试点');
  });

  it('无商户参数时需填写商户 ID 才能提交；空列表展示空态', async () => {
    signInCustomer();
    customerMockState.ideas = [];
    setRouterParams({});
    renderWithAuth(<CustomerIdeas />);
    expect(await screen.findByTestId('ideas-empty')).toBeTruthy();

    fireEvent.click(screen.getByTestId('idea-submit'));
    expect(await screen.findByTestId('field-error-merchant_id')).toBeTruthy();
    expect(screen.getByTestId('field-error-title')).toBeTruthy();
  });
});
