// 运营后台角色与路由访问控制（架构 §3.1 / §8.2）。
// 说明：前端菜单/路由过滤只是表现层裁剪，服务端仍以 role_grant 为唯一授权事实源并返回 403。

export const ROLE_PLATFORM_ADMIN = 'platform_admin';
export const ROLE_CITY_OPERATOR = 'city_operator';
export const ROLE_CITY_AGENT = 'city_agent';
export const ROLE_MERCHANT_OWNER = 'merchant_owner';
export const ROLE_MERCHANT_STAFF = 'merchant_staff';
export const ROLE_CUSTOMER = 'customer';
export const ROLE_CONTENT_CREATOR = 'content_creator';

/** 全部已知角色（与 OpenAPI UserRole 枚举一致）。 */
export const ALL_ROLES: readonly string[] = [
  ROLE_CUSTOMER,
  ROLE_MERCHANT_OWNER,
  ROLE_MERCHANT_STAFF,
  ROLE_CITY_AGENT,
  ROLE_CITY_OPERATOR,
  ROLE_PLATFORM_ADMIN,
  ROLE_CONTENT_CREATOR,
];

/** 可进入运营后台布局的角色：平台管理员、城市运营/代理、商户老板/员工。 */
export const BACKOFFICE_ROLES: readonly string[] = [
  ROLE_PLATFORM_ADMIN,
  ROLE_CITY_OPERATOR,
  ROLE_CITY_AGENT,
  ROLE_MERCHANT_OWNER,
  ROLE_MERCHANT_STAFF,
];

/** T07 平台管理类页面（/v1/admin/*）仅允许平台管理员。 */
export const PLATFORM_ADMIN_ONLY: readonly string[] = [ROLE_PLATFORM_ADMIN];

/** T16 城市运营/代理业务页面（/v1/agent/*）：平台管理员可代管，城市运营与城市代理按授权城市/代理隔离。 */
export const OPS_ROLES: readonly string[] = [ROLE_PLATFORM_ADMIN, ROLE_CITY_OPERATOR, ROLE_CITY_AGENT];

export const ROLE_LABELS: Record<string, string> = {
  platform_admin: '平台管理员',
  city_operator: '城市运营',
  city_agent: '城市代理',
  merchant_owner: '商户老板',
  merchant_staff: '商户员工',
  customer: '顾客',
  content_creator: '内容创作者',
};

export interface RoleProtectedRoute {
  roles: readonly string[];
}

/** 判断用户角色集合是否命中允许角色（任意命中即通过）。 */
export function hasAnyRole(
  userRoles: readonly string[] | undefined | null,
  allowed: readonly string[],
): boolean {
  if (!userRoles || userRoles.length === 0) return false;
  return allowed.some((role) => userRoles.includes(role));
}

/** 路由是否对当前角色可见/可访问。 */
export function canAccessRoute(route: RoleProtectedRoute, userRoles: readonly string[] | undefined | null): boolean {
  return hasAnyRole(userRoles, route.roles ?? []);
}

/** 按角色过滤路由（保持原声明顺序），用于菜单渲染与路由守卫。 */
export function filterRoutesByRoles<T extends RoleProtectedRoute>(
  routes: readonly T[],
  userRoles: readonly string[] | undefined | null,
): T[] {
  return routes.filter((route) => canAccessRoute(route, userRoles));
}

/** 取当前角色可访问的第一个路由路径；无可用路由时返回 undefined。 */
export function firstAccessiblePath(
  routes: readonly (RoleProtectedRoute & { path: string })[],
  userRoles: readonly string[] | undefined | null,
): string | undefined {
  return filterRoutesByRoles(routes, userRoles)[0]?.path;
}

/** 是否具备进入运营后台的角色（用于登录后的入口提示，不替代服务端鉴权）。 */
export function isBackofficeRole(userRoles: readonly string[] | undefined | null): boolean {
  return hasAnyRole(userRoles, BACKOFFICE_ROLES);
}
