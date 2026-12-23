import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  BIND_CONFIRM_TEXT,
  CHANNELS_UNAVAILABLE_NOTICE,
  CHANNEL_DISABLED_NOTICE,
  LAST_IDENTITY_NOTICE,
  buildBindRequest,
  buildLoginRequest,
  canUnbindIdentity,
  findLoginChannel,
  hasFieldErrors,
  identityProviderLabel,
  isChannelLoginDisabled,
  isRedeemConfirmRedirect,
  maskIdentityUid,
  mergeFieldErrors,
  resolvePostLoginDestination,
  sanitizeRedirectPath,
  sanitizeRedirectTarget,
  validateBindForm,
  validateLoginForm,
  type BindFormValues,
  type LoginFormValues,
} from './auth-flow.ts';

const emptyLogin: LoginFormValues = { username: '', password: '', appId: '', code: '' };

test('登录表单校验：账号密码必填；Mock 授权码必填；微信 AppID 与授权码必填', () => {
  const passwordErrors = validateLoginForm('password', emptyLogin);
  assert.equal(passwordErrors.username, '请输入账号');
  assert.equal(passwordErrors.password, '请输入密码');
  assert.equal(hasFieldErrors(passwordErrors), true);

  assert.equal(
    hasFieldErrors(validateLoginForm('password', { ...emptyLogin, username: '  ', password: 'x' })),
    true,
  );
  assert.equal(
    hasFieldErrors(validateLoginForm('password', { ...emptyLogin, username: 'u', password: 'p' })),
    false,
  );

  const mockErrors = validateLoginForm('mock', emptyLogin);
  assert.equal(mockErrors.code, '请输入 Mock 授权码');
  assert.equal(
    hasFieldErrors(validateLoginForm('mock', { ...emptyLogin, code: 'c' })),
    false,
  );
  assert.equal(
    hasFieldErrors(validateLoginForm('mock', { ...emptyLogin, code: 'c', appId: 'a'.repeat(65) })),
    true,
  );

  const wechatErrors = validateLoginForm('wechat', emptyLogin);
  assert.equal(wechatErrors.app_id, '请输入 AppID');
  assert.equal(wechatErrors.code, '请输入授权码');
  assert.equal(
    hasFieldErrors(validateLoginForm('wechat', { ...emptyLogin, appId: 'a'.repeat(65), code: 'c' })),
    true,
  );
  assert.equal(
    hasFieldErrors(validateLoginForm('wechat', { ...emptyLogin, appId: 'wx-app', code: 'code-1' })),
    false,
  );
});

test('buildLoginRequest：输出字段与 T06 契约一致（password / mock / wechat_miniapp）', () => {
  assert.deepEqual(
    buildLoginRequest('password', {
      username: '  TEST_customer  ',
      password: ' TEST_Customer#Passw0rd ',
      appId: '',
      code: '',
    }),
    { provider: 'password', username: 'TEST_customer', password: ' TEST_Customer#Passw0rd ' },
  );

  assert.deepEqual(buildLoginRequest('mock', { ...emptyLogin, code: '  code-1  ' }), {
    provider: 'mock',
    code: 'code-1',
  });
  assert.deepEqual(buildLoginRequest('mock', { ...emptyLogin, code: ' code-1 ', appId: ' mock-app ' }), {
    provider: 'mock',
    code: 'code-1',
    app_id: 'mock-app',
  });

  assert.deepEqual(
    buildLoginRequest('wechat', { ...emptyLogin, appId: ' wx-app ', code: ' code-1 ' }),
    { provider: 'wechat_miniapp', app_id: 'wx-app', code: 'code-1' },
  );
});

test('绑定表单校验：必须显式确认 confirm_merge；手机号与微信参数按 provider 校验', () => {
  const base: BindFormValues = {
    provider: 'phone',
    phone: '13800005678',
    appId: '',
    code: '',
    confirmMerge: false,
  };
  const noConfirm = validateBindForm(base);
  assert.equal(noConfirm.confirm_merge, '绑定身份需用户显式确认');

  const noPhone = validateBindForm({ ...base, phone: '   ', confirmMerge: true });
  assert.equal(noPhone.phone, '手机号不能为空');
  assert.equal(hasFieldErrors(validateBindForm({ ...base, confirmMerge: true })), false);

  const wechatErrors = validateBindForm({
    provider: 'wechat_miniapp',
    phone: '',
    appId: '',
    code: '',
    confirmMerge: true,
  });
  assert.equal(wechatErrors.app_id, '绑定参数不完整：缺少 AppID');
  assert.equal(wechatErrors.code, '绑定参数不完整：缺少授权码');
  assert.equal(
    hasFieldErrors(
      validateBindForm({
        provider: 'wechat_oa',
        phone: '',
        appId: 'wx-oa',
        code: 'code-1',
        confirmMerge: true,
      }),
    ),
    false,
  );
  assert.ok(BIND_CONFIRM_TEXT.includes('不会自动合并'));
});

