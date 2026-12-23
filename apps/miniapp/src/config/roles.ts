/**
 * 角色、权限与页面访问控制（T08；依据 docs/api.md 3.0 / T06 契约）。
 *
 * 纯数据与纯函数，不依赖 Taro 运行时，可在 node:test 中直接校验。
 * 说明：AC-04「不展示无权限入口」由 merchantRoutesFor / evaluateRouteAccess 统一裁决，
 * 页面与导航只消费这里的判定结果，避免散落角色/权限字符串。
 */

import {
  CUSTOMER_BOOKINGS_ROUTE_PATH,
  CUSTOMER_IDEAS_ROUTE_PATH,
  CUSTOMER_PROFILE_ROUTE_PATH,
  CUSTOMER_ROUTES,
  HOME_ROUTE_PATH,
  MERCHANT_AI_BUSINESS_ROUTE_PATH,
  MERCHANT_AI_MATERIAL_ROUTE_PATH,
  MERCHANT_BILLS_ROUTE_PATH,
  MERCHANT_DASHBOARD_ROUTE_PATH,
  MERCHANT_LOGIN_ROUTE_PATH,
  MERCHANT_REDEEM_CONFIRM_ROUTE_PATH,
  MERCHANT_ROUTES,
  sectionOf,
  type MiniappRoute,
} from './routes.ts';

export type MiniappRole =
  | 'platform_admin'
  | 'city_operator'
  | 'city_agent'
  | 'merchant_owner'
  | 'merchant_staff'
  | 'customer'
  | 'content_creator';

/** 角色中文名（与 admin-web 保持一致）。 */
export const ROLE_LABELS: Record<MiniappRole, string> = {
  platform_admin: '平台管理员',
  city_operator: '城市运营',
  city_agent: '城市代理',
  merchant_owner: '商户老板',
  merchant_staff: '商户员工',
  customer: '顾客',
  content_creator: '内容创作者',
};

/** 角色展示顺序（T06 roleOrder 口径）。 */
export const ROLE_ORDER: readonly MiniappRole[] = [
  'platform_admin',
  'city_operator',
  'city_agent',
  'merchant_owner',
  'merchant_staff',
  'customer',
  'content_creator',
];

/** 可进入商户工作台的角色（AC-04：需 merchant_owner/merchant_staff 授权）。 */
export const MERCHANT_ROLES: readonly MiniappRole[] = ['merchant_owner', 'merchant_staff'];

/** 商户工作台权限点（与 T06 effectivePermissions 对齐）。 */
export const PERM_SESSION_EDIT = 'session.edit';
export const PERM_TRADE_REDEEM = 'trade.redeem';
export const PERM_CONTENT_PUBLISH = 'content.publish';

export const PERMISSION_LABELS: Record<string, string> = {
  [PERM_SESSION_EDIT]: '场次编辑',
  [PERM_TRADE_REDEEM]: '核销',
  [PERM_CONTENT_PUBLISH]: '内容发布',
};

/** 默认权限（T06 defaultOwnerPermissions / defaultStaffPermissions）。 */
export const DEFAULT_OWNER_PERMISSIONS: readonly string[] = [
  PERM_SESSION_EDIT,
  PERM_TRADE_REDEEM,
  PERM_CONTENT_PUBLISH,
];
export const DEFAULT_STAFF_PERMISSIONS: readonly string[] = [PERM_TRADE_REDEEM];

/** 路由访问要求。 */
export interface RouteRequirement {
  /** 是否要求已登录 */
  requiresAuth: boolean;
  /** 是否要求商户工作台上下文（roles + merchant_context） */
  merchantOnly?: boolean;
  /** 指定必要的商户角色（如仅 merchant_owner） */
  requiredRole?: MiniappRole;
  /** 指定必要的商户权限点（来自 merchant_context.permissions） */
  permission?: string;
}

/**
 * 全部 18 条小程序路由的访问要求（架构 §8.2 路由清单 + T21 AI 助手入口）。
 * - 公开：首页、商户登录页（未登录可访问，首页承载顾客登录入口）；
 * - 顾客端：除首页外均需登录；
 * - 商户端：需已登录 + 商户角色/上下文 + 对应页面权限（无权限入口不展示）。
 */
