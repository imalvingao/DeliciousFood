import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
  ALL_ROUTES,
  CUSTOMER_BOOKINGS_ROUTE_PATH,
  CUSTOMER_IDEAS_ROUTE_PATH,
  CUSTOMER_PROFILE_ROUTE_PATH,
  HOME_ROUTE_PATH,
  MERCHANT_AI_BUSINESS_ROUTE_PATH,
  MERCHANT_AI_MATERIAL_ROUTE_PATH,
  MERCHANT_BILLS_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  MERCHANT_LOGIN_ROUTE_PATH,
  MERCHANT_REDEEM_CONFIRM_ROUTE_PATH,
  MERCHANT_ROUTES,
} from './routes.ts';
import {
  DEFAULT_OWNER_PERMISSIONS,
  DEFAULT_STAFF_PERMISSIONS,
  MERCHANT_ROLES,
  PERM_CONTENT_PUBLISH,
  PERM_SESSION_EDIT,
  PERM_TRADE_REDEEM,
  ROLE_LABELS,
  ROLE_ORDER,
  ROUTE_REQUIREMENTS,
  buildLoginUrlForPath,
  canAccessRoute,
  customerRoutesFor,
  evaluateRouteAccess,
  hasMerchantRole,
  isMerchantRole,
  merchantRoutesFor,
  orderRoles,
  resolveMerchantAccess,
  resolveMerchantPermissions,
  resolveMerchantRole,
  roleLabel,
  type AccessContext,
} from './roles.ts';

const OWNER_CONTEXT = {
  merchant_id: 'm-test',
  merchant_name: 'TEST_MERCHANT',
  role: 'merchant_owner' as const,
};

const STAFF_CONTEXT = {
  merchant_id: 'm-test',
  merchant_name: 'TEST_MERCHANT',
  role: 'merchant_staff' as const,
};

const customerAuth: AccessContext = {
  authenticated: true,
  roles: ['customer'],
  merchant_context: null,
};

const ownerAuth: AccessContext = {
  authenticated: true,
  roles: ['customer', 'merchant_owner'],
  merchant_context: OWNER_CONTEXT,
};

const staffAuth: AccessContext = {
  authenticated: true,
  roles: ['customer', 'merchant_staff'],
  merchant_context: STAFF_CONTEXT,
};

test('角色标签与角色判定：merchant_owner / merchant_staff 为商户角色', () => {
  assert.equal(roleLabel('merchant_owner'), '商户老板');
  assert.equal(roleLabel('merchant_staff'), '商户员工');
  assert.equal(roleLabel('customer'), '顾客');
  assert.equal(roleLabel('unknown_role'), 'unknown_role');
  assert.deepEqual(ROLE_LABELS.platform_admin, '平台管理员');
  assert.equal(isMerchantRole('merchant_owner'), true);
  assert.equal(isMerchantRole('merchant_staff'), true);
  assert.equal(isMerchantRole('customer'), false);
  assert.equal(hasMerchantRole(['customer']), false);
  assert.equal(hasMerchantRole(['customer', 'merchant_owner']), true);
  assert.equal(hasMerchantRole(undefined), false);
  assert.equal(hasMerchantRole(null), false);
  assert.deepEqual(MERCHANT_ROLES, ['merchant_owner', 'merchant_staff']);
});

test('orderRoles：去重并按 ROLE_ORDER 排序，未知角色排末尾', () => {
  assert.deepEqual(orderRoles(['merchant_staff', 'customer', 'merchant_staff']), [
    'merchant_staff',
    'customer',
  ]);
  assert.deepEqual(orderRoles(['zeta', 'customer', 'platform_admin', 'alpha']), [
    'platform_admin',
    'customer',
    'alpha',
    'zeta',
  ]);
  assert.deepEqual(orderRoles(null), []);
  assert.equal(ROLE_ORDER[0], 'platform_admin');
  assert.equal(ROLE_ORDER[ROLE_ORDER.length - 1], 'content_creator');
});

test('resolveMerchantRole：优先 merchant_context.role，否则取角色列表中的商户角色', () => {
  assert.equal(resolveMerchantRole({ roles: ['customer', 'merchant_staff'] }), 'merchant_staff');
  assert.equal(
    resolveMerchantRole({ roles: ['merchant_staff'], merchant_context: { role: 'merchant_owner' } }),
    'merchant_owner',
  );
  assert.equal(resolveMerchantRole({ roles: ['customer'] }), undefined);
});