test('buildBindRequest：confirm_merge 严格取自布尔勾选状态，字段去首尾空白', () => {
  assert.deepEqual(
    buildBindRequest({
      provider: 'phone',
      phone: ' 13800005678 ',
      appId: '',
      code: '',
      confirmMerge: true,
    }),
    { provider: 'phone', phone: '13800005678', confirm_merge: true },
  );
  assert.deepEqual(
    buildBindRequest({
      provider: 'phone',
      phone: '13800005678',
      appId: '',
      code: '',
      confirmMerge: false,
    }),
    { provider: 'phone', phone: '13800005678', confirm_merge: false },
  );
  assert.deepEqual(
    buildBindRequest({
      provider: 'wechat_miniapp',
      phone: '',
      appId: ' wx-app ',
      code: ' code-1 ',
      confirmMerge: true,
    }),
    {
      provider: 'wechat_miniapp',
      app_id: 'wx-app',
      code: 'code-1',
      confirm_merge: true,
    },
  );
  // 非严格 true 的 truthy 值不得被当作显式确认
  assert.equal(
    buildBindRequest({
      provider: 'phone',
      phone: '13800005678',
      appId: '',
      code: '',
      confirmMerge: 'yes' as unknown as boolean,
    }).confirm_merge,
    false,
  );
});

test('mergeFieldErrors：本地校验优先于服务端字段错误', () => {
  assert.deepEqual(
    mergeFieldErrors({ username: '服务端错误', password: '服务端密码错误' }, { username: '本地错误' }),
    { username: '本地错误', password: '服务端密码错误' },
  );
});

test('身份展示：provider 标签、脱敏规则、解绑上限提示', () => {
  assert.equal(identityProviderLabel('password'), '账号密码');
  assert.equal(identityProviderLabel('wechat_miniapp'), '微信小程序');
  assert.equal(identityProviderLabel('custom'), 'custom');
  assert.equal(maskIdentityUid('phone', '13800005678'), '138****5678');
  assert.equal(maskIdentityUid('phone', '123'), '****');
  assert.equal(maskIdentityUid('password', 'TEST_customer'), 'TEST_cus…omer');
  assert.equal(maskIdentityUid('mock', 'short'), 'short');
  assert.equal(maskIdentityUid('phone', ''), '—');
  assert.equal(canUnbindIdentity(1), false);
  assert.equal(canUnbindIdentity(2), true);
  assert.equal(LAST_IDENTITY_NOTICE, '至少需要保留一种登录方式');
});

test('sanitizeRedirectPath：仅允许已登记的小程序页面路径，拒绝外链与越权路径', () => {
  assert.equal(sanitizeRedirectPath('pages/customer/profile/index'), 'pages/customer/profile/index');
  assert.equal(sanitizeRedirectPath('/pages/merchant/dashboard/index'), 'pages/merchant/dashboard/index');
  assert.equal(
    sanitizeRedirectPath('/pages/customer/profile/index?from=home#top'),
    'pages/customer/profile/index',
  );
  assert.equal(
    sanitizeRedirectPath('%2Fpages%2Fmerchant%2Fbills%2Findex'),
    'pages/merchant/bills/index',
  );
  assert.equal(sanitizeRedirectPath('https://evil.example/pages/customer/profile/index'), undefined);
  assert.equal(sanitizeRedirectPath('//evil.example/pages/customer/profile/index'), undefined);
  assert.equal(sanitizeRedirectPath('javascript:alert(1)'), undefined);
  assert.equal(sanitizeRedirectPath('/pages/customer/unknown/index'), undefined);
  assert.equal(sanitizeRedirectPath('pages/customer/home/index/../../evil'), undefined);
  assert.equal(sanitizeRedirectPath(''), undefined);
  assert.equal(sanitizeRedirectPath(null), undefined);
  assert.equal(sanitizeRedirectPath(undefined), undefined);
});