export const ROUTE_REQUIREMENTS: Record<string, RouteRequirement> = {
  [HOME_ROUTE_PATH]: { requiresAuth: false },
  [MERCHANT_LOGIN_ROUTE_PATH]: { requiresAuth: false },

  'pages/customer/booking/index': { requiresAuth: true },
  [CUSTOMER_BOOKINGS_ROUTE_PATH]: { requiresAuth: true },
  'pages/customer/review/index': { requiresAuth: true },
  [CUSTOMER_IDEAS_ROUTE_PATH]: { requiresAuth: true },
  [CUSTOMER_PROFILE_ROUTE_PATH]: { requiresAuth: true },

  [MERCHANT_DASHBOARD_ROUTE_PATH]: { requiresAuth: true, merchantOnly: true },
  'pages/merchant/session-edit/index': {
    requiresAuth: true,
    merchantOnly: true,
    permission: PERM_SESSION_EDIT,
  },
  'pages/merchant/session-media/index': {
    requiresAuth: true,
    merchantOnly: true,
    permission: PERM_CONTENT_PUBLISH,
  },
  'pages/merchant/orders/index': { requiresAuth: true, merchantOnly: true },
  'pages/merchant/redeem/index': {
    requiresAuth: true,
    merchantOnly: true,
    permission: PERM_TRADE_REDEEM,
  },
  [MERCHANT_REDEEM_CONFIRM_ROUTE_PATH]: {
    requiresAuth: true,
    merchantOnly: true,
    permission: PERM_TRADE_REDEEM,
  },
  'pages/merchant/refunds/index': {
    requiresAuth: true,
    merchantOnly: true,
    requiredRole: 'merchant_owner',
  },
  'pages/merchant/ideas/index': {
    requiresAuth: true,
    merchantOnly: true,
    requiredRole: 'merchant_owner',
  },
  'pages/merchant/reviews/index': {
    requiresAuth: true,
    merchantOnly: true,
    permission: PERM_CONTENT_PUBLISH,
  },
  [MERCHANT_BILLS_ROUTE_PATH]: { requiresAuth: true, merchantOnly: true },
  // T21 AI 助手：商户 owner 与 staff 均可发起/查看/反馈（审批/拒绝仅在运营后台）。
  [MERCHANT_AI_MATERIAL_ROUTE_PATH]: { requiresAuth: true, merchantOnly: true },
  [MERCHANT_AI_BUSINESS_ROUTE_PATH]: { requiresAuth: true, merchantOnly: true },
};

/** 商户上下文的宽松结构（/v1/auth/login、/v1/auth/me 均返回）。 */
export interface MerchantContextLike {
  merchant_id?: string;
  merchant_name?: string;
  role?: string;
  permissions?: readonly string[];
}

/** 角色/权限判定输入（AuthMe / LoginResponse 的子集）。 */
export interface AuthIdentityLike {
  roles?: readonly string[] | null;
  merchant_context?: MerchantContextLike | null;
  permissions?: readonly string[] | null;
}

export function roleLabel(role: string): string {
  return ROLE_LABELS[role as MiniappRole] ?? role;
}

export function isMerchantRole(role: string): role is 'merchant_owner' | 'merchant_staff' {
  return role === 'merchant_owner' || role === 'merchant_staff';
}

export function hasMerchantRole(roles: readonly string[] | null | undefined): boolean {
  return (roles ?? []).some((role) => isMerchantRole(role));
}

/** 展示用角色列表：按 T06 roleOrder 排序，未知角色排在末尾。 */
export function orderRoles(roles: readonly string[] | null | undefined): string[] {
  const unique = Array.from(new Set((roles ?? []).filter(Boolean)));
  const known = ROLE_ORDER.filter((role) => unique.includes(role));
  const unknown = unique.filter((role) => !ROLE_ORDER.includes(role as MiniappRole)).sort();
  return [...known, ...unknown];
}

export interface MerchantAccess {
  /** 是否具备商户角色 */
  hasRole: boolean;
  /** 是否具备可用的商户上下文（merchant_context.merchant_id + 商户角色） */
  hasContext: boolean;
  merchantId?: string;
  merchantName?: string;
  role?: 'merchant_owner' | 'merchant_staff';
  /** 生效的商户工作台权限点 */
  permissions: string[];
}

/** 解析商户上下文角色：优先 merchant_context.role，其次角色列表中的商户角色。 */
export function resolveMerchantRole(input: AuthIdentityLike): 'merchant_owner' | 'merchant_staff' | undefined {
  const contextRole = input.merchant_context?.role;
  if (contextRole === 'merchant_owner' || contextRole === 'merchant_staff') {
    return contextRole;
  }
  const role = (input.roles ?? []).find(isMerchantRole);
  return role;
}