test('resolveMerchantPermissions：context.permissions 非空时以其为准，否则按角色默认', () => {
  assert.deepEqual(resolveMerchantPermissions({ roles: ['merchant_owner'] }), [
    ...DEFAULT_OWNER_PERMISSIONS,
  ]);
  assert.deepEqual(resolveMerchantPermissions({ roles: ['merchant_staff'] }), [
    ...DEFAULT_STAFF_PERMISSIONS,
  ]);
  assert.deepEqual(
    resolveMerchantPermissions({
      roles: ['merchant_owner'],
      merchant_context: { role: 'merchant_owner', permissions: ['trade.redeem', 'trade.redeem', 'content.publish'] },
    }),
    ['content.publish', 'trade.redeem'],
  );
  assert.deepEqual(
    resolveMerchantPermissions({
      roles: ['merchant_owner'],
      merchant_context: { role: 'merchant_owner', permissions: ['', '  '] },
    }),
    [...DEFAULT_OWNER_PERMISSIONS],
  );
  assert.deepEqual(resolveMerchantPermissions({ roles: ['customer'] }), []);
  assert.deepEqual(DEFAULT_OWNER_PERMISSIONS, [PERM_SESSION_EDIT, PERM_TRADE_REDEEM, PERM_CONTENT_PUBLISH]);
  assert.deepEqual(DEFAULT_STAFF_PERMISSIONS, [PERM_TRADE_REDEEM]);
});

test('resolveMerchantAccess：无角色 / 无上下文时不具备工作台权限', () => {
  const none = resolveMerchantAccess({ roles: ['customer'], merchant_context: null });
  assert.equal(none.hasRole, false);
  assert.equal(none.hasContext, false);
  assert.deepEqual(none.permissions, []);
  assert.equal(none.merchantId, undefined);

  const roleWithoutContext = resolveMerchantAccess({ roles: ['merchant_owner'], merchant_context: null });
  assert.equal(roleWithoutContext.hasRole, true);
  assert.equal(roleWithoutContext.hasContext, false);
  assert.deepEqual(roleWithoutContext.permissions, []);

  const owner = resolveMerchantAccess({ roles: ['customer', 'merchant_owner'], merchant_context: OWNER_CONTEXT });
  assert.equal(owner.hasRole, true);
  assert.equal(owner.hasContext, true);
  assert.equal(owner.merchantId, 'm-test');
  assert.equal(owner.merchantName, 'TEST_MERCHANT');
  assert.equal(owner.role, 'merchant_owner');
  assert.deepEqual(owner.permissions, [...DEFAULT_OWNER_PERMISSIONS]);

  const staff = resolveMerchantAccess({
    roles: ['merchant_staff'],
    merchant_context: { ...STAFF_CONTEXT, permissions: [PERM_TRADE_REDEEM, PERM_CONTENT_PUBLISH] },
  });
  assert.equal(staff.hasContext, true);
  assert.deepEqual(staff.permissions, [PERM_CONTENT_PUBLISH, PERM_TRADE_REDEEM]);
});

test('ROUTE_REQUIREMENTS 覆盖全部 19 条路由', () => {
  assert.equal(ALL_ROUTES.length, 19);
  assert.equal(Object.keys(ROUTE_REQUIREMENTS).length, 19);
  for (const route of ALL_ROUTES) {
    assert.ok(ROUTE_REQUIREMENTS[route.path], `缺少路由访问要求：${route.path}`);
  }
});

test('evaluateRouteAccess：公开路由始终允许访问', () => {
  const guest: AccessContext = { authenticated: false, roles: [] };
  assert.equal(evaluateRouteAccess(HOME_ROUTE_PATH, guest).status, 'allow');
  assert.equal(evaluateRouteAccess(MERCHANT_LOGIN_ROUTE_PATH, guest).status, 'allow');
  assert.equal(evaluateRouteAccess(HOME_ROUTE_PATH, guest).requirement.requiresAuth, false);
});