test('sanitizeRedirectTarget：核销确认页保留安全的 code 参数，其余页面仍剥离 query', () => {
  assert.equal(
    sanitizeRedirectTarget('/pages/merchant/redeem-confirm/index?code=abc.def_123'),
    'pages/merchant/redeem-confirm/index?code=abc.def_123',
  );
  assert.equal(
    sanitizeRedirectTarget(
      encodeURIComponent('/pages/merchant/redeem-confirm/index?code=abc.def_123'),
    ),
    'pages/merchant/redeem-confirm/index?code=abc.def_123',
  );
  assert.equal(
    sanitizeRedirectTarget('/pages/merchant/redeem-confirm/index?code=abc&next=https://evil.example'),
    'pages/merchant/redeem-confirm/index?code=abc',
  );
  assert.equal(
    sanitizeRedirectTarget('/pages/merchant/redeem-confirm/index?code=https://evil.example'),
    'pages/merchant/redeem-confirm/index',
  );
  assert.equal(
    sanitizeRedirectTarget('/pages/customer/profile/index?code=abc&from=home'),
    'pages/customer/profile/index',
  );
  assert.equal(sanitizeRedirectTarget('https://evil.example/pages/merchant/redeem-confirm/index?code=abc'), undefined);
  assert.equal(sanitizeRedirectTarget('/pages/customer/unknown/index?code=abc'), undefined);
  assert.equal(isRedeemConfirmRedirect('/pages/merchant/redeem-confirm/index?code=abc'), true);
  assert.equal(isRedeemConfirmRedirect('/pages/merchant/dashboard/index'), false);
  assert.equal(
    resolvePostLoginDestination({
      section: 'merchant',
      redirect: '/pages/merchant/redeem-confirm/index?code=abc.def',
      hasMerchantAccess: true,
    }),
    '/pages/merchant/redeem-confirm/index?code=abc.def',
  );
  assert.equal(
    resolvePostLoginDestination({
      section: 'merchant',
      redirect: '/pages/merchant/redeem-confirm/index?code=abc.def',
      hasMerchantAccess: false,
    }),
    undefined,
  );
});

test('resolvePostLoginDestination：顾客端与商户端登录后的落点规则', () => {
  assert.equal(
    resolvePostLoginDestination({ section: 'customer', redirect: undefined, hasMerchantAccess: false }),
    undefined,
  );
  assert.equal(
    resolvePostLoginDestination({
      section: 'customer',
      redirect: '/pages/customer/profile/index',
      hasMerchantAccess: false,
    }),
    '/pages/customer/profile/index',
  );
  assert.equal(
    resolvePostLoginDestination({
      section: 'customer',
      redirect: 'https://evil.example',
      hasMerchantAccess: false,
    }),
    undefined,
  );

  // 商户端登录：有商户上下文 → 默认进入工作台
  assert.equal(
    resolvePostLoginDestination({ section: 'merchant', redirect: undefined, hasMerchantAccess: true }),
    '/pages/merchant/dashboard/index',
  );
  // 商户端登录：无商户上下文 → 停留在登录页展示申请入驻
  assert.equal(
    resolvePostLoginDestination({ section: 'merchant', redirect: undefined, hasMerchantAccess: false }),
    undefined,
  );
  // 商户端登录：带回跳商户页且具备商户上下文 → 回跳
  assert.equal(
    resolvePostLoginDestination({
      section: 'merchant',
      redirect: '/pages/merchant/bills/index',
      hasMerchantAccess: true,
    }),
    '/pages/merchant/bills/index',
  );
  // 商户端登录：无商户上下文即使带商户页回跳也不进入
  assert.equal(
    resolvePostLoginDestination({
      section: 'merchant',
      redirect: '/pages/merchant/bills/index',
      hasMerchantAccess: false,
    }),
    undefined,
  );
  // 商户端登录：回跳顾客页直接放行
  assert.equal(
    resolvePostLoginDestination({
      section: 'merchant',
      redirect: '/pages/customer/profile/index',
      hasMerchantAccess: false,
    }),
    '/pages/customer/profile/index',
  );
});

test('渠道能力辅助：匹配微信/Mock 渠道、停用判定与降级文案', () => {
  const channels = [
    { code: 'wechat_miniapp', name: '微信小程序', enabled: true, status: 'active', capabilities: { login: true } },
    { code: 'mock', name: 'Mock', enabled: false, status: 'active', capabilities: { login: false } },
  ];
  assert.equal(findLoginChannel(channels, 'wechat')?.code, 'wechat_miniapp');
  assert.equal(findLoginChannel(channels, 'mock')?.code, 'mock');
  assert.equal(findLoginChannel(channels, 'password'), undefined);
  assert.equal(findLoginChannel(null, 'wechat'), undefined);
  assert.equal(isChannelLoginDisabled(undefined), false);
  assert.equal(isChannelLoginDisabled(channels[0]), false);
  assert.equal(isChannelLoginDisabled(channels[1]), true);
  assert.equal(isChannelLoginDisabled({ code: 'x', status: 'disabled' }), true);
  assert.equal(isChannelLoginDisabled({ code: 'x', status: 'inactive' }), true);
  assert.equal(isChannelLoginDisabled({ code: 'x', capabilities: { login: false } }), true);
  assert.ok(CHANNELS_UNAVAILABLE_NOTICE.includes('仍可尝试授权登录'));
  assert.ok(CHANNEL_DISABLED_NOTICE.includes('暂不可用于登录'));
});