/**
 * 生效商户权限（与 T06 effectivePermissions 一致）：
 * merchant_context.permissions 非空时以其为准，否则按角色回退默认权限。
 */
export function resolveMerchantPermissions(input: AuthIdentityLike): string[] {
  const role = resolveMerchantRole(input);
  if (!role) {
    return [];
  }
  const contextPermissions = (input.merchant_context?.permissions ?? []).filter(
    (item): item is string => typeof item === 'string' && item.trim().length > 0,
  );
  if (contextPermissions.length > 0) {
    return Array.from(new Set(contextPermissions)).sort();
  }
  return [...(role === 'merchant_owner' ? DEFAULT_OWNER_PERMISSIONS : DEFAULT_STAFF_PERMISSIONS)];
}

/** 汇总商户工作台访问能力；无角色或无 merchant_context 时 hasContext=false。 */
export function resolveMerchantAccess(input: AuthIdentityLike): MerchantAccess {
  const hasRole = hasMerchantRole(input.roles);
  const role = resolveMerchantRole(input);
  const merchantId = input.merchant_context?.merchant_id?.trim() || undefined;
  const hasContext = hasRole && Boolean(role) && Boolean(merchantId);
  const permissions = hasContext ? resolveMerchantPermissions(input) : [];
  return {
    hasRole,
    hasContext,
    merchantId: hasContext ? merchantId : undefined,
    merchantName: hasContext ? input.merchant_context?.merchant_name?.trim() || undefined : undefined,
    role: hasContext ? role : undefined,
    permissions,
  };
}

export type RouteAccessStatus =
  | 'allow'
  | 'login-required'
  | 'merchant-apply'
  | 'merchant-context-missing'
  | 'forbidden';

export interface RouteAccessDecision {
  status: RouteAccessStatus;
  requirement: RouteRequirement;
  /** 未登录时的登录页地址（含 redirect 回跳参数） */
  loginUrl?: string;
}

export interface AccessContext extends AuthIdentityLike {
  authenticated: boolean;
}

/** 路由所属端的登录入口地址（带 redirect 回跳参数）。 */
export function buildLoginUrlForPath(path: string): string {
  const normalized = path.startsWith('/') ? path : `/${path}`;
  const basePath = normalized.split('?')[0].split('#')[0].replace(/^\/+/, '');
  const redirect = encodeURIComponent(normalized);
  if (sectionOf(basePath) === 'merchant') {
    return `/${MERCHANT_LOGIN_ROUTE_PATH}?redirect=${redirect}`;
  }
  return `/${HOME_ROUTE_PATH}?login=1&redirect=${redirect}`;
}

/** 依据登录态、角色、商户上下文与权限裁决某条路由是否可访问。 */
export function evaluateRouteAccess(path: string, ctx: AccessContext): RouteAccessDecision {
  const requirement = ROUTE_REQUIREMENTS[path] ?? { requiresAuth: true };
  if (!requirement.requiresAuth) {
    return { status: 'allow', requirement };
  }
  if (!ctx.authenticated) {
    return { status: 'login-required', requirement, loginUrl: buildLoginUrlForPath(path) };
  }
  if (!requirement.merchantOnly) {
    return { status: 'allow', requirement };
  }
  const access = resolveMerchantAccess(ctx);
  if (!access.hasContext) {
    return {
      status: access.hasRole ? 'merchant-context-missing' : 'merchant-apply',
      requirement,
    };
  }
  if (requirement.requiredRole && access.role !== requirement.requiredRole) {
    return { status: 'forbidden', requirement };
  }
  if (requirement.permission && !access.permissions.includes(requirement.permission)) {
    return { status: 'forbidden', requirement };
  }
  return { status: 'allow', requirement };
}

export function canAccessRoute(path: string, ctx: AccessContext): boolean {
  return evaluateRouteAccess(path, ctx).status === 'allow';
}

/** 商户工作台导航：仅返回当前账号有权访问的入口（排除登录页）。 */
export function merchantRoutesFor(ctx: AccessContext): MiniappRoute[] {
  return MERCHANT_ROUTES.filter(
    (route) =>
      route.path !== MERCHANT_LOGIN_ROUTE_PATH &&
      !route.hiddenInNav &&
      canAccessRoute(route.path, ctx),
  );
}

/** 顾客端导航（已登录后展示的顾客端入口；不含首页自身）。 */
export function customerRoutesFor(ctx: AccessContext): MiniappRoute[] {
  return CUSTOMER_ROUTES.filter(
    (route) => route.path !== HOME_ROUTE_PATH && canAccessRoute(route.path, ctx),
  );
}