test('evaluateRouteAccess：未登录访问受保护页返回 login-required 并生成登录入口与 redirect', () => {
  const guest: AccessContext = { authenticated: false, roles: [] };
  const profile = evaluateRouteAccess(CUSTOMER_PROFILE_ROUTE_PATH, guest);
  assert.equal(profile.status, 'login-required');
  assert.equal(
    profile.loginUrl,
    `/${HOME_ROUTE_PATH}?login=1&redirect=${encodeURIComponent(`/${CUSTOMER_PROFILE_ROUTE_PATH}`)}`,
  );

  const dashboard = evaluateRouteAccess(MERCHANT_DASHBOARD_ROUTE_PATH, guest);
  assert.equal(dashboard.status, 'login-required');
  assert.equal(
    dashboard.loginUrl,
    `/${MERCHANT_LOGIN_ROUTE_PATH}?redirect=${encodeURIComponent(`/${MERCHANT_DASHBOARD_ROUTE_PATH}`)}`,
  );
  assert.equal(
    buildLoginUrlForPath(MERCHANT_BILLS_ROUTE_PATH),
    `/${MERCHANT_LOGIN_ROUTE_PATH}?redirect=${encodeURIComponent(`/${MERCHANT_BILLS_ROUTE_PATH}`)}`,
  );
  // 扫码落地页保留 code：仍应进入商户登录页而非顾客首页
  const landing = `/${MERCHANT_REDEEM_CONFIRM_ROUTE_PATH}?code=tok.sig`;
  assert.equal(
    buildLoginUrlForPath(landing),
    `/${MERCHANT_LOGIN_ROUTE_PATH}?redirect=${encodeURIComponent(landing)}`,
  );
});

test('evaluateRouteAccess：顾客登录后可访问顾客端受保护页', () => {
  for (const path of [
    'pages/customer/booking/index',
    CUSTOMER_BOOKINGS_ROUTE_PATH,
    'pages/customer/review/index',
    CUSTOMER_IDEAS_ROUTE_PATH,
    CUSTOMER_PROFILE_ROUTE_PATH,
  ]) {
    assert.equal(evaluateRouteAccess(path, customerAuth).status, 'allow', path);
  }
});

test('evaluateRouteAccess：顾客访问商户页返回 merchant-apply（提示申请入驻）', () => {
  for (const path of [
    MERCHANT_DASHBOARD_ROUTE_PATH,
    'pages/merchant/orders/index',
    'pages/merchant/redeem/index',
    'pages/merchant/redeem-confirm/index',
    'pages/merchant/refunds/index',
    MERCHANT_BILLS_ROUTE_PATH,
  ]) {
    assert.equal(evaluateRouteAccess(path, customerAuth).status, 'merchant-apply', path);
  }
});

test('evaluateRouteAccess：有商户角色但缺 merchant_context 返回 merchant-context-missing', () => {
  const context: AccessContext = {
    authenticated: true,
    roles: ['merchant_owner'],
    merchant_context: null,
  };
  assert.equal(
    evaluateRouteAccess(MERCHANT_DASHBOARD_ROUTE_PATH, context).status,
    'merchant-context-missing',
  );
});

test('evaluateRouteAccess：merchant_owner 默认可访问全部商户页', () => {
  for (const route of MERCHANT_ROUTES) {
    if (route.path === MERCHANT_LOGIN_ROUTE_PATH) {
      continue;
    }
    assert.equal(evaluateRouteAccess(route.path, ownerAuth).status, 'allow', route.path);
  }
});

test('evaluateRouteAccess：merchant_staff 默认可访问 dashboard/orders/redeem/bills/AI 助手', () => {
  assert.equal(evaluateRouteAccess(MERCHANT_DASHBOARD_ROUTE_PATH, staffAuth).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/orders/index', staffAuth).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/redeem/index', staffAuth).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/redeem-confirm/index', staffAuth).status, 'allow');
  assert.equal(evaluateRouteAccess(MERCHANT_BILLS_ROUTE_PATH, staffAuth).status, 'allow');
  assert.equal(evaluateRouteAccess(MERCHANT_AI_MATERIAL_ROUTE_PATH, staffAuth).status, 'allow');
  assert.equal(evaluateRouteAccess(MERCHANT_AI_BUSINESS_ROUTE_PATH, staffAuth).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/session-edit/index', staffAuth).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/session-media/index', staffAuth).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/reviews/index', staffAuth).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/refunds/index', staffAuth).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/ideas/index', staffAuth).status, 'forbidden');
});

test('evaluateRouteAccess：显式权限覆盖默认权限；owner 专属页面即使授权权限也不可访问', () => {
  const staffWithPublish: AccessContext = {
    authenticated: true,
    roles: ['merchant_staff'],
    merchant_context: { ...STAFF_CONTEXT, permissions: [PERM_CONTENT_PUBLISH] },
  };
  assert.equal(evaluateRouteAccess('pages/merchant/reviews/index', staffWithPublish).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/session-media/index', staffWithPublish).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/redeem/index', staffWithPublish).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/redeem-confirm/index', staffWithPublish).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/session-edit/index', staffWithPublish).status, 'forbidden');

  const staffWithAll: AccessContext = {
    authenticated: true,
    roles: ['merchant_staff'],
    merchant_context: {
      ...STAFF_CONTEXT,
      permissions: [PERM_SESSION_EDIT, PERM_TRADE_REDEEM, PERM_CONTENT_PUBLISH],
    },
  };
  assert.equal(evaluateRouteAccess('pages/merchant/session-edit/index', staffWithAll).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/refunds/index', staffWithAll).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/ideas/index', staffWithAll).status, 'forbidden');

  const ownerWithLimited: AccessContext = {
    authenticated: true,
    roles: ['merchant_owner'],
    merchant_context: { ...OWNER_CONTEXT, permissions: [PERM_TRADE_REDEEM] },
  };
  assert.equal(evaluateRouteAccess('pages/merchant/redeem/index', ownerWithLimited).status, 'allow');
  assert.equal(evaluateRouteAccess('pages/merchant/reviews/index', ownerWithLimited).status, 'forbidden');
  assert.equal(evaluateRouteAccess('pages/merchant/refunds/index', ownerWithLimited).status, 'allow');
});

test('merchantRoutesFor：仅返回已授权入口，排除登录页', () => {
  const ownerRoutes = merchantRoutesFor(ownerAuth).map((route) => route.path);
  assert.equal(ownerRoutes.includes(MERCHANT_LOGIN_ROUTE_PATH), false);
  assert.equal(
    ownerRoutes.length,
    MERCHANT_ROUTES.filter(
      (route) => route.path !== MERCHANT_LOGIN_ROUTE_PATH && !route.hiddenInNav,
    ).length,
  );
  assert.equal(ownerRoutes.includes('pages/merchant/redeem-confirm/index'), false);
  assert.equal(ownerRoutes.includes(MERCHANT_DASHBOARD_ROUTE_PATH), true);
  assert.equal(ownerRoutes.includes(MERCHANT_BILLS_ROUTE_PATH), true);

  const staffRoutes = merchantRoutesFor(staffAuth).map((route) => route.path);
  assert.deepEqual(
    staffRoutes.sort(),
    [
      MERCHANT_AI_BUSINESS_ROUTE_PATH,
      MERCHANT_AI_MATERIAL_ROUTE_PATH,
      MERCHANT_BILLS_ROUTE_PATH,
      MERCHANT_DASHBOARD_ROUTE_PATH,
      'pages/merchant/orders/index',
      'pages/merchant/redeem/index',
    ].sort(),
  );

  assert.deepEqual(merchantRoutesFor(customerAuth), []);
});

test('customerRoutesFor：已登录顾客返回除首页外的 5 个顾客端入口；未登录为空', () => {
  const paths = customerRoutesFor(customerAuth).map((route) => route.path);
  assert.equal(paths.length, 5);
  assert.equal(paths.includes(HOME_ROUTE_PATH), false);
  assert.equal(paths.includes(CUSTOMER_PROFILE_ROUTE_PATH), true);
  assert.deepEqual(customerRoutesFor({ authenticated: false, roles: [] }), []);
});

test('canAccessRoute 与 evaluateRouteAccess 结论一致', () => {
  assert.equal(canAccessRoute(CUSTOMER_PROFILE_ROUTE_PATH, customerAuth), true);
  assert.equal(canAccessRoute(MERCHANT_DASHBOARD_ROUTE_PATH, customerAuth), false);
  assert.equal(canAccessRoute(HOME_ROUTE_PATH, { authenticated: false }), true);
  assert.equal(canAccessRoute('pages/merchant/refunds/index', staffAuth), false);
  assert.equal(canAccessRoute('pages/merchant/refunds/index', ownerAuth), true);
});
